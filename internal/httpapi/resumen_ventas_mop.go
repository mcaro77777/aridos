package httpapi

import (
	"context"
	"database/sql"
	"math"
	"net/http"
)

type avanceResumenVentasMOP struct {
	CompradoM3  float64 `json:"compradoM3"`
	EntregadoM3 float64 `json:"entregadoM3"`
	Porcentaje  int64   `json:"porcentaje"`
}

type materialResumenVentasMOP struct {
	MaterialID int64  `json:"materialId"`
	Material   string `json:"material"`
	avanceResumenVentasMOP
	PendienteM3 float64 `json:"pendienteM3"`
}

// Los indicadores y su detalle usan la misma definición de cada grupo de ventas.
func condicionEtapaResumenMOP(etapa, estado, retiro string) string {
	pago := estado + " IN ('pendiente','en_revision')"
	validacion := estado + " IN ('pendiente_validacion','confirmado')"
	autorizada := "(" + estado + "='autorizado' AND EXISTS (SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=" + retiro +
		" AND a.cantidad_m3>a.entregado_m3+a.liberado_m3))"
	retirada := estado + "='cerrado'"
	switch etapa {
	case "pendientesPago":
		return pago
	case "pendientesValidacion":
		return validacion
	case "iniciadas":
		return "(" + pago + " OR " + validacion + ")"
	case "autorizadas":
		return autorizada
	case "retiradas":
		return retirada
	case "pagadas":
		return estado + " IN ('pendiente_validacion','confirmado','autorizado','cerrado')"
	case "todas":
		return "(" + pago + " OR " + validacion + " OR " + autorizada + " OR " + retirada + ")"
	}
	return ""
}

type resumenVentasMOP struct {
	Iniciadas            int64                      `json:"iniciadas"`
	PendientesValidacion int64                      `json:"pendientesValidacion"`
	PendientesPago       int64                      `json:"pendientesPago"`
	Autorizadas          int64                      `json:"autorizadas"`
	Retiradas            int64                      `json:"retiradas"`
	AvanceGeneral        avanceResumenVentasMOP     `json:"avanceGeneral"`
	Materiales           []materialResumenVentasMOP `json:"materiales"`
	Cobros               cobrosResumenMOP           `json:"cobros"`
	Stock                stockResumenMOP            `json:"stock"`
}

type cobrosResumenMOP struct {
	RealClp     int64 `json:"realClp"`
	SimuladoClp int64 `json:"simuladoClp"`
}

type stockResumenMOP struct {
	FisicoM3     float64 `json:"fisicoM3"`
	ReservadoM3  float64 `json:"reservadoM3"`
	DisponibleM3 float64 `json:"disponibleM3"`
}

func (s *Servidor) resumenVentasMOP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	datos, err := s.consultarResumenVentasMOP(ctx, tx, true)
	if tablaMySQLNoExiste(err) {
		datos, err = s.consultarResumenVentasMOP(ctx, tx, false)
	}
	if tablaMySQLNoExiste(err) {
		datos, err = resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}, nil
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(i.fisico_m3),0),COALESCE(SUM(i.reservado_m3),0),
		COALESCE(SUM(i.fisico_m3-i.reservado_m3),0) FROM inventario_aridos i
		JOIN plantas p ON p.id=i.planta_id WHERE p.activa=1`).
		Scan(&datos.Stock.FisicoM3, &datos.Stock.ReservadoM3, &datos.Stock.DisponibleM3)
	if err != nil && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, datos)
}

func (s *Servidor) consultarResumenVentasMOP(ctx context.Context, tx *sql.Tx, directas bool) (resumenVentasMOP, error) {
	desde, estado, simulado, donde := origenConsultaVentasMOP(directas)
	etapa := func(grupo string) string { return condicionEtapaResumenMOP(grupo, "v.estado", "v.retiro_id") }
	consulta := `WITH ventas AS (
		SELECT o.cotizacion_id,o.monto_clp,q.retiro_id,` + estado + ` AS estado,` + simulado + ` AS simulado` + desde + donde + `
	), conteos AS (
		SELECT COUNT(CASE WHEN ` + etapa("pendientesPago") + ` THEN 1 END) pendientes_pago,
		       COUNT(CASE WHEN ` + etapa("pendientesValidacion") + ` THEN 1 END) pendientes_validacion,
		       COUNT(CASE WHEN ` + etapa("autorizadas") + ` THEN 1 END) autorizadas,
		       COUNT(CASE WHEN ` + etapa("retiradas") + ` THEN 1 END) retiradas,
		       COALESCE(SUM(CASE WHEN ` + etapa("pagadas") + ` AND v.simulado=0 THEN v.monto_clp END),0) real_clp,
		       COALESCE(SUM(CASE WHEN ` + etapa("pagadas") + ` AND v.simulado=1 THEN v.monto_clp END),0) simulado_clp
		FROM ventas v
	), volumen AS (
		SELECT l.material_id, CAST(SUM(l.cantidad_m3)*1000 AS UNSIGNED) comprado,
		       CAST(SUM(COALESCE((SELECT SUM(a.entregado_m3) FROM reservas_aridos a
		           WHERE a.retiro_id=v.retiro_id AND a.material_id=l.material_id),0))*1000 AS UNSIGNED) entregado
		FROM ventas v JOIN cotizaciones_aridos_materiales l ON l.cotizacion_id=v.cotizacion_id
		WHERE ` + etapa("pagadas") + `
		GROUP BY l.material_id
	)
	SELECT c.pendientes_pago,c.pendientes_validacion,c.autorizadas,c.retiradas,c.real_clp,c.simulado_clp,
	       COALESCE(m.id,0),m.nombre,COALESCE(v.comprado,0),COALESCE(v.entregado,0)
	FROM conteos c
	LEFT JOIN volumen v ON TRUE
	LEFT JOIN materiales m ON m.id=v.material_id
	ORDER BY m.nombre,m.id`

	datos := resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}
	rows, err := tx.QueryContext(ctx, consulta, s.modoPruebas)
	if err != nil {
		return datos, err
	}
	defer rows.Close()
	var totalComprado, totalEntregado int64
	for rows.Next() {
		var material sql.NullString
		var id, comprado, entregado int64
		if err := rows.Scan(&datos.PendientesPago, &datos.PendientesValidacion, &datos.Autorizadas, &datos.Retiradas,
			&datos.Cobros.RealClp, &datos.Cobros.SimuladoClp, &id, &material, &comprado, &entregado); err != nil {
			return datos, err
		}
		if material.Valid {
			datos.Materiales = append(datos.Materiales, materialResumenVentasMOP{
				MaterialID: id, Material: material.String, avanceResumenVentasMOP: volumenResumenVentasMOP(comprado, entregado),
				PendienteM3: float64(max(0, comprado-entregado)) / 1000,
			})
		}
		totalComprado += comprado
		totalEntregado += entregado
	}
	if err := rows.Err(); err != nil {
		return datos, err
	}
	datos.Iniciadas = datos.PendientesPago + datos.PendientesValidacion
	datos.AvanceGeneral = volumenResumenVentasMOP(totalComprado, totalEntregado)
	return datos, nil
}

func volumenResumenVentasMOP(comprado, entregado int64) avanceResumenVentasMOP {
	volumen := avanceResumenVentasMOP{CompradoM3: float64(comprado) / 1000, EntregadoM3: float64(entregado) / 1000}
	switch {
	case comprado <= 0 || entregado <= 0:
		return volumen
	case entregado >= comprado:
		volumen.Porcentaje = 100
	default:
		volumen.Porcentaje = max(1, min(99, int64(math.Round(100*float64(entregado)/float64(comprado)))))
	}
	return volumen
}
