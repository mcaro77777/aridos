package httpapi

import (
	"net/http"
	"time"
)

func (s *Servidor) resumenFlujo(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("mop", "tesoreria") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	desde, hasta := r.URL.Query().Get("desde"), r.URL.Query().Get("hasta")
	ahora := time.Now()
	if desde == "" {
		desde = time.Date(ahora.Year(), ahora.Month(), 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	if hasta == "" {
		hasta = ahora.Format(time.DateOnly)
	}
	d, errD := time.Parse(time.DateOnly, desde)
	h, errH := time.Parse(time.DateOnly, hasta)
	if errD != nil || errH != nil || h.Before(d) || h.Sub(d) > 3660*24*time.Hour {
		s.errorFlujo(w, conflicto("Revisa el rango de fechas"))
		return
	}
	dias := int(h.Sub(d)/(24*time.Hour)) + 1
	q := `WITH periodos AS (
		SELECT 'Seleccionado' periodo,CAST(? AS DATE) inicio,CAST(? AS DATE) fin
		UNION ALL SELECT 'Anterior',CAST(? AS DATE),CAST(? AS DATE)
	), pagos_por_compra AS (
		SELECT p.orden_id,MAX(p.pagado_en) AS fecha_pago,MAX(p.canal='simulado') AS simulado
		FROM pagos_aridos p WHERE p.estado='confirmado' GROUP BY p.orden_id
	), compras AS (
		SELECT p.fecha_pago,p.simulado FROM pagos_por_compra p
		JOIN ordenes_pago_aridos o ON o.id=p.orden_id
		JOIN vista_saldo_cobro_aridos b ON b.orden_id=p.orden_id
		WHERE o.estado<>'anulada' AND b.saldo_clp<=0
	)
	SELECT t.periodo,t.inicio,t.fin,
		(SELECT COUNT(*) FROM ordenes_pago_aridos o WHERE o.emitida_en>=t.inicio AND o.emitida_en<DATE_ADD(t.fin,INTERVAL 1 DAY) AND o.estado<>'anulada') AS ordenes,
		(SELECT COALESCE(SUM(o.monto_clp),0) FROM ordenes_pago_aridos o WHERE o.emitida_en>=t.inicio AND o.emitida_en<DATE_ADD(t.fin,INTERVAL 1 DAY) AND o.estado<>'anulada' AND NOT ` + ordenConPagoSimuladoSQL + `) AS emitido_clp,
		(SELECT COALESCE(SUM(p.monto_clp),0) FROM pagos_aridos p WHERE p.pagado_en>=t.inicio AND p.pagado_en<DATE_ADD(t.fin,INTERVAL 1 DAY) AND p.estado='confirmado' AND p.canal<>'simulado') AS pagado_clp,
		(SELECT COALESCE(SUM(a.monto_neto_clp),0) FROM abonos_aridos a WHERE a.fecha_abono BETWEEN t.inicio AND t.fin AND a.estado='conciliado') AS conciliado_clp,
		(SELECT COUNT(*) FROM viajes_aridos v JOIN entregas e ON e.id=v.entrega_id WHERE e.fecha_entrega BETWEEN t.inicio AND t.fin AND e.estado='confirmada') AS viajes,
		(SELECT COALESCE(SUM(em.cantidad_entregada),0) FROM viajes_aridos v JOIN entregas e ON e.id=v.entrega_id JOIN entregas_materiales em ON em.entrega_id=e.id WHERE e.fecha_entrega BETWEEN t.inicio AND t.fin AND e.estado='confirmada') AS despachado_m3,
		(SELECT COUNT(*) FROM compras c WHERE c.fecha_pago>=t.inicio AND c.fecha_pago<DATE_ADD(t.fin,INTERVAL 1 DAY) AND c.simulado=0) AS compras_pagadas,
		(SELECT COUNT(*) FROM compras c WHERE c.fecha_pago>=t.inicio AND c.fecha_pago<DATE_ADD(t.fin,INTERVAL 1 DAY) AND c.simulado=1) AS compras_simuladas
	FROM periodos t ORDER BY t.inicio DESC`
	rows, err := s.db.QueryContext(r.Context(), q, desde, hasta, d.AddDate(0, 0, -dias).Format(time.DateOnly), d.AddDate(0, 0, -1).Format(time.DateOnly))
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	cs, err := rows.Columns()
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	datos, err := leerFilasFlujo(rows, cs)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, 200, map[string]any{"columnas": cs, "filas": datos})
}
