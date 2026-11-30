package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

const maximoTotalCompraDirecta = 1<<53 - 1
const codigoCuentaCompraPrueba = "TARJETA_PRUEBA"

var identificadorCompra = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type lineaCompraDirecta struct {
	Material int64   `json:"material"`
	Cantidad float64 `json:"cantidad"`
}

type entradaCompraDirecta struct {
	RUT       string               `json:"rut"`
	Lineas    []lineaCompraDirecta `json:"lineas"`
	Total     int64                `json:"total"`
	Operacion string               `json:"operacion"`
}

type resultadoCompraDirecta struct {
	resultadoPagoSimulado
	Folio   string `json:"folio"`
	Total   int64  `json:"total"`
	Estado  string `json:"estado"`
	URLPago string `json:"urlPago,omitempty"`
}

func (s *Servidor) comprarDirecto(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if err := s.habilitacionCompraDirecta(r.Context(), p); err != nil {
		s.errorFlujo(w, err)
		return
	}
	var entrada entradaCompraDirecta
	if !leerJSON(w, r, &entrada) {
		return
	}
	entrada.Operacion = strings.ToLower(strings.TrimSpace(entrada.Operacion))
	if !identificadorCompra.MatchString(entrada.Operacion) || entrada.Total <= 0 || entrada.Total > maximoTotalCompraDirecta {
		s.errorFlujo(w, conflicto("Revisa los materiales, las cantidades y el total de tu compra"))
		return
	}
	rut, valido := normalizarRUTRetiro(entrada.RUT)
	if !valido {
		s.errorFlujo(w, conflicto("Ingresa un RUT válido del comprador"))
		return
	}
	entrada.RUT = rut
	if len(entrada.Lineas) == 0 || len(entrada.Lineas) > 100 {
		s.errorFlujo(w, conflicto("Agrega entre 1 y 100 materiales"))
		return
	}
	sort.Slice(entrada.Lineas, func(i, j int) bool { return entrada.Lineas[i].Material < entrada.Lineas[j].Material })
	var ultimo int64
	for i, linea := range entrada.Lineas {
		if linea.Material <= ultimo || !cantidadValida(linea.Cantidad) {
			s.errorFlujo(w, conflicto("Revisa las cantidades y materiales repetidos"))
			return
		}
		ultimo = linea.Material
		entrada.Lineas[i].Cantidad = math.Round(linea.Cantidad*1000) / 1000
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	resultado, err := s.registrarCompraDirecta(ctx, tx, p, entrada)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if !s.usaPagoSimulado() {
		resultado, err = s.iniciarPagoCompraDirecta(ctx, p, resultado.OrdenID, llamarFlow, false)
		if err != nil {
			s.errorFlujo(w, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"resultado": resultado})
}

func (s *Servidor) registrarCompraDirecta(ctx context.Context, tx *sql.Tx, p perfil, e entradaCompraDirecta) (resultadoCompraDirecta, error) {
	var resultado resultadoCompraDirecta
	// El cuerpo ya se normalizó y ordenó para que los reintentos equivalentes tengan la misma huella.
	cuerpo, err := json.Marshal(e)
	if err != nil {
		return resultado, err
	}
	huella := sha256.Sum256(cuerpo)
	if _, err := tx.ExecContext(ctx, `INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,rut)
		VALUES(?,?,?,?) ON DUPLICATE KEY UPDATE operacion=compras_directas_aridos.operacion`, p.ID, e.Operacion, huella[:], e.RUT); err != nil {
		return resultado, err
	}
	var huellaRegistrada []byte
	var orden sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT huella,orden_id FROM compras_directas_aridos
		WHERE usuario_id=? AND operacion=? FOR UPDATE`, p.ID, e.Operacion).Scan(&huellaRegistrada, &orden); err != nil {
		return resultado, err
	}
	if !bytes.Equal(huella[:], huellaRegistrada) {
		return resultado, conflicto("La operación ya se usó en una compra con otros datos")
	}
	if !orden.Valid {
		orden.Int64, err = s.crearOrdenCompraDirecta(ctx, tx, p, e)
		if err != nil {
			return resultado, err
		}
		if err := cambioRequerido(tx.ExecContext(ctx, `UPDATE compras_directas_aridos SET orden_id=?
			WHERE usuario_id=? AND operacion=? AND orden_id IS NULL`, orden.Int64, p.ID, e.Operacion)); err != nil {
			return resultado, err
		}
	}
	resultado.OrdenID = orden.Int64
	resultado.Estado = "pendiente"
	if s.usaPagoSimulado() {
		resultado.resultadoPagoSimulado, err = s.confirmarPagoSimulado(ctx, tx, p, entradaPagoSimulado{ID: orden.Int64, RUT: e.RUT})
		if err != nil {
			return resultado, err
		}
		resultado.Estado = "confirmado"
	}
	err = tx.QueryRowContext(ctx, `SELECT folio,monto_clp FROM ordenes_pago_aridos WHERE id=?`, orden.Int64).
		Scan(&resultado.Folio, &resultado.Total)
	return resultado, err
}

func (s *Servidor) crearOrdenCompraDirecta(ctx context.Context, tx *sql.Tx, p perfil, e entradaCompraDirecta) (int64, error) {
	lineas := make([]lineaFlujo, 0, len(e.Lineas))
	var total int64
	for _, l := range e.Lineas {
		var precio, subtotal int64
		err := tx.QueryRowContext(ctx, `SELECT precio_unitario_actual_clp,
			ROUND(CAST(? AS DECIMAL(12,3))*precio_unitario_actual_clp,0)
			FROM materiales WHERE id=? AND activo=1 AND unidad_medida='m3'
			AND precio_unitario_actual_clp BETWEEN 1 AND ? FOR SHARE`, m3(l.Cantidad), l.Material, precioMaximoCotizacion).
			Scan(&precio, &subtotal)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, conflicto("Uno de los materiales ya no está disponible para comprar o no tiene precio")
		}
		if err != nil {
			return 0, err
		}
		if subtotal > maximoTotalCompraDirecta-total {
			return 0, conflicto("El total supera el monto permitido para una compra en línea")
		}
		total += subtotal
		lineas = append(lineas, lineaFlujo{Material: l.Material, Cantidad: l.Cantidad, Precio: precio})
	}
	if total != e.Total {
		return 0, conflicto("El total cambió. Actualiza los precios y revisa la compra antes de pagar")
	}
	var cuenta int64
	var err error
	nota := "Compra directa en el portal"
	if s.usaPagoSimulado() {
		cuenta, err = obtenerCuentaCompraPrueba(ctx, tx)
		nota = "Compra directa de prueba"
	} else {
		cuenta, err = obtenerCuentaCompraFlow(ctx, tx)
	}
	if err != nil {
		return 0, err
	}
	pedido, err := idCompraDirecta(crearPedidoFlujo(ctx, tx, p, entradaFlujo{Lineas: lineas, Nota: nota}))
	if err != nil {
		return 0, err
	}
	cotizacion, err := idCompraDirecta(cotizarFlujo(ctx, tx, p, entradaFlujo{
		ID: pedido, Lineas: lineas, Hasta: time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly),
	}))
	if err != nil {
		return 0, err
	}
	if _, err = aceptarFlujo(ctx, tx, p, entradaFlujo{ID: cotizacion}); err != nil {
		return 0, err
	}
	return idCompraDirecta(emitirOrdenConCuenta(ctx, tx, p, entradaFlujo{ID: cotizacion, Cuenta: cuenta, Nota: nota}, s.usaPagoSimulado()))
}

func idCompraDirecta(resultado any, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	id, valido := resultado.(int64)
	if !valido || id <= 0 {
		return 0, errors.New("la operación no devolvió un identificador de compra")
	}
	return id, nil
}

func obtenerCuentaCompraPrueba(ctx context.Context, tx *sql.Tx) (int64, error) {
	const consulta = `SELECT id FROM cuentas_recaudadoras
		WHERE codigo=? AND banco='Simulación' AND numero_cuenta='PRUEBA'
		AND activa=1 AND admite_flow=0`
	var cuenta int64
	err := tx.QueryRowContext(ctx, consulta, codigoCuentaCompraPrueba).Scan(&cuenta)
	if !errors.Is(err, sql.ErrNoRows) {
		return cuenta, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa)
		VALUES(?,'Compra de prueba','Simulación','Tarjeta simulada','PRUEBA',1)
		ON DUPLICATE KEY UPDATE codigo=cuentas_recaudadoras.codigo`, codigoCuentaCompraPrueba); err != nil {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, consulta, codigoCuentaCompraPrueba).Scan(&cuenta); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, conflicto("Revisa la cuenta de recaudación TARJETA_PRUEBA")
		}
		return 0, err
	}
	return cuenta, nil
}
