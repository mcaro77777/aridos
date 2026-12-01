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
	if err := normalizarCompraDirecta(&entrada); err != nil {
		s.errorFlujo(w, err)
		return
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

func normalizarCompraDirecta(e *entradaCompraDirecta) error {
	e.Operacion = strings.ToLower(strings.TrimSpace(e.Operacion))
	if !identificadorCompra.MatchString(e.Operacion) || e.Total <= 0 || e.Total > maximoTotalCompraDirecta {
		return conflicto("Revisa los materiales, las cantidades y el total de la compra")
	}
	rut, valido := normalizarRUTRetiro(e.RUT)
	if !valido {
		return conflicto("Ingresa un RUT válido del comprador")
	}
	e.RUT = rut
	if len(e.Lineas) == 0 || len(e.Lineas) > 100 {
		return conflicto("Agrega entre 1 y 100 materiales")
	}
	sort.Slice(e.Lineas, func(i, j int) bool { return e.Lineas[i].Material < e.Lineas[j].Material })
	var ultimo int64
	for i, linea := range e.Lineas {
		if linea.Material <= ultimo || !cantidadValida(linea.Cantidad) {
			return conflicto("Revisa las cantidades y materiales repetidos")
		}
		ultimo = linea.Material
		e.Lineas[i].Cantidad = math.Round(linea.Cantidad*1000) / 1000
		if e.Lineas[i].Cantidad == 0 {
			return conflicto("La cantidad mínima por material es de 0,001 m³")
		}
	}
	return nil
}

func (s *Servidor) registrarCompraDirecta(ctx context.Context, tx *sql.Tx, p perfil, e entradaCompraDirecta) (resultadoCompraDirecta, error) {
	var resultado resultadoCompraDirecta
	// El cuerpo ya se normalizó y ordenó para que los reintentos equivalentes tengan la misma huella.
	cuerpo, err := json.Marshal(e)
	if err != nil {
		return resultado, err
	}
	orden, err := bloquearOperacionCompra(ctx, tx, p.ID, e, sha256.Sum256(cuerpo))
	if err != nil {
		return resultado, err
	}
	if !orden.Valid {
		orden.Int64, err = s.crearOrdenCompraDirecta(ctx, tx, p, e)
		if err != nil {
			return resultado, err
		}
		if err := vincularOperacionCompra(ctx, tx, p.ID, e.Operacion, orden.Int64); err != nil {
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

func bloquearOperacionCompra(ctx context.Context, tx *sql.Tx, usuario int64, e entradaCompraDirecta, huella [32]byte) (sql.NullInt64, error) {
	var orden sql.NullInt64
	if _, err := tx.ExecContext(ctx, `INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,rut)
		VALUES(?,?,?,?) ON DUPLICATE KEY UPDATE operacion=compras_directas_aridos.operacion`, usuario, e.Operacion, huella[:], e.RUT); err != nil {
		return orden, err
	}
	var huellaRegistrada []byte
	if err := tx.QueryRowContext(ctx, `SELECT huella,orden_id FROM compras_directas_aridos
		WHERE usuario_id=? AND operacion=? FOR UPDATE`, usuario, e.Operacion).Scan(&huellaRegistrada, &orden); err != nil {
		return orden, err
	}
	if !bytes.Equal(huella[:], huellaRegistrada) {
		return sql.NullInt64{}, conflicto("La operación ya se usó en una compra con otros datos")
	}
	return orden, nil
}

func vincularOperacionCompra(ctx context.Context, tx *sql.Tx, usuario int64, operacion string, orden int64) error {
	return cambioRequerido(tx.ExecContext(ctx, `UPDATE compras_directas_aridos SET orden_id=?
		WHERE usuario_id=? AND operacion=? AND orden_id IS NULL`, orden, usuario, operacion))
}

func valorarCompraDirecta(ctx context.Context, tx *sql.Tx, e entradaCompraDirecta) ([]lineaFlujo, error) {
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
			return nil, conflicto("Uno de los materiales ya no está disponible para comprar o no tiene precio")
		}
		if err != nil {
			return nil, err
		}
		if subtotal > maximoTotalCompraDirecta-total {
			return nil, conflicto("El total supera el monto permitido para una compra")
		}
		total += subtotal
		lineas = append(lineas, lineaFlujo{Material: l.Material, Cantidad: l.Cantidad, Precio: precio})
	}
	if total != e.Total {
		return nil, conflicto("El total cambió. Actualiza los precios y revisa la compra antes de pagar")
	}
	return lineas, nil
}

func (s *Servidor) crearOrdenCompraDirecta(ctx context.Context, tx *sql.Tx, p perfil, e entradaCompraDirecta) (int64, error) {
	lineas, err := valorarCompraDirecta(ctx, tx, e)
	if err != nil {
		return 0, err
	}
	var cuenta int64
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
	return emitirCompraDirecta(ctx, tx, p, pedido, lineas, cuenta, nota, s.usaPagoSimulado(), false)
}

func emitirCompraDirecta(ctx context.Context, tx *sql.Tx, p perfil, pedido int64, lineas []lineaFlujo, cuenta int64, nota string, simulada, presencial bool) (int64, error) {
	cotizacion, err := idCompraDirecta(cotizarFlujo(ctx, tx, p, entradaFlujo{
		ID: pedido, Lineas: lineas, Hasta: time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly),
	}))
	if err != nil {
		return 0, err
	}
	if presencial {
		err = aceptarCotizacionRegistrada(ctx, tx, p.ID, cotizacion)
	} else {
		_, err = aceptarFlujo(ctx, tx, p, entradaFlujo{ID: cotizacion})
	}
	if err != nil {
		return 0, err
	}
	return idCompraDirecta(emitirOrdenConCuenta(ctx, tx, p, entradaFlujo{ID: cotizacion, Cuenta: cuenta, Nota: nota}, simulada))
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
