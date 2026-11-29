package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type solicitudListado struct {
	ID                     int64   `json:"id"`
	TipoReferencia         string  `json:"tipoReferencia"`
	CodigoReferencia       string  `json:"codigoReferencia"`
	NombreSolicitante      string  `json:"nombreSolicitante"`
	FechaCompra            string  `json:"fechaCompra"`
	CantidadTotalComprada  float64 `json:"cantidadTotalComprada"`
	CantidadTotalEntregada float64 `json:"cantidadTotalEntregada"`
	PorcentajeEntregado    float64 `json:"porcentajeEntregado"`
	EstadoCumplimiento     string  `json:"estadoCumplimiento"`
}

type paginaSolicitudes struct {
	Items     []solicitudListado `json:"items"`
	Total     int64              `json:"total"`
	Pagina    int64              `json:"pagina"`
	PorPagina int64              `json:"porPagina"`
}

const columnasListadoSolicitudes = `solicitud_id, tipo_referencia, codigo_referencia, nombre_solicitante,
	fecha_compra, cantidad_total_comprada, cantidad_total_entregada, porcentaje_entregado, estado_cumplimiento`

const fuenteSolicitudesBasicas = `(
	SELECT s.id AS solicitud_id, s.codigo_referencia, p.nombre AS nombre_solicitante,
		s.numero_memo, s.numero_cea, s.anio, s.solicitante_id, s.fecha_compra
	FROM solicitudes s JOIN solicitantes p ON p.id = s.solicitante_id
) AS solicitudes_basicas`

func (s *Servidor) listarSolicitudesPaginadas(w http.ResponseWriter, r *http.Request, filtros filtrosSolicitudes, parametros url.Values) {
	respuesta := paginaSolicitudes{Items: []solicitudListado{}, Pagina: 1, PorPagina: 25}
	for _, parametro := range []struct {
		nombre  string
		destino *int64
		maximo  int64
	}{
		{"pagina", &respuesta.Pagina, 1<<31 - 1},
		{"porPagina", &respuesta.PorPagina, 100},
	} {
		if !parametros.Has(parametro.nombre) {
			continue
		}
		valor, err := strconv.ParseInt(strings.TrimSpace(parametros.Get(parametro.nombre)), 10, 32)
		if err != nil || valor < 1 || valor > parametro.maximo {
			escribirError(w, http.StatusBadRequest, "filtro_invalido", "El filtro "+parametro.nombre+" no es valido", nil)
			return
		}
		*parametro.destino = valor
	}

	// El total, los identificadores y los saldos deben pertenecer a la misma lectura.
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	defer tx.Rollback()

	if filtros.estado == "" {
		err = respuesta.cargarDesdeSolicitudes(ctx, tx, filtros)
	} else {
		err = respuesta.cargarSegunEstado(ctx, tx, filtros)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, respuesta)
}

func (p *paginaSolicitudes) cargarDesdeSolicitudes(ctx context.Context, tx *sql.Tx, filtros filtrosSolicitudes) error {
	ids, total, err := idsPaginaSolicitudes(ctx, tx, filtros, p.PorPagina, (p.Pagina-1)*p.PorPagina)
	p.Total = total
	if err != nil || len(ids) == 0 {
		return err
	}

	// Los IDs explícitos permiten que MySQL aplique el filtro dentro de la vista agrupada.
	// Un IN con subconsulta puede materializar los saldos de todo el histórico.
	marcadores := strings.Repeat("?,", len(ids)-1) + "?"
	consulta := `SELECT ` + columnasListadoSolicitudes + ` FROM vista_resumen_solicitudes
		WHERE solicitud_id IN (` + marcadores + `)` + ordenSolicitudes
	rows, err := tx.QueryContext(ctx, consulta, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	return p.leerItems(rows, false)
}

func idsPaginaSolicitudes(ctx context.Context, tx *sql.Tx, filtros filtrosSolicitudes, limite, desplazamiento int64) ([]any, int64, error) {
	consulta := `WITH candidatas AS (
		SELECT solicitud_id, fecha_compra FROM ` + fuenteSolicitudesBasicas + filtros.condiciones + `
	)
	SELECT pagina.solicitud_id, cantidad.total
	FROM (SELECT COUNT(*) AS total FROM candidatas) AS cantidad
	LEFT JOIN (
		SELECT solicitud_id FROM candidatas` + ordenSolicitudes + ` LIMIT ? OFFSET ?
	) AS pagina ON TRUE`
	args := append(filtros.args, limite, desplazamiento)
	rows, err := tx.QueryContext(ctx, consulta, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	ids := make([]any, 0, limite)
	var total int64
	for rows.Next() {
		var id sql.NullInt64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, 0, err
		}
		if id.Valid {
			ids = append(ids, id.Int64)
		}
	}
	return ids, total, rows.Err()
}

func (p *paginaSolicitudes) cargarSegunEstado(ctx context.Context, tx *sql.Tx, filtros filtrosSolicitudes) error {
	const origen = ` FROM vista_resumen_solicitudes`
	consulta := `SELECT ` + columnasListadoSolicitudes + `, COUNT(*) OVER ()` +
		origen + filtros.condiciones + ordenSolicitudes + ` LIMIT ? OFFSET ?`
	args := append(filtros.args, p.PorPagina, (p.Pagina-1)*p.PorPagina)
	rows, err := tx.QueryContext(ctx, consulta, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if err := p.leerItems(rows, true); err != nil {
		return err
	}
	if len(p.Items) == 0 && p.Pagina > 1 {
		// Una página fuera de rango no devuelve filas que incluyan el total.
		return tx.QueryRowContext(ctx, `SELECT COUNT(*)`+origen+filtros.condiciones, filtros.args...).Scan(&p.Total)
	}
	return nil
}

func (p *paginaSolicitudes) leerItems(rows *sql.Rows, leerTotal bool) error {
	for rows.Next() {
		var item solicitudListado
		var fecha time.Time
		campos := []any{&item.ID, &item.TipoReferencia, &item.CodigoReferencia, &item.NombreSolicitante,
			&fecha, &item.CantidadTotalComprada, &item.CantidadTotalEntregada, &item.PorcentajeEntregado, &item.EstadoCumplimiento}
		if leerTotal {
			campos = append(campos, &p.Total)
		}
		if err := rows.Scan(campos...); err != nil {
			return err
		}
		item.FechaCompra = fecha.Format("2006-01-02")
		p.Items = append(p.Items, item)
	}
	return rows.Err()
}

func (s *Servidor) listarSolicitantesConSolicitudes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT p.id, p.nombre FROM solicitantes p
		WHERE p.activo = 1 AND EXISTS (SELECT 1 FROM solicitudes s WHERE s.solicitante_id = p.id)
		ORDER BY p.nombre, p.id`)
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	defer rows.Close()
	type opcionSolicitante struct {
		ID     int64  `json:"id"`
		Nombre string `json:"nombre"`
	}
	items := make([]opcionSolicitante, 0)
	for rows.Next() {
		var item opcionSolicitante
		if err := rows.Scan(&item.ID, &item.Nombre); err != nil {
			errorBaseDatos(w, s.logger, err)
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, items)
}
