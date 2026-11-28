package httpapi

import (
	"database/sql"
	"net/http"
	"time"
)

const diasVigenciaSugeridaCotizacion = 7

type lineaPropuestaCotizacion struct {
	MaterialID     int64   `json:"material_id"`
	Material       string  `json:"material"`
	CantidadM3     float64 `json:"cantidad_m3"`
	Precio         *int64  `json:"precio"`
	MaterialActivo bool    `json:"material_activo"`
}

type propuestaCotizacion struct {
	PedidoID      int64                      `json:"pedido_id"`
	Cliente       string                     `json:"cliente"`
	Hasta         string                     `json:"hasta"`
	Observaciones string                     `json:"observaciones"`
	AccesoPortal  bool                       `json:"acceso_portal"`
	Lineas        []lineaPropuestaCotizacion `json:"lineas"`
}

func (s *Servidor) proponerCotizacionFlujo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !perfilActual(r).permite("atencion_municipal") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}

	rows, err := s.db.QueryContext(r.Context(), `
		SELECT s.nombre,p.estado,COALESCE(p.observaciones,''),`+accesoPortalSolicitanteSQL+`,
			m.id,m.nombre,l.cantidad_m3,
			CASE WHEN m.activo=1 AND m.unidad_medida='m3' AND m.precio_unitario_actual_clp BETWEEN 1 AND ?
				THEN m.precio_unitario_actual_clp END,
			COALESCE(m.activo=1 AND m.unidad_medida='m3',0)
		FROM pedidos_aridos p
		JOIN solicitantes s ON s.id=p.solicitante_id
		LEFT JOIN pedidos_aridos_materiales l ON l.pedido_id=p.id
		LEFT JOIN materiales m ON m.id=l.material_id
		WHERE p.id=? ORDER BY m.nombre,m.id`, precioMaximoCotizacion, id)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()

	propuesta := propuestaCotizacion{PedidoID: id}
	var estado string
	for rows.Next() {
		var materialID, precio sql.NullInt64
		var material sql.NullString
		var cantidad sql.NullFloat64
		var activo bool
		if err := rows.Scan(&propuesta.Cliente, &estado, &propuesta.Observaciones, &propuesta.AccesoPortal,
			&materialID, &material, &cantidad, &precio, &activo); err != nil {
			s.errorFlujo(w, err)
			return
		}
		if estado != "recibido" && estado != "en_revision" {
			s.errorFlujo(w, conflicto("La solicitud ya no está pendiente de cotizar"))
			return
		}
		if materialID.Valid {
			linea := lineaPropuestaCotizacion{
				MaterialID: materialID.Int64, Material: material.String, CantidadM3: cantidad.Float64, MaterialActivo: activo,
			}
			if precio.Valid {
				linea.Precio = &precio.Int64
			}
			propuesta.Lineas = append(propuesta.Lineas, linea)
		}
	}
	if err := rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	if estado == "" {
		escribirError(w, http.StatusNotFound, "pedido_inexistente", "No se encontró la solicitud", nil)
		return
	}
	if len(propuesta.Lineas) == 0 {
		s.errorFlujo(w, conflicto("La solicitud no tiene materiales para cotizar"))
		return
	}
	propuesta.Hasta = time.Now().UTC().AddDate(0, 0, diasVigenciaSugeridaCotizacion).Format(time.DateOnly)
	escribirJSON(w, http.StatusOK, propuesta)
}
