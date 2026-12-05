package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-sql-driver/mysql"
)

type compraDelPortal struct {
	OrdenID     *int64   `json:"ordenId"`
	Folio       string   `json:"folio"`
	Total       *int64   `json:"total"`
	Estado      string   `json:"estado"`
	Fecha       string   `json:"fecha"`
	Token       *string  `json:"token,omitempty"`
	Simulado    bool     `json:"simulado"`
	Comprobante *string  `json:"comprobante,omitempty"`
	Planta      *string  `json:"planta,omitempty"`
	PendienteM3 *float64 `json:"pendienteM3,omitempty"`
	PuedePagar  bool     `json:"puedePagar"`
}

func tablaMySQLNoExiste(err error) bool {
	var e *mysql.MySQLError
	return errors.As(err, &e) && e.Number == 1146
}

func estadoSeguimientoCompraSQL(expresionQR string) string {
	return `CASE
		WHEN r.estado='revocado' THEN 'revocado'
		WHEN ` + expresionQR + ` IS NOT NULL AND (b.saldo_clp<>0 OR o.estado IN ('anulada','vencida')) THEN 'pago_no_vigente'
		WHEN o.estado IN ('anulada','vencida') THEN 'anulada'
		WHEN r.estado='cerrado' THEN 'cerrado'
		WHEN r.estado='autorizado' AND EXISTS(SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=r.id AND a.entregado_m3>0) THEN 'parcial'
		WHEN r.estado='autorizado' THEN 'autorizado'
		WHEN b.saldo_clp=0 THEN 'pendiente_validacion'
		WHEN pa.estado='en_revision' THEN 'en_revision'
		WHEN pa.estado='rechazado' THEN 'rechazado'
		ELSE 'pendiente' END`
}

func (s *Servidor) listarComprasDelPortal(w http.ResponseWriter, r *http.Request) {
	pagina := 1
	if valor := r.URL.Query().Get("pagina"); valor != "" {
		numero, err := strconv.ParseUint(valor, 10, 16)
		if err != nil || numero == 0 {
			escribirError(w, http.StatusBadRequest, "pagina_invalida", "Indica una página válida", nil)
			return
		}
		pagina = int(numero)
	}
	ctx := r.Context()
	usuario := perfilActual(r).ID
	filas, err := s.comprasDelPortal(ctx, usuario, pagina, true)
	if tablaMySQLNoExiste(err) && !s.modoPruebas {
		// Permite consultar las compras anteriores mientras se instala el esquema de compra directa.
		filas, err = s.comprasDelPortal(ctx, usuario, pagina, false)
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	const porPagina = 20
	siguiente := len(filas) > porPagina
	if siguiente {
		filas = filas[:porPagina]
	}
	var habilitado *bool
	for i := range filas {
		if filas[i].PuedePagar {
			if habilitado == nil {
				valor := !s.usaPagoSimulado() && s.compraDirectaActiva(ctx)
				habilitado = &valor
			}
			filas[i].PuedePagar = *habilitado
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas, "siguiente": siguiente})
}

func (s *Servidor) comprasDelPortal(ctx context.Context, usuario int64, pagina int, conQR bool) ([]compraDelPortal, error) {
	const porPagina = 20
	qrCampos, qrJoin, qrAlcance := "NULL,?,NULL,NULL", "", ""
	operacionPago := "0"
	args := []any{s.modoPruebas, usuario}
	if conQR {
		qrCampos = "q.token,COALESCE(q.simulado,?),q.comprobante_folio,p.nombre"
		qrJoin = ` LEFT JOIN compras_directas_aridos d ON d.orden_id=o.id
			LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id
			LEFT JOIN plantas p ON p.id=q.planta_id`
		qrAlcance = ` AND (d.usuario_id IS NULL OR d.usuario_id=?) AND (?=0 OR q.simulado=1 OR q.token IS NULL)`
		operacionPago = `d.usuario_id IS NOT NULL AND q.token IS NULL AND o.estado='emitida'
			AND b.saldo_clp>0 AND (o.vence_en IS NULL OR o.vence_en>=UTC_TIMESTAMP(3))
			AND (pa.id IS NULL OR (pa.canal='flow' AND (pa.estado='rechazado' OR (pa.estado='pendiente' AND pa.observaciones LIKE 'https://%'))))`
		args = append(args, usuario, s.modoPruebas)
	}
	folioQR := "NULL"
	if conQR {
		folioQR = "q.token"
	}
	args = append(args, cuentaCajaTramites, s.modoPruebas, usuario, porPagina+1, (pagina-1)*porPagina)
	consulta := `SELECT orden_id,folio,total,estado,fecha,token,simulado,comprobante,planta,pendiente,puede_pagar
		FROM (
			SELECT o.id AS orden_id,o.folio,o.monto_clp AS total,
				` + estadoSeguimientoCompraSQL(folioQR) + ` AS estado,o.emitida_en AS fecha,
				` + qrCampos + `,
				(SELECT SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3) FROM reservas_aridos a WHERE a.retiro_id=r.id) AS pendiente,
				(` + operacionPago + `) AS puede_pagar,o.id AS id_orden
			FROM ordenes_pago_aridos o
			JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
			JOIN pedidos_aridos pe ON pe.id=c.pedido_id
			JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
			LEFT JOIN retiros_aridos r ON r.orden_id=o.id
			LEFT JOIN pagos_aridos pa ON pa.id=(SELECT p0.id FROM pagos_aridos p0 WHERE p0.orden_id=o.id ORDER BY p0.id DESC LIMIT 1)` + qrJoin + `
			WHERE EXISTS(SELECT 1 FROM usuarios_solicitantes u WHERE u.usuario_id=? AND u.solicitante_id=pe.solicitante_id)` + qrAlcance + `
			AND NOT EXISTS(SELECT 1 FROM cuentas_recaudadoras cuenta WHERE cuenta.id=o.cuenta_recaudadora_id AND cuenta.codigo=?)
			UNION ALL
			SELECT NULL,h.codigo_referencia,h.valor_total_comprado_clp,
				CASE WHEN h.estado_registro='anulada' THEN 'anulada' ELSE 'anterior' END,h.fecha_compra,
				NULL,?,NULL,NULL,GREATEST(h.cantidad_total_pendiente,0),0,h.solicitud_id
			FROM vista_resumen_solicitudes h
			WHERE EXISTS(SELECT 1 FROM usuarios_solicitantes u WHERE u.usuario_id=? AND u.solicitante_id=h.solicitante_id)
			AND NOT EXISTS(SELECT 1 FROM ordenes_pago_aridos o WHERE o.solicitud_id=h.solicitud_id)
		) AS compras(orden_id,folio,total,estado,fecha,token,simulado,comprobante,planta,pendiente,puede_pagar,id_orden)
		ORDER BY fecha DESC,(orden_id IS NOT NULL) DESC,id_orden DESC LIMIT ? OFFSET ?`
	rows, err := s.db.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	filas := []compraDelPortal{}
	for rows.Next() {
		var fila compraDelPortal
		var fecha time.Time
		if err := rows.Scan(&fila.OrdenID, &fila.Folio, &fila.Total, &fila.Estado, &fecha, &fila.Token, &fila.Simulado,
			&fila.Comprobante, &fila.Planta, &fila.PendienteM3, &fila.PuedePagar); err != nil {
			return nil, err
		}
		fila.Fecha = fecha.Format(time.RFC3339)
		if fila.OrdenID == nil {
			fila.Fecha = fecha.Format(time.DateOnly)
		}
		switch fila.Estado {
		case "revocado", "pago_no_vigente", "anulada":
			fila.Token = nil
		}
		filas = append(filas, fila)
	}
	return filas, rows.Err()
}

func (s *Servidor) perfilCompraDelPortal(w http.ResponseWriter, r *http.Request) {
	var rut *string
	usuario := perfilActual(r).ID
	err := s.db.QueryRowContext(r.Context(), `SELECT q.rut
		FROM control_retiros_aridos q JOIN compras_directas_aridos d ON d.orden_id=q.orden_id
		JOIN ordenes_pago_aridos o ON o.id=q.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
		JOIN pedidos_aridos p ON p.id=c.pedido_id
		WHERE d.usuario_id=? AND q.simulado IN (?,?) AND EXISTS(SELECT 1 FROM usuarios_solicitantes u
			WHERE u.usuario_id=d.usuario_id AND u.solicitante_id=p.solicitante_id)
		ORDER BY q.simulado,q.creado_en DESC,q.orden_id DESC LIMIT 1`, usuario, s.modoPruebas, s.usaPagoSimulado()).Scan(&rut)
	if err != nil && !errors.Is(err, sql.ErrNoRows) && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"rut": rut})
}
