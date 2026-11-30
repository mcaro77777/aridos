package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

type compraAtencion struct {
	OrdenID     int64     `json:"ordenId"`
	Folio       string    `json:"folio"`
	Cliente     string    `json:"cliente"`
	Fecha       time.Time `json:"fecha"`
	Total       int64     `json:"total"`
	Estado      string    `json:"estado"`
	Simulado    bool      `json:"simulado"`
	Comprobante *string   `json:"comprobante,omitempty"`
	Planta      *string   `json:"planta,omitempty"`
	PendienteM3 *float64  `json:"pendienteM3,omitempty"`
}

type materialCompraAtencion struct {
	Nombre      string  `json:"material"`
	CantidadM3  float64 `json:"cantidadM3"`
	EntregadoM3 float64 `json:"entregadoM3"`
	PendienteM3 float64 `json:"pendienteM3"`
}

const desdeComprasAtencion = ` FROM compras_directas_aridos d
JOIN ordenes_pago_aridos o ON o.id=d.orden_id
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
JOIN pedidos_aridos pe ON pe.id=c.pedido_id
JOIN solicitantes cl ON cl.id=pe.solicitante_id
JOIN usuarios u ON u.id=d.usuario_id
JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id
LEFT JOIN retiros_aridos r ON r.orden_id=o.id
LEFT JOIN plantas p ON p.id=q.planta_id
LEFT JOIN pagos_aridos pa ON pa.id=(SELECT p0.id FROM pagos_aridos p0 WHERE p0.orden_id=o.id ORDER BY p0.id DESC LIMIT 1)
WHERE (?=0 OR q.simulado=1 OR q.token IS NULL)`

func columnasCompraAtencion() string {
	return `o.id,o.folio,cl.nombre,o.emitida_en,o.monto_clp,` + estadoSeguimientoCompraSQL("q.token") + `,
		COALESCE(q.simulado,pa.canal='simulado',0),q.comprobante_folio,p.nombre,
		(SELECT SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3) FROM reservas_aridos a WHERE a.retiro_id=r.id)`
}

func destinosCompraAtencion(c *compraAtencion) []any {
	return []any{&c.OrdenID, &c.Folio, &c.Cliente, &c.Fecha, &c.Total, &c.Estado,
		&c.Simulado, &c.Comprobante, &c.Planta, &c.PendienteM3}
}

var escaparBusquedaAtencion = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func (s *Servidor) listarComprasAtencion(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("atencion_municipal") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	buscar := strings.TrimSpace(r.URL.Query().Get("buscar"))
	if utf8.RuneCountInString(buscar) > 254 {
		escribirError(w, http.StatusBadRequest, "busqueda_invalida", "La búsqueda admite hasta 254 caracteres", nil)
		return
	}
	const limite = 20
	const rutCompra = "COALESCE(q.rut,d.rut)"
	consulta := "SELECT " + columnasCompraAtencion() + desdeComprasAtencion
	args := []any{s.modoPruebas}
	if buscar != "" {
		patron := "%" + escaparBusquedaAtencion.Replace(buscar) + "%"
		consulta += ` AND (o.folio LIKE ? ESCAPE '!' OR q.comprobante_folio LIKE ? ESCAPE '!'
			OR cl.nombre LIKE ? ESCAPE '!' OR u.correo LIKE ? ESCAPE '!'`
		args = append(args, patron, patron, patron, patron)
		if rut, valido := normalizarRUTRetiro(buscar); valido {
			consulta += " OR " + rutCompra + "=?"
			args = append(args, rut)
		}
		consulta += ")"
	}
	consulta += " ORDER BY o.emitida_en DESC,o.id DESC LIMIT ?"
	args = append(args, limite+1)
	w.Header().Set("Cache-Control", "no-store")
	filas := []compraAtencion{}
	rows, err := s.db.QueryContext(r.Context(), consulta, args...)
	var errorMySQL *mysql.MySQLError
	if errors.As(err, &errorMySQL) && errorMySQL.Number == 1054 && strings.Contains(errorMySQL.Message, "'d.rut'") {
		// Las instalaciones QR anteriores solo guardaban el RUT al confirmar el pago.
		rows, err = s.db.QueryContext(r.Context(), strings.Replace(consulta, rutCompra, "q.rut", 1), args...)
	}
	if tablaMySQLNoExiste(err) {
		escribirJSON(w, http.StatusOK, map[string]any{"filas": filas, "hayMas": false, "disponible": false})
		return
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var compra compraAtencion
		if err = rows.Scan(destinosCompraAtencion(&compra)...); err != nil {
			s.errorFlujo(w, err)
			return
		}
		filas = append(filas, compra)
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	hayMas := len(filas) > limite
	if hayMas {
		filas = filas[:limite]
	}
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas, "hayMas": hayMas, "disponible": true})
}

func (s *Servidor) obtenerCompraAtencion(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("atencion_municipal") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, valido := idRuta(w, r)
	if !valido {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	var compra compraAtencion
	var cotizacion int64
	var retiro sql.NullInt64
	consulta := "SELECT " + columnasCompraAtencion() + ",o.cotizacion_id,r.id" + desdeComprasAtencion + " AND o.id=?"
	err = tx.QueryRowContext(ctx, consulta, s.modoPruebas, id).
		Scan(append(destinosCompraAtencion(&compra), &cotizacion, &retiro)...)
	if tablaMySQLNoExiste(err) {
		err = sql.ErrNoRows
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	lineas, err := materialesDeRetiroQR(ctx, tx, cotizacion, retiro)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	materiales := make([]materialCompraAtencion, 0, len(lineas))
	for _, linea := range lineas {
		materiales = append(materiales, materialCompraAtencion{
			Nombre: linea.Material, CantidadM3: linea.Cantidad, EntregadoM3: linea.Entregado, PendienteM3: linea.Pendiente,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, struct {
		compraAtencion
		Materiales []materialCompraAtencion `json:"materiales"`
	}{compra, materiales})
}
