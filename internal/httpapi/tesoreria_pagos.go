package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

const enlaceComprobanteDigitalSQL = ` FROM control_retiros_aridos q
	JOIN vista_saldo_cobro_aridos b ON b.orden_id=q.orden_id
	LEFT JOIN retiros_aridos r ON r.id=q.retiro_id
	WHERE q.orden_id=pa.orden_id AND (?=0 OR q.simulado=1)
	AND pa.estado='confirmado' AND pa.monto_clp=o.monto_clp
	AND ((pa.canal IN ('flow','banco','caja_municipal') AND q.simulado=0) OR (pa.canal='simulado' AND q.simulado=1))
	AND b.saldo_clp=0 AND o.estado NOT IN ('anulada','vencida') AND COALESCE(r.estado,'')<>'revocado'`

func aplicarFiltrosPagosTesoreria(w http.ResponseWriter, filtros url.Values, agregar func(string, ...any)) bool {
	if buscar := strings.TrimSpace(filtros.Get("buscar")); buscar != "" {
		if utf8.RuneCountInString(buscar) > 100 {
			escribirError(w, http.StatusBadRequest, "filtro_invalido", "La búsqueda de pagos admite hasta 100 caracteres", nil)
			return false
		}
		patron := "%" + escaparBusquedaFlujo.Replace(buscar) + "%"
		agregar(`(o.folio LIKE ? ESCAPE '!' OR s.nombre LIKE ? ESCAPE '!' OR pa.folio_cobro LIKE ? ESCAPE '!'
			OR pa.referencia_caja LIKE ? ESCAPE '!' OR (pa.canal='banco' AND pa.observaciones LIKE ? ESCAPE '!')
			OR EXISTS (SELECT 1 FROM abonos_aridos_pagos ap JOIN abonos_aridos a ON a.id=ap.abono_id
				WHERE ap.pago_id=pa.id AND a.referencia_bancaria LIKE ? ESCAPE '!'))`, patron, patron, patron, patron, patron, patron)
	}
	switch estado := filtros.Get("estado"); estado {
	case "":
	case "pendiente", "en_revision", "confirmado", "rechazado", "anulado":
		agregar("pa.estado=?", estado)
	default:
		escribirError(w, http.StatusBadRequest, "filtro_invalido", "El estado de pago no es válido", nil)
		return false
	}
	switch filtros.Get("tipo") {
	case "":
	case "real":
		agregar("pa.canal<>'simulado'")
	case "simulado":
		agregar("pa.canal='simulado'")
	default:
		escribirError(w, http.StatusBadRequest, "filtro_invalido", "El tipo de pago no es válido", nil)
		return false
	}
	return true
}

func (s *Servidor) consultarPagosTesoreria(ctx context.Context, consulta string, args []any) (*sql.Rows, error) {
	const columnas = columnasPagosFlujo + ",s.nombre AS cliente,pa.creado_en,"
	if _, err := s.enlaceRetiroQR(""); err == nil {
		conComprobante := columnas + "EXISTS(SELECT 1" + enlaceComprobanteDigitalSQL + ") AS comprobante_disponible"
		filas, err := s.db.QueryContext(ctx, conComprobante+consulta, append([]any{s.modoPruebas}, args...)...)
		if !tablaMySQLNoExiste(err) {
			return filas, err
		}
	}
	return s.db.QueryContext(ctx, columnas+"FALSE AS comprobante_disponible"+consulta, args...)
}

func (s *Servidor) comprobantePagoTesoreria(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("tesoreria") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	var token sql.NullString
	err := s.db.QueryRowContext(r.Context(), `SELECT (SELECT q.token`+enlaceComprobanteDigitalSQL+`)
		FROM pagos_aridos pa JOIN ordenes_pago_aridos o ON o.id=pa.orden_id WHERE pa.id=?`, s.modoPruebas, id).
		Scan(&token)
	if tablaMySQLNoExiste(err) || (err == nil && !token.Valid) {
		err = sql.ErrNoRows
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	r.SetPathValue("token", token.String)
	s.comprobantePagoRetiroQR(w, r)
}
