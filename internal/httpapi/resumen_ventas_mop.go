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
	Material string `json:"material"`
	avanceResumenVentasMOP
	PendienteM3 float64 `json:"pendienteM3"`
}

type resumenVentasMOP struct {
	Iniciadas            int64                      `json:"iniciadas"`
	PendientesValidacion int64                      `json:"pendientesValidacion"`
	PendientesPago       int64                      `json:"pendientesPago"`
	Autorizadas          int64                      `json:"autorizadas"`
	Retiradas            int64                      `json:"retiradas"`
	AvanceGeneral        avanceResumenVentasMOP     `json:"avanceGeneral"`
	Materiales           []materialResumenVentasMOP `json:"materiales"`
}

func (s *Servidor) resumenVentasMOP(w http.ResponseWriter, r *http.Request) {
	datos, err := s.consultarResumenVentasMOP(r.Context(), true)
	if tablaMySQLNoExiste(err) {
		datos, err = s.consultarResumenVentasMOP(r.Context(), false)
	}
	if tablaMySQLNoExiste(err) {
		datos, err = resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}, nil
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, datos)
}

func (s *Servidor) consultarResumenVentasMOP(ctx context.Context, directas bool) (resumenVentasMOP, error) {
	desde, estado, _, donde := origenConsultaVentasMOP(directas)
	const porValidar = "('pendiente_validacion','confirmado')"
	consulta := `WITH ventas AS (
		SELECT o.cotizacion_id,q.retiro_id,` + estado + ` AS estado` + desde + donde + `
	), conteos AS (
		SELECT COUNT(CASE WHEN v.estado IN ('pendiente','en_revision') THEN 1 END) pendientes_pago,
		       COUNT(CASE WHEN v.estado IN ` + porValidar + ` THEN 1 END) pendientes_validacion,
		       COUNT(CASE WHEN v.estado='autorizado' AND EXISTS (
		           SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=v.retiro_id
		           AND a.cantidad_m3>a.entregado_m3+a.liberado_m3
		       ) THEN 1 END) autorizadas,
		       COUNT(CASE WHEN v.estado='cerrado' THEN 1 END) retiradas
		FROM ventas v
	), volumen AS (
		SELECT l.material_id, CAST(SUM(l.cantidad_m3)*1000 AS UNSIGNED) comprado,
		       CAST(SUM(COALESCE((SELECT SUM(a.entregado_m3) FROM reservas_aridos a
		           WHERE a.retiro_id=v.retiro_id AND a.material_id=l.material_id),0))*1000 AS UNSIGNED) entregado
		FROM ventas v JOIN cotizaciones_aridos_materiales l ON l.cotizacion_id=v.cotizacion_id
		WHERE v.estado IN ` + porValidar + ` OR v.estado IN ('autorizado','cerrado')
		GROUP BY l.material_id
	)
	SELECT c.pendientes_pago,c.pendientes_validacion,c.autorizadas,c.retiradas,
	       m.nombre,COALESCE(v.comprado,0),COALESCE(v.entregado,0)
	FROM conteos c
	LEFT JOIN volumen v ON TRUE
	LEFT JOIN materiales m ON m.id=v.material_id
	ORDER BY m.nombre,m.id`

	datos := resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}
	rows, err := s.db.QueryContext(ctx, consulta, s.modoPruebas)
	if err != nil {
		return datos, err
	}
	defer rows.Close()
	var totalComprado, totalEntregado int64
	for rows.Next() {
		var material sql.NullString
		var comprado, entregado int64
		if err := rows.Scan(&datos.PendientesPago, &datos.PendientesValidacion, &datos.Autorizadas, &datos.Retiradas,
			&material, &comprado, &entregado); err != nil {
			return datos, err
		}
		if material.Valid {
			datos.Materiales = append(datos.Materiales, materialResumenVentasMOP{
				Material: material.String, avanceResumenVentasMOP: volumenResumenVentasMOP(comprado, entregado),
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
