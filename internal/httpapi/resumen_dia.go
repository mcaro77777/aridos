package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

// Resúmenes del día y de tiempos: ayudan a cuadrar la caja, planificar la planta y ver
// dónde se detienen los trámites, sin sumar a mano.

type filaResumenDia struct {
	Folio         string    `json:"folio"`
	Cliente       string    `json:"cliente"`
	Giro          string    `json:"giro"`
	Comprobante   string    `json:"comprobante,omitempty"`
	FechaPago     string    `json:"fechaPago,omitempty"`
	Monto         int64     `json:"monto"`
	RegistradoEn  time.Time `json:"registradoEn"`
	RegistradoPor string    `json:"registradoPor"`
	Anulado       bool      `json:"anulado"`
}

type resumenDia struct {
	Fecha    string           `json:"fecha"`
	Tipo     string           `json:"tipo"`
	Cantidad int              `json:"cantidad"`
	Total    int64            `json:"total"`
	Filas    []filaResumenDia `json:"filas"`
}

// limitesDiaRapaNui convierte un día AAAA-MM-DD de Rapa Nui al rango UTC que guarda la base.
func limitesDiaRapaNui(fecha string) (time.Time, time.Time, error) {
	zona, err := time.LoadLocation("Pacific/Easter")
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	dia, err := time.ParseInLocation(time.DateOnly, fecha, zona)
	if err != nil {
		return time.Time{}, time.Time{}, conflicto("Elige una fecha válida")
	}
	return dia.UTC(), dia.AddDate(0, 0, 1).UTC(), nil
}

func (s *Servidor) fechaConsulta(r *http.Request) (string, error) {
	fecha := r.URL.Query().Get("fecha")
	if fecha == "" {
		return fechaMinimaRetiroQR(time.Now())
	}
	if !fechaValida(fecha) {
		return "", conflicto("Elige una fecha válida")
	}
	return fecha, nil
}

// resumenDiaMunicipal lista los giros (Atención) o los pagos (Tesorería) registrados en un día.
func (s *Servidor) resumenDiaMunicipal(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	tipo := r.URL.Query().Get("tipo")
	if tipo != "giros" && tipo != "pagos" {
		s.errorFlujo(w, conflicto("Elige giros o pagos"))
		return
	}
	if tipo == "giros" && !p.permite("atencion_municipal", "mop") || tipo == "pagos" && !p.permite("tesoreria", "mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	fecha, err := s.fechaConsulta(r)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	desde, hasta, err := limitesDiaRapaNui(fecha)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	consulta := `SELECT o.folio,CONCAT(t.nombre,' ',t.apellido),t.giro,'','',o.monto_clp,t.girado_en,u.nombre,t.anulado_en IS NOT NULL
		FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id JOIN usuarios u ON u.id=t.girado_por
		WHERE t.girado_en>=? AND t.girado_en<? ORDER BY t.girado_en,o.id`
	if tipo == "pagos" {
		consulta = `SELECT o.folio,CONCAT(t.nombre,' ',t.apellido),COALESCE(t.giro,''),pg.referencia_caja,DATE_FORMAT(pg.pagado_en,'%Y-%m-%d'),pg.monto_clp,pg.confirmado_en,u.nombre,FALSE
			FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id JOIN pagos_aridos pg ON pg.id=t.pago_id
			JOIN usuarios u ON u.id=pg.confirmado_por
			WHERE pg.confirmado_en>=? AND pg.confirmado_en<? ORDER BY pg.confirmado_en,o.id`
	}
	rows, err := s.db.QueryContext(r.Context(), consulta, desde, hasta)
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	defer rows.Close()
	datos := resumenDia{Fecha: fecha, Tipo: tipo, Filas: []filaResumenDia{}}
	for rows.Next() {
		var f filaResumenDia
		if err = rows.Scan(&f.Folio, &f.Cliente, &f.Giro, &f.Comprobante, &f.FechaPago, &f.Monto, &f.RegistradoEn, &f.RegistradoPor, &f.Anulado); err != nil {
			s.errorFlujo(w, err)
			return
		}
		datos.Filas = append(datos.Filas, f)
		// Un giro anulado no se cobra: no suma al total que se cuadra con el sistema municipal.
		if !f.Anulado {
			datos.Cantidad++
			datos.Total += f.Monto
		}
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	escribirJSON(w, http.StatusOK, datos)
}

type resumenHoyPlanta struct {
	Fecha          string  `json:"fecha"`
	RetirosHoy     int     `json:"retirosHoy"`
	PendienteHoyM3 float64 `json:"pendienteHoyM3"`
	Atrasados      int     `json:"atrasados"`
	Cargas         int     `json:"cargas"`
	CargadoM3      float64 `json:"cargadoM3"`
	RetirosManana  int     `json:"retirosManana"`
}

// resumenHoyChancadora dice cuántos camiones vienen hoy, cuántos quedaron atrasados y cuánto se cargó.
func (s *Servidor) resumenHoyChancadora(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	alcance, args, err := s.alcanceRetiroQR(p, true)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	hoy, err := fechaMinimaRetiroQR(time.Now())
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	diaHoy, _ := time.Parse(time.DateOnly, hoy)
	manana := diaHoy.AddDate(0, 0, 1).Format(time.DateOnly)
	ctx := r.Context()
	datos := resumenHoyPlanta{Fecha: hoy}
	if !s.compraDirecta {
		alcance += " AND " + retiroMemoCIMSQL
	}
	err = s.db.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(q.fecha_retiro=?),0),COALESCE(SUM(IF(q.fecha_retiro=?,reserva.pendiente,0)),0),
		COALESCE(SUM(q.fecha_retiro<?),0),COALESCE(SUM(q.fecha_retiro=?),0)`+desdeRetiroQR+`
		JOIN LATERAL (SELECT SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3) AS pendiente
			FROM reservas_aridos a WHERE a.retiro_id=q.retiro_id AND a.planta_id=q.planta_id) reserva ON TRUE
		WHERE `+alcance+` AND p.activa=1 AND (`+estadoRetiroQR+`)='autorizado' AND reserva.pendiente>0`,
		append([]any{hoy, hoy, hoy, manana}, args...)...).Scan(&datos.RetirosHoy, &datos.PendienteHoyM3, &datos.Atrasados, &datos.RetirosManana)
	if columnaFechaRetiroFalta(err) {
		err = nil
	}
	if err != nil && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	plantas, argsPlantas := "1=1", []any{hoy}
	if !p.permite() {
		plantas = "EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.usuario_id=? AND up.planta_id=v.planta_id)"
		argsPlantas = append(argsPlantas, p.ID)
	}
	if err = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT v.id),COALESCE(SUM(em.cantidad_entregada),0)
		FROM viajes_aridos v JOIN entregas e ON e.id=v.entrega_id LEFT JOIN entregas_materiales em ON em.entrega_id=e.id
		WHERE v.estado='despachado' AND e.fecha_entrega=? AND `+plantas, argsPlantas...).Scan(&datos.Cargas, &datos.CargadoM3); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, datos)
}

type etapaTiempo struct {
	Clave        string   `json:"clave"`
	Paso         string   `json:"paso"`
	Casos        int      `json:"casos"`
	PromedioDias *float64 `json:"promedioDias"`
	Detenidos    int      `json:"detenidos"`
}

type tiemposTramite struct {
	Desde       string         `json:"desde"`
	Etapas      []etapaTiempo  `json:"etapas"`
	Encuestas   map[string]int `json:"encuestas"`
	ConEncuesta bool           `json:"conEncuesta"`
}

// tiemposTramites calcula cuántos días toma cada paso en promedio y cuántos trámites esperan en cada uno.
func (s *Servidor) tiemposTramites(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	datos, err := calcularTiemposTramite(ctx, tx, time.Now())
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	escribirJSON(w, http.StatusOK, datos)
}

// calcularTiemposTramite mide los últimos 90 días; también lo usa el dashboard del MOP.
func calcularTiemposTramite(ctx context.Context, tx *sql.Tx, ahora time.Time) (tiemposTramite, error) {
	dias := 90
	desde := ahora.UTC().AddDate(0, 0, -dias)
	var err error
	const primeraCarga = `(SELECT MIN(mi.registrado_en) FROM movimientos_inventario_aridos mi WHERE mi.retiro_id=re.id AND mi.tipo='despacho')`
	// El primer paso cubre el banco y la Municipalidad (memo → CIM registrado). En los trámites
	// anteriores con giro y Caja equivale a ir del MOP al comprobante de retiro.
	pasos := []struct{ clave, paso, inicio, fin, espera string }{
		{"memo_emitido", "Del memo al CIM registrado en el MOP (banco y Municipalidad)", "t.creado_en", "q.emitido_en",
			"('memo_emitido','pendiente_giro','pendiente_pago','pendiente_visacion')"},
		{"autorizado", "Del CIM a la primera carga en planta", "q.emitido_en", primeraCarga, "('autorizado','retiro_vencido')"},
	}
	datos := tiemposTramite{Desde: desde.Format(time.DateOnly), Etapas: []etapaTiempo{}, Encuestas: map[string]int{"1": 0, "2": 0, "3": 0}}
	for _, paso := range pasos {
		e := etapaTiempo{Clave: paso.clave, Paso: paso.paso}
		var promedio sql.NullFloat64
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*),AVG(TIMESTAMPDIFF(MINUTE,`+paso.inicio+`,`+paso.fin+`))/1440`+desdeTramiteMunicipalSQL+`
			WHERE t.creado_en>=? AND `+paso.inicio+` IS NOT NULL AND `+paso.fin+` IS NOT NULL`, desde).Scan(&e.Casos, &promedio); err != nil {
			return datos, err
		}
		if promedio.Valid {
			valor := float64(int(promedio.Float64*10+0.5)) / 10
			e.PromedioDias = &valor
		}
		if err = tx.QueryRowContext(ctx, `SELECT COUNT(*)`+desdeTramiteMunicipalSQL+` WHERE (`+estadoTramiteMunicipalSQL+`) IN `+paso.espera).Scan(&e.Detenidos); err != nil {
			return datos, err
		}
		datos.Etapas = append(datos.Etapas, e)
	}
	rows, err := tx.QueryContext(ctx, `SELECT nota,COUNT(*) FROM encuestas_tramite_aridos WHERE respondido_en>=? GROUP BY nota`, desde)
	if err == nil {
		datos.ConEncuesta = true
		for rows.Next() {
			var nota, n int
			if err = rows.Scan(&nota, &n); err != nil {
				rows.Close()
				return datos, err
			}
			datos.Encuestas[map[int]string{1: "1", 2: "2", 3: "3"}[nota]] = n
		}
		err = rows.Err()
		rows.Close()
	}
	if err != nil && !tablaMySQLNoExiste(err) {
		return datos, err
	}
	return datos, nil
}
