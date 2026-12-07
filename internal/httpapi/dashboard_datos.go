package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Datos que el dashboard no saca del trámite. Los cargan el MOP y Administración (decisión provisoria).

const montoMaximoDashboard = 1_000_000_000_000 // un billón de pesos: evita errores de tipeo con ceros de más

type costoOperacion struct {
	Periodo        string     `json:"periodo"`
	Combustible    int64      `json:"combustible"`
	Mantencion     int64      `json:"mantencion"`
	Remuneraciones int64      `json:"remuneraciones"`
	Repuestos      int64      `json:"repuestos"`
	Otros          int64      `json:"otros"`
	Observacion    string     `json:"observacion"`
	Total          int64      `json:"total"`
	Cargado        bool       `json:"cargado"`
	ProducidoM3    float64    `json:"producidoM3"`
	CostoM3        *float64   `json:"costoM3"`
	ActualizadoPor string     `json:"actualizadoPor,omitempty"`
	ActualizadoEn  *time.Time `json:"actualizadoEn,omitempty"`
}

type repuestoCritico struct {
	ID             int64      `json:"id"`
	Nombre         string     `json:"nombre"`
	Origen         string     `json:"origen"`
	Via            string     `json:"via"`
	Cantidad       float64    `json:"cantidad"`
	ConsumoMensual float64    `json:"consumoMensual"`
	DiasReposicion int        `json:"diasReposicion"`
	CostoUnitario  *int64     `json:"costoUnitario"`
	DiasQueAlcanza *float64   `json:"diasQueAlcanza"`
	EnRiesgo       bool       `json:"enRiesgo"`
	ActualizadoPor string     `json:"actualizadoPor,omitempty"`
	ActualizadoEn  *time.Time `json:"actualizadoEn,omitempty"`
}

type itemPresupuesto struct {
	ID             int64      `json:"id"`
	Anio           int        `json:"anio"`
	Item           string     `json:"item"`
	Asignado       int64      `json:"asignado"`
	Ejecutado      int64      `json:"ejecutado"`
	ActualizadoPor string     `json:"actualizadoPor,omitempty"`
	ActualizadoEn  *time.Time `json:"actualizadoEn,omitempty"`
}

func (s *Servidor) registrarRutasDatosDashboard(mux *http.ServeMux) {
	registrar := func(ruta string, handler func(http.ResponseWriter, *http.Request, perfil)) {
		mux.Handle(ruta, s.autenticar(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := perfilActual(r)
			if p.ID <= 0 || !p.permite("mop") {
				s.errorFlujo(w, errSinPermiso)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			handler(w, r, p)
		})))
	}
	registrar("GET /api/dashboard/costos", s.listarCostosDashboard)
	registrar("PUT /api/dashboard/costos/{periodo}", s.guardarCostoDashboard)
	registrar("DELETE /api/dashboard/costos/{periodo}", s.borrarCostoDashboard)
	registrar("GET /api/dashboard/repuestos", s.listarRepuestosDashboard)
	registrar("POST /api/dashboard/repuestos", s.guardarRepuestoDashboard)
	registrar("PUT /api/dashboard/repuestos/{id}", s.guardarRepuestoDashboard)
	registrar("DELETE /api/dashboard/repuestos/{id}", s.quitarRepuestoDashboard)
	registrar("GET /api/dashboard/presupuesto", s.listarPresupuestoDashboard)
	registrar("POST /api/dashboard/presupuesto", s.guardarPresupuestoDashboard)
	registrar("PUT /api/dashboard/presupuesto/{id}", s.guardarPresupuestoDashboard)
	registrar("DELETE /api/dashboard/presupuesto/{id}", s.borrarPresupuestoDashboard)
}

// errorDatosDashboard explica que falta la migración en vez de mostrar un error de base de datos.
func (s *Servidor) errorDatosDashboard(w http.ResponseWriter, err error) {
	if tablaMySQLNoExiste(err) {
		escribirError(w, http.StatusServiceUnavailable, "migracion_pendiente",
			"Falta aplicar documentacion/migracion_dashboard_aridos.sql en la base de datos", nil)
		return
	}
	s.errorFlujo(w, err)
}

func anioConsulta(r *http.Request) (int, error) {
	texto := r.URL.Query().Get("anio")
	if texto == "" {
		return time.Now().In(zonaRapaNui()).Year(), nil
	}
	anio, err := strconv.Atoi(texto)
	if err != nil || anio < 2000 || anio > 2100 {
		return 0, conflicto("Elige un año entre 2000 y 2100")
	}
	return anio, nil
}

func montoValido(v int64) bool { return v >= 0 && v <= montoMaximoDashboard }

func textoDashboardValido(s string, minimo, maximo int) bool {
	return validarLargo("Texto", s, minimo, maximo) == nil && !strings.ContainsFunc(s, unicode.IsControl)
}

func (s *Servidor) transaccionDashboard(w http.ResponseWriter, r *http.Request, fn func(context.Context, *sql.Tx) error) bool {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err == nil {
		defer tx.Rollback()
		if err = fn(ctx, tx); err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		s.errorDatosDashboard(w, err)
		return false
	}
	return true
}

func auditarDashboard(ctx context.Context, tx *sql.Tx, actor, id int64, entidad, accion string, detalle any) error {
	cuerpo, err := json.Marshal(detalle)
	if err != nil {
		return err
	}
	return auditarAccionFlujo(ctx, tx, actor, id, entidad, accion, string(cuerpo))
}

// --- Costos de operación ---

func (s *Servidor) listarCostosDashboard(w http.ResponseWriter, r *http.Request, _ perfil) {
	anio, err := anioConsulta(r)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	ctx := r.Context()
	filas := make([]costoOperacion, 12)
	for i := range filas {
		filas[i].Periodo = time.Date(anio, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DATE_FORMAT(c.periodo,'%Y-%m'),c.combustible_clp,c.mantencion_clp,c.remuneraciones_clp,c.repuestos_clp,c.otros_clp,
		COALESCE(c.observacion,''),COALESCE(u.nombre,''),c.actualizado_en
		FROM costos_operacion_aridos c LEFT JOIN usuarios u ON u.id=c.actualizado_por WHERE YEAR(c.periodo)=?`, anio)
	if err != nil {
		s.errorDatosDashboard(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var f costoOperacion
		var en time.Time
		if err = rows.Scan(&f.Periodo, &f.Combustible, &f.Mantencion, &f.Remuneraciones, &f.Repuestos, &f.Otros, &f.Observacion, &f.ActualizadoPor, &en); err != nil {
			s.errorFlujo(w, err)
			return
		}
		mes, _ := strconv.Atoi(f.Periodo[5:])
		f.Cargado, f.ActualizadoEn = true, &en
		f.Total = f.Combustible + f.Mantencion + f.Remuneraciones + f.Repuestos + f.Otros
		filas[mes-1] = f
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	produccion, err := s.db.QueryContext(ctx, `SELECT MONTH(fecha_operativa),SUM(cambio_fisico_m3) FROM movimientos_inventario_aridos
		WHERE tipo='produccion' AND YEAR(fecha_operativa)=? GROUP BY MONTH(fecha_operativa)`, anio)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer produccion.Close()
	for produccion.Next() {
		var mes int
		var m3 float64
		if err = produccion.Scan(&mes, &m3); err != nil {
			s.errorFlujo(w, err)
			return
		}
		filas[mes-1].ProducidoM3 = m3
		if filas[mes-1].Cargado && m3 > 0 {
			filas[mes-1].CostoM3 = numero(float64(int64(float64(filas[mes-1].Total)/m3 + 0.5)))
		}
	}
	if err = produccion.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"anio": anio, "filas": filas})
}

func periodoCosto(r *http.Request) (time.Time, error) {
	periodo, err := time.Parse("2006-01", r.PathValue("periodo"))
	ahora := time.Now().In(zonaRapaNui())
	if err != nil || periodo.Year() < 2000 || periodo.After(time.Date(ahora.Year(), ahora.Month(), 1, 0, 0, 0, 0, time.UTC)) {
		return time.Time{}, conflicto("Elige un mes válido; no se pueden cargar costos de meses que aún no empiezan")
	}
	return periodo, nil
}

func (s *Servidor) guardarCostoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	periodo, err := periodoCosto(r)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	var e costoOperacion
	if !leerJSON(w, r, &e) {
		return
	}
	e.Observacion = strings.Join(strings.Fields(e.Observacion), " ")
	for _, v := range []int64{e.Combustible, e.Mantencion, e.Remuneraciones, e.Repuestos, e.Otros} {
		if !montoValido(v) {
			s.errorFlujo(w, conflicto("Escribe cada costo en pesos enteros, sin negativos"))
			return
		}
	}
	if e.Combustible+e.Mantencion+e.Remuneraciones+e.Repuestos+e.Otros == 0 {
		s.errorFlujo(w, conflicto("Ingresa al menos un costo del mes. Para quitar el mes, usa Borrar."))
		return
	}
	if e.Observacion != "" && !textoDashboardValido(e.Observacion, 1, 255) {
		s.errorFlujo(w, conflicto("La observación admite hasta 255 caracteres"))
		return
	}
	ok := s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO costos_operacion_aridos(periodo,combustible_clp,mantencion_clp,remuneraciones_clp,repuestos_clp,otros_clp,observacion,actualizado_por)
			VALUES(?,?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE combustible_clp=VALUES(combustible_clp),mantencion_clp=VALUES(mantencion_clp),
			remuneraciones_clp=VALUES(remuneraciones_clp),repuestos_clp=VALUES(repuestos_clp),otros_clp=VALUES(otros_clp),
			observacion=VALUES(observacion),actualizado_por=VALUES(actualizado_por)`,
			periodo.Format(time.DateOnly), e.Combustible, e.Mantencion, e.Remuneraciones, e.Repuestos, e.Otros, textoOpcional(&e.Observacion, 255), p.ID)
		if err != nil {
			return err
		}
		e.Periodo = periodo.Format("2006-01")
		return auditarDashboard(ctx, tx, p.ID, int64(periodo.Year()*100+int(periodo.Month())), "costo_operacion", "guardar", e)
	})
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Servidor) borrarCostoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	periodo, err := time.Parse("2006-01", r.PathValue("periodo"))
	if err != nil {
		s.errorFlujo(w, conflicto("Elige un mes válido"))
		return
	}
	ok := s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM costos_operacion_aridos WHERE periodo=?`, periodo.Format(time.DateOnly)); err != nil {
			return err
		}
		return auditarDashboard(ctx, tx, p.ID, int64(periodo.Year()*100+int(periodo.Month())), "costo_operacion", "borrar", map[string]string{"periodo": periodo.Format("2006-01")})
	})
	if ok {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- Repuestos críticos ---

func (s *Servidor) listarRepuestosDashboard(w http.ResponseWriter, r *http.Request, _ perfil) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT x.id,x.nombre,x.origen,x.via,x.cantidad,x.consumo_mensual,x.dias_reposicion,x.costo_unitario_clp,
		COALESCE(u.nombre,''),x.actualizado_en
		FROM repuestos_criticos_aridos x LEFT JOIN usuarios u ON u.id=x.actualizado_por WHERE x.activo=1 ORDER BY x.nombre,x.id`)
	if err != nil {
		s.errorDatosDashboard(w, err)
		return
	}
	defer rows.Close()
	filas := []repuestoCritico{}
	for rows.Next() {
		var f repuestoCritico
		var en time.Time
		if err = rows.Scan(&f.ID, &f.Nombre, &f.Origen, &f.Via, &f.Cantidad, &f.ConsumoMensual, &f.DiasReposicion, &f.CostoUnitario, &f.ActualizadoPor, &en); err != nil {
			s.errorFlujo(w, err)
			return
		}
		calculo := repuestoDashboard{cantidad: f.Cantidad, consumo: f.ConsumoMensual, diasReposicion: f.DiasReposicion}
		f.DiasQueAlcanza, f.EnRiesgo, f.ActualizadoEn = calculo.diasQueAlcanza(), calculo.enRiesgo(), &en
		filas = append(filas, f)
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas})
}

func normalizarRepuesto(e *repuestoCritico) error {
	e.Nombre = strings.Join(strings.Fields(e.Nombre), " ")
	if !textoDashboardValido(e.Nombre, 2, 120) {
		return conflicto("Escribe el nombre del repuesto (2 a 120 caracteres)")
	}
	if e.Origen != "continente" && e.Origen != "isla" {
		return conflicto("Indica si el repuesto viene del continente o se consigue en la isla")
	}
	if e.Via != "barco" && e.Via != "avion" && e.Via != "local" {
		return conflicto("Indica si llega en barco, en avión o se compra en la isla")
	}
	if e.Cantidad < 0 || e.Cantidad > 99_999_999 || e.ConsumoMensual < 0 || e.ConsumoMensual > 99_999_999 {
		return conflicto("La cantidad y el consumo mensual no pueden ser negativos")
	}
	if e.DiasReposicion < 0 || e.DiasReposicion > 730 {
		return conflicto("Los días de reposición van de 0 a 730")
	}
	if e.CostoUnitario != nil && !montoValido(*e.CostoUnitario) {
		return conflicto("Escribe el costo unitario en pesos enteros, sin negativos")
	}
	e.Cantidad, e.ConsumoMensual = redondear(e.Cantidad, 2), redondear(e.ConsumoMensual, 2)
	return nil
}

func (s *Servidor) guardarRepuestoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = idRuta(w, r); !ok {
			return
		}
	}
	var e repuestoCritico
	if !leerJSON(w, r, &e) {
		return
	}
	if err := normalizarRepuesto(&e); err != nil {
		s.errorFlujo(w, err)
		return
	}
	ok := s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		if id == 0 {
			var err error
			id, err = insertarID(ctx, tx, `INSERT INTO repuestos_criticos_aridos(nombre,origen,via,cantidad,consumo_mensual,dias_reposicion,costo_unitario_clp,actualizado_por)
				VALUES(?,?,?,?,?,?,?,?)`, e.Nombre, e.Origen, e.Via, e.Cantidad, e.ConsumoMensual, e.DiasReposicion, e.CostoUnitario, p.ID)
			if err != nil {
				return err
			}
		} else if err := cambioRequerido(tx.ExecContext(ctx, `UPDATE repuestos_criticos_aridos SET nombre=?,origen=?,via=?,cantidad=?,consumo_mensual=?,
			dias_reposicion=?,costo_unitario_clp=?,actualizado_por=?,actualizado_en=CURRENT_TIMESTAMP(3) WHERE id=? AND activo=1`,
			e.Nombre, e.Origen, e.Via, e.Cantidad, e.ConsumoMensual, e.DiasReposicion, e.CostoUnitario, p.ID, id)); err != nil {
			return err
		}
		e.ID = id
		return auditarDashboard(ctx, tx, p.ID, id, "repuesto_critico", "guardar", e)
	})
	if ok {
		escribirJSON(w, http.StatusOK, map[string]int64{"id": id})
	}
}

func (s *Servidor) quitarRepuestoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	if s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		if err := cambioRequerido(tx.ExecContext(ctx, `UPDATE repuestos_criticos_aridos SET activo=0,actualizado_por=? WHERE id=? AND activo=1`, p.ID, id)); err != nil {
			return err
		}
		return auditarDashboard(ctx, tx, p.ID, id, "repuesto_critico", "quitar", nil)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// --- Presupuesto ---

func (s *Servidor) listarPresupuestoDashboard(w http.ResponseWriter, r *http.Request, _ perfil) {
	anio, err := anioConsulta(r)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT b.id,b.anio,b.item,b.asignado_clp,b.ejecutado_clp,COALESCE(u.nombre,''),b.actualizado_en
		FROM presupuesto_aridos b LEFT JOIN usuarios u ON u.id=b.actualizado_por WHERE b.anio=? ORDER BY b.item`, anio)
	if err != nil {
		s.errorDatosDashboard(w, err)
		return
	}
	defer rows.Close()
	filas := []itemPresupuesto{}
	for rows.Next() {
		var f itemPresupuesto
		var en time.Time
		if err = rows.Scan(&f.ID, &f.Anio, &f.Item, &f.Asignado, &f.Ejecutado, &f.ActualizadoPor, &en); err != nil {
			s.errorFlujo(w, err)
			return
		}
		f.ActualizadoEn = &en
		filas = append(filas, f)
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"anio": anio, "filas": filas})
}

func (s *Servidor) guardarPresupuestoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = idRuta(w, r); !ok {
			return
		}
	}
	var e itemPresupuesto
	if !leerJSON(w, r, &e) {
		return
	}
	e.Item = strings.Join(strings.Fields(e.Item), " ")
	switch {
	case e.Anio < 2000 || e.Anio > 2100:
		s.errorFlujo(w, conflicto("Elige un año entre 2000 y 2100"))
		return
	case !textoDashboardValido(e.Item, 2, 120):
		s.errorFlujo(w, conflicto("Escribe el nombre del ítem (2 a 120 caracteres)"))
		return
	case e.Asignado <= 0 || !montoValido(e.Asignado) || !montoValido(e.Ejecutado):
		s.errorFlujo(w, conflicto("Escribe el monto asignado (mayor que cero) y el gastado en pesos enteros"))
		return
	}
	ok := s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if id == 0 {
			id, err = insertarID(ctx, tx, `INSERT INTO presupuesto_aridos(anio,item,asignado_clp,ejecutado_clp,actualizado_por) VALUES(?,?,?,?,?)`,
				e.Anio, e.Item, e.Asignado, e.Ejecutado, p.ID)
		} else {
			err = cambioRequerido(tx.ExecContext(ctx, `UPDATE presupuesto_aridos SET anio=?,item=?,asignado_clp=?,ejecutado_clp=?,actualizado_por=?,
				actualizado_en=CURRENT_TIMESTAMP(3) WHERE id=?`, e.Anio, e.Item, e.Asignado, e.Ejecutado, p.ID, id))
		}
		if duplicadoRegistro(err) {
			return conflicto("Ese ítem ya existe en el presupuesto " + strconv.Itoa(e.Anio))
		}
		if err != nil {
			return err
		}
		e.ID = id
		return auditarDashboard(ctx, tx, p.ID, id, "presupuesto", "guardar", e)
	})
	if ok {
		escribirJSON(w, http.StatusOK, map[string]int64{"id": id})
	}
}

func (s *Servidor) borrarPresupuestoDashboard(w http.ResponseWriter, r *http.Request, p perfil) {
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	if s.transaccionDashboard(w, r, func(ctx context.Context, tx *sql.Tx) error {
		var e itemPresupuesto
		err := tx.QueryRowContext(ctx, `SELECT anio,item,asignado_clp,ejecutado_clp FROM presupuesto_aridos WHERE id=? FOR UPDATE`, id).
			Scan(&e.Anio, &e.Item, &e.Asignado, &e.Ejecutado)
		if errors.Is(err, sql.ErrNoRows) {
			return conflicto("Ese ítem ya no existe. Actualiza la lista.")
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM presupuesto_aridos WHERE id=?`, id); err != nil {
			return err
		}
		return auditarDashboard(ctx, tx, p.ID, id, "presupuesto", "borrar", e)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
