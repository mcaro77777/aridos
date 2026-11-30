package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

const accionPrecioActualizado = "precio-actualizado"

type precioArido struct {
	ID           int64  `json:"id"`
	Codigo       string `json:"codigo"`
	Nombre       string `json:"nombre"`
	Unidad       string `json:"unidad"`
	PrecioActual *int64 `json:"precioActual"`
}

type detallePrecioArido struct {
	Anterior *int64 `json:"anterior"`
	Nuevo    *int64 `json:"nuevo"`
	Motivo   string `json:"motivo"`
}

type cambioPrecioArido struct {
	detallePrecioArido
	ID            int64     `json:"id"`
	RegistradoPor string    `json:"registradoPor"`
	RegistradoEn  time.Time `json:"registradoEn"`
}

func (s *Servidor) registrarRutasPrecios(mux *http.ServeMux) {
	mux.Handle("GET /api/flujo/precios-aridos", s.autenticar(http.HandlerFunc(s.listarPreciosAridos)))
	mux.Handle("GET /api/flujo/precios-aridos/{id}/historial", s.autenticar(http.HandlerFunc(s.historialPrecioArido)))
	mux.Handle("PUT /api/flujo/precios-aridos/{id}", s.autenticar(http.HandlerFunc(s.actualizarPrecioArido)))
}

func (s *Servidor) listarPreciosAridos(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,codigo,nombre,unidad_medida,precio_unitario_actual_clp
		FROM materiales WHERE activo=1 AND unidad_medida='m3' ORDER BY nombre,id`)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	filas := []precioArido{}
	for rows.Next() {
		var fila precioArido
		if err := rows.Scan(&fila.ID, &fila.Codigo, &fila.Nombre, &fila.Unidad, &fila.PrecioActual); err != nil {
			s.errorFlujo(w, err)
			return
		}
		filas = append(filas, fila)
	}
	if err := rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas})
}

func (s *Servidor) historialPrecioArido(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.detalle,COALESCE(u.nombre,'Sistema'),a.ocurrido_en
		FROM auditoria_aridos a LEFT JOIN usuarios u ON u.id=a.usuario_id
		WHERE a.entidad='material' AND a.entidad_id=? AND a.accion=? ORDER BY a.ocurrido_en DESC,a.id DESC`, id, accionPrecioActualizado)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	filas := []cambioPrecioArido{}
	for rows.Next() {
		var fila cambioPrecioArido
		var detalle []byte
		err = rows.Scan(&fila.ID, &detalle, &fila.RegistradoPor, &fila.RegistradoEn)
		if err == nil {
			err = json.Unmarshal(detalle, &fila.detallePrecioArido)
		}
		if err != nil {
			s.errorFlujo(w, err)
			return
		}
		filas = append(filas, fila)
	}
	if err := rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas})
}

func (s *Servidor) actualizarPrecioArido(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite("mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	if p.ID <= 0 {
		s.errorFlujo(w, conflicto("Ingresa con una cuenta individual del MOP o de Administración para cambiar el precio"))
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	var entrada struct {
		Precio         int64               `json:"precio"`
		PrecioAnterior opcionalNulo[int64] `json:"precioAnterior"`
		Motivo         string              `json:"motivo"`
	}
	if !leerJSON(w, r, &entrada) {
		return
	}
	entrada.Motivo = strings.TrimSpace(entrada.Motivo)
	if entrada.Precio <= 0 || entrada.Precio > precioMaximoCotizacion || validarLargo("Motivo", entrada.Motivo, 1, 255) != nil {
		s.errorFlujo(w, conflicto("Indica un precio positivo en pesos enteros y el motivo del cambio"))
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	var anterior *int64
	err = tx.QueryRowContext(ctx, `SELECT precio_unitario_actual_clp FROM materiales
		WHERE id=? AND activo=1 AND unidad_medida='m3' FOR UPDATE`, id).Scan(&anterior)
	if err == nil && entrada.PrecioAnterior.Presente && !enterosOpcionalesIguales(entrada.PrecioAnterior.Valor, anterior) {
		err = conflicto("El precio cambió desde que lo abriste. Actualiza y vuelve a revisar la tarifa.")
	}
	if err == nil && !enterosOpcionalesIguales(anterior, &entrada.Precio) {
		_, err = tx.ExecContext(ctx, `UPDATE materiales SET precio_unitario_actual_clp=? WHERE id=?`, entrada.Precio, id)
		if err == nil {
			err = registrarCambioPrecio(ctx, tx, p.ID, id, anterior, &entrada.Precio, entrada.Motivo)
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"resultado": map[string]any{"id": id, "precioActual": entrada.Precio}})
}

func registrarCambioPrecio(ctx context.Context, tx *sql.Tx, actor, id int64, anterior, nuevo *int64, motivo string) error {
	detalle, err := json.Marshal(detallePrecioArido{Anterior: anterior, Nuevo: nuevo, Motivo: motivo})
	if err != nil {
		return err
	}
	return auditarAccionFlujo(ctx, tx, actor, id, "material", accionPrecioActualizado, detalle)
}
