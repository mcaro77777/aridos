package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Dashboard del MOP: once indicadores para la pantalla de la oficina, escritos para que los entienda cualquier vecino.
// Solo entrega totales, sin nombres, RUT, correos ni folios, porque la pantalla está a la vista de todos.

// perfilEstadisticas solo puede leer el dashboard: no ve trámites ni carga datos.
const perfilEstadisticas = "estadisticas"

const (
	unidadPorcentaje = "porcentaje"
	unidadDias       = "dias"
	unidadM3         = "m3"
	unidadPesos      = "clp"
	unidadCantidad   = "cantidad"

	tonoBien     = "bien"
	tonoAlerta   = "alerta"
	tonoProblema = "problema"
)

var mesesDashboard = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto",
	"septiembre", "octubre", "noviembre", "diciembre"}

type detalleDashboard struct {
	Etiqueta string   `json:"etiqueta"`
	Valor    *float64 `json:"valor"`
	Unidad   string   `json:"unidad"`
	Tono     string   `json:"tono,omitempty"`
	Nota     string   `json:"nota,omitempty"`
}

type indicadorDashboard struct {
	Clave    string   `json:"clave"`
	Titulo   string   `json:"titulo"`
	Listo    bool     `json:"listo"`
	Valor    *float64 `json:"valor"`
	Unidad   string   `json:"unidad"`
	Anterior *float64 `json:"anterior"`
	// PeriodoAnterior nombra el mes con que se compara la cifra, por ejemplo «noviembre».
	PeriodoAnterior string             `json:"periodoAnterior,omitempty"`
	Periodo         string             `json:"periodo"`
	Texto           string             `json:"texto"`
	Tono            string             `json:"tono,omitempty"`
	Calculo         string             `json:"calculo"`
	Falta           string             `json:"falta,omitempty"`
	Detalle         []detalleDashboard `json:"detalle"`
	Grafico         *graficoDashboard  `json:"grafico,omitempty"`
}

// graficoDashboard dice cómo dibujar el cuadro. Tipos: anillo (la cifra es un porcentaje), pasos (tramos de un recorrido
// entre Hitos), barras (una barra por parte, contra Maximo si viene), columnas (una por mes) y apilada (partes de un total).
type graficoDashboard struct {
	Tipo   string             `json:"tipo"`
	Hitos  []string           `json:"hitos,omitempty"`
	Maximo *float64           `json:"maximo,omitempty"`
	Partes []detalleDashboard `json:"partes"`
}

type dashboardMOP struct {
	GeneradoEn       time.Time            `json:"generadoEn"`
	Mes              string               `json:"mes"`
	MesAnterior      string               `json:"mesAnterior"`
	Anio             string               `json:"anio"`
	SegundosRotacion int                  `json:"segundosRotacion"`
	Indicadores      []indicadorDashboard `json:"indicadores"`
}

type configuracionDashboard struct {
	// RUTOrganizacionDesde ya no separa a las personas atendidas; se conserva para no romper la configuración guardada.
	RUTOrganizacionDesde int64      `json:"rutOrganizacionDesde"`
	MesInicio            int        `json:"mesInicio"`
	SegundosRotacion     int        `json:"segundosRotacion"`
	EnlaceActivo         bool       `json:"enlaceActivo"`
	EnlaceCreadoEn       *time.Time `json:"enlaceCreadoEn"`
}

// rangoDashboard es un período en hora de Rapa Nui, con sus límites para columnas DATETIME (UTC) y DATE.
type rangoDashboard struct {
	inicio, fin time.Time // hora local; fin excluido
}

func (r rangoDashboard) desde() time.Time   { return r.inicio.UTC() }
func (r rangoDashboard) hasta() time.Time   { return r.fin.UTC() }
func (r rangoDashboard) fechaDesde() string { return r.inicio.Format(time.DateOnly) }
func (r rangoDashboard) fechaHasta() string { return r.fin.Format(time.DateOnly) }
func (r rangoDashboard) dias() float64      { return r.fin.Sub(r.inicio).Hours() / 24 }

// nombreCorto es el mes sin el año, salvo que sea de otro año que ref.
func (r rangoDashboard) nombreCorto(ref time.Time) string {
	if r.inicio.Year() != ref.Year() {
		return r.nombreMes()
	}
	return mesesDashboard[r.inicio.Month()-1]
}

func (r rangoDashboard) nombreMes() string {
	return mesesDashboard[r.inicio.Month()-1] + " de " + strconv.Itoa(r.inicio.Year())
}

type contextoDashboard struct {
	ahora       time.Time
	mes         rangoDashboard
	mesAnterior rangoDashboard
	anio        rangoDashboard
	config      configuracionDashboard
}

func zonaRapaNui() *time.Location {
	if zona, err := time.LoadLocation("Pacific/Easter"); err == nil {
		return zona
	}
	return time.FixedZone("Rapa Nui", -5*3600)
}

func nuevoContextoDashboard(ahora time.Time, config configuracionDashboard) contextoDashboard {
	local := ahora.In(zonaRapaNui())
	inicioMes := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, local.Location())
	mesInicio := time.Month(min(max(config.MesInicio, 1), 12))
	inicioAnio := time.Date(local.Year(), mesInicio, 1, 0, 0, 0, 0, local.Location())
	if inicioAnio.After(local) {
		inicioAnio = inicioAnio.AddDate(-1, 0, 0)
	}
	return contextoDashboard{
		ahora:       ahora,
		mes:         rangoDashboard{inicioMes, inicioMes.AddDate(0, 1, 0)},
		mesAnterior: rangoDashboard{inicioMes.AddDate(0, -1, 0), inicioMes},
		anio:        rangoDashboard{inicioAnio, inicioAnio.AddDate(1, 0, 0)},
		config:      config,
	}
}

func (c contextoDashboard) nombreAnio() string {
	if c.anio.inicio.Month() == time.January {
		return strconv.Itoa(c.anio.inicio.Year())
	}
	return strconv.Itoa(c.anio.inicio.Year()) + "-" + strconv.Itoa(c.anio.fin.Year())
}

func numero(v float64) *float64 { return &v }

func redondear(v float64, decimales int) float64 {
	p := math.Pow(10, float64(decimales))
	return math.Round(v*p) / p
}

func porcentaje(parte, total float64) *float64 {
	if total <= 0 {
		return nil
	}
	return numero(redondear(100*parte/total, 1))
}

func linea(etiqueta string, valor float64, unidad string) detalleDashboard {
	return detalleDashboard{Etiqueta: etiqueta, Valor: numero(valor), Unidad: unidad}
}

func m3Texto(v float64) string { return cantidadCompra(redondear(v, 1)) + " m³" }

func diasTexto(v float64) string {
	if v < 1 {
		return "menos de 1 día"
	}
	if redondear(v, 1) == 1 {
		return "1 día"
	}
	return cantidadCompra(redondear(v, 1)) + " días"
}

// Una orden con pago simulado es un ensayo y no cuenta en los indicadores.
const ordenRealDashboardSQL = `NOT EXISTS(SELECT 1 FROM pagos_aridos px WHERE px.orden_id=o.id AND px.canal='simulado')`

func (s *Servidor) registrarRutasDashboard(mux *http.ServeMux) {
	mux.Handle("GET /api/dashboard", s.autenticar(http.HandlerFunc(s.dashboardSesion)))
	mux.HandleFunc("GET /api/pantalla/dashboard", s.dashboardPantalla)
	mux.Handle("GET /api/dashboard/configuracion", s.autenticar(http.HandlerFunc(s.leerConfiguracionDashboard)))
	mux.Handle("PUT /api/dashboard/configuracion", s.autenticar(http.HandlerFunc(s.guardarConfiguracionDashboard)))
	mux.Handle("POST /api/dashboard/enlace", s.autenticar(http.HandlerFunc(s.crearEnlaceDashboard)))
	mux.Handle("DELETE /api/dashboard/enlace", s.autenticar(http.HandlerFunc(s.anularEnlaceDashboard)))
	s.registrarRutasDatosDashboard(mux)
}

// dashboardSesion atiende a Ventas (MOP), a Administración y al perfil Estadísticas, que solo mira el dashboard.
func (s *Servidor) dashboardSesion(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite("mop", perfilEstadisticas) {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	s.responderDashboard(w, r)
}

// dashboardPantalla atiende al televisor, que se identifica con el enlace propio de pantalla.
func (s *Servidor) dashboardPantalla(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Pantalla"))
	if len(token) < 32 || len(token) > 64 {
		escribirError(w, http.StatusUnauthorized, "pantalla_invalida", "El enlace de pantalla no es válido o fue anulado", nil)
		return
	}
	huella := sha256.Sum256([]byte(token))
	var n int
	err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM configuracion_dashboard_aridos WHERE id=1 AND token_pantalla=?`, huella[:]).Scan(&n)
	if err != nil && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	if n != 1 {
		escribirError(w, http.StatusUnauthorized, "pantalla_invalida", "El enlace de pantalla no es válido o fue anulado", nil)
		return
	}
	s.responderDashboard(w, r)
}

func (s *Servidor) responderDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	datos, err := calcularDashboard(ctx, tx, time.Now())
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	escribirJSON(w, http.StatusOK, datos)
}

func leerConfiguracionDashboard(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (configuracionDashboard, error) {
	c := configuracionDashboard{RUTOrganizacionDesde: 50_000_000, MesInicio: 1, SegundosRotacion: 20}
	var token []byte
	err := q.QueryRowContext(ctx, `SELECT rut_organizacion_desde,mes_inicio,segundos_rotacion,token_pantalla,token_creado_en
		FROM configuracion_dashboard_aridos WHERE id=1`).Scan(&c.RUTOrganizacionDesde, &c.MesInicio, &c.SegundosRotacion, &token, &c.EnlaceCreadoEn)
	if errors.Is(err, sql.ErrNoRows) || tablaMySQLNoExiste(err) {
		return c, nil
	}
	c.EnlaceActivo = len(token) > 0
	if !c.EnlaceActivo {
		c.EnlaceCreadoEn = nil
	}
	return c, err
}

// calcularDashboard reúne los once indicadores en una sola lectura consistente.
func calcularDashboard(ctx context.Context, tx *sql.Tx, ahora time.Time) (dashboardMOP, error) {
	config, err := leerConfiguracionDashboard(ctx, tx)
	if err != nil {
		return dashboardMOP{}, err
	}
	c := nuevoContextoDashboard(ahora, config)
	datos := dashboardMOP{
		GeneradoEn: ahora.UTC(), Mes: c.mes.nombreMes(), MesAnterior: c.mesAnterior.nombreMes(),
		Anio: c.nombreAnio(), SegundosRotacion: config.SegundosRotacion,
	}
	calculos := []func(context.Context, *sql.Tx, contextoDashboard) (indicadorDashboard, error){
		indicadorDemanda, indicadorTramite, indicadorPersonas, indicadorMemos, indicadorPagadoSinRetirar, indicadorPlata,
		indicadorContinuidad, indicadorCostoTarifa, indicadorRepuestos, indicadorPresupuesto, indicadorRecursos,
	}
	for _, calcular := range calculos {
		ind, err := calcular(ctx, tx, c)
		if err != nil {
			return datos, err
		}
		if ind.Detalle == nil {
			ind.Detalle = []detalleDashboard{}
		}
		if ind.Grafico != nil && ind.Grafico.Partes == nil {
			ind.Grafico.Partes = []detalleDashboard{}
		}
		if ind.Anterior != nil && ind.PeriodoAnterior == "" {
			ind.PeriodoAnterior = c.mesAnterior.nombreCorto(c.mes.inicio)
		}
		datos.Indicadores = append(datos.Indicadores, ind)
	}
	return datos, nil
}

// 1. Demanda satisfecha: de lo pedido y ya decidido en el mes, cuánto se autorizó.
type demandaDashboard struct{ solicitado, enRevision, autorizado, entregado float64 }

func leerDemanda(ctx context.Context, tx *sql.Tx, r rangoDashboard) (demandaDashboard, error) {
	var d demandaDashboard
	err := tx.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(pm.cantidad_m3),0),
		COALESCE(SUM(CASE WHEN pe.estado IN ('recibido','en_revision') THEN pm.cantidad_m3 END),0)
		FROM pedidos_aridos pe JOIN pedidos_aridos_materiales pm ON pm.pedido_id=pe.id
		WHERE pe.creado_en>=? AND pe.creado_en<? AND pe.estado<>'cancelado'
		AND NOT EXISTS(SELECT 1 FROM cotizaciones_aridos c JOIN ordenes_pago_aridos o ON o.cotizacion_id=c.id
			WHERE c.pedido_id=pe.id AND NOT `+ordenRealDashboardSQL+`)
		AND NOT EXISTS(SELECT 1 FROM cotizaciones_aridos c JOIN ordenes_pago_aridos o ON o.cotizacion_id=c.id
			JOIN tramites_municipales_aridos t ON t.orden_id=o.id WHERE c.pedido_id=pe.id AND t.anulado_en IS NOT NULL)`,
		r.desde(), r.hasta()).Scan(&d.solicitado, &d.enRevision)
	if err != nil {
		return d, err
	}
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(cm.cantidad_m3),0),
		COALESCE(SUM((SELECT COALESCE(SUM(a.entregado_m3),0) FROM retiros_aridos re JOIN reservas_aridos a ON a.retiro_id=re.id
			WHERE re.orden_id=o.id AND a.material_id=cm.material_id)),0)
		FROM pedidos_aridos pe JOIN cotizaciones_aridos c ON c.pedido_id=pe.id
		JOIN ordenes_pago_aridos o ON o.cotizacion_id=c.id AND o.estado<>'anulada'
		JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=c.id
		WHERE pe.creado_en>=? AND pe.creado_en<? AND pe.estado<>'cancelado' AND `+ordenRealDashboardSQL,
		r.desde(), r.hasta()).Scan(&d.autorizado, &d.entregado)
	return d, err
}

func (d demandaDashboard) porcentaje() *float64 {
	return porcentaje(min(d.autorizado, d.solicitado-d.enRevision), d.solicitado-d.enRevision)
}

func indicadorDemanda(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "demanda", Titulo: "¿Recibieron lo que pidieron?", Listo: true, Unidad: unidadPorcentaje, Periodo: c.mes.nombreMes(),
		Calculo: "De los m³ que la gente pidió este mes, qué parte autorizó el MOP. Solo cuentan las solicitudes que ya tienen respuesta; las que siguen en revisión entran cuando se respondan.",
		Grafico: &graficoDashboard{Tipo: "anillo"}}
	actual, err := leerDemanda(ctx, tx, c.mes)
	if err != nil {
		return ind, err
	}
	previo, err := leerDemanda(ctx, tx, c.mesAnterior)
	if err != nil {
		return ind, err
	}
	ind.Valor, ind.Anterior = actual.porcentaje(), previo.porcentaje()
	if ind.Valor == nil {
		ind.Texto = "Todavía no hay solicitudes respondidas este mes"
	} else {
		ind.Texto = "Se autorizaron " + m3Texto(min(actual.autorizado, actual.solicitado-actual.enRevision)) + " de " + m3Texto(actual.solicitado-actual.enRevision) + " pedidos"
	}
	ind.Detalle = []detalleDashboard{
		linea("m³ solicitados", actual.solicitado, unidadM3),
		linea("m³ aún en revisión", actual.enRevision, unidadM3),
		linea("m³ autorizados", actual.autorizado, unidadM3),
		linea("m³ ya entregados", actual.entregado, unidadM3),
	}
	if p := porcentaje(actual.entregado, actual.autorizado); p != nil {
		ind.Detalle = append(ind.Detalle, detalleDashboard{Etiqueta: "Entregado de lo autorizado", Valor: p, Unidad: unidadPorcentaje})
	}
	return ind, nil
}

// 2. Cuánto demora el trámite: los dos tramos del recorrido, con el mismo cálculo de ¿Cómo va? (últimos 90 días).
// El vecino recibe el memo en el MOP, paga en el banco, pasa a la municipalidad y vuelve al MOP con el CIM,
// que el MOP timbra. Con el CIM timbrado retira en la chancadora.
var tramosDashboard = map[string]string{"memo_emitido": "Banco y municipalidad", "autorizado": "Retiro en la chancadora"}

func indicadorTramite(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "tramite", Titulo: "¿Cuánto demora el trámite?", Listo: true, Unidad: unidadDias, Periodo: "últimos 90 días",
		Calculo: "Días promedio de cada tramo en los trámites de los últimos 90 días. Primer tramo: desde que el MOP entrega el memo hasta que el vecino vuelve con el CIM (en medio paga en el banco y pasa a la municipalidad). " +
			"Segundo tramo: desde que el MOP timbra el CIM hasta la primera carga en la chancadora. La cifra grande es la suma de los dos tramos.",
		Grafico: &graficoDashboard{Tipo: "pasos", Hitos: []string{"Memo", "CIM timbrado", "Carga"}}}
	tiempos, err := calcularTiemposTramite(ctx, tx, c.ahora)
	if tablaMySQLNoExiste(err) {
		ind.Texto = "Todavía no hay trámites"
		return ind, nil
	}
	if err != nil {
		return ind, err
	}
	var total float64
	var lento *detalleDashboard
	medidos, esperando := 0, 0
	for _, e := range tiempos.Etapas {
		nombre := tramosDashboard[e.Clave]
		if nombre == "" {
			nombre = e.Paso
		}
		d := detalleDashboard{Etiqueta: nombre, Valor: e.PromedioDias, Unidad: unidadDias, Nota: plural(e.Detenidos, "esperando hoy", "esperando hoy")}
		if e.PromedioDias != nil && e.Casos > 0 {
			total += *e.PromedioDias
			medidos++
		} else {
			d.Valor = nil
		}
		esperando += e.Detenidos
		ind.Grafico.Partes = append(ind.Grafico.Partes, d)
	}
	for i := range ind.Grafico.Partes {
		p := &ind.Grafico.Partes[i]
		if p.Valor != nil && (lento == nil || *p.Valor > *lento.Valor) {
			lento = p
		}
	}
	espera := plural(esperando, "trámite esperando hoy", "trámites esperando hoy")
	switch {
	case medidos == 0:
		ind.Texto = "Aún no hay trámites terminados para medir · " + espera
	case *lento.Valor < 1:
		ind.Valor = numero(redondear(total, 1))
		ind.Texto = "Cada tramo toma menos de 1 día"
	default:
		lento.Tono = tonoAlerta
		ind.Valor = numero(redondear(total, 1))
		ind.Texto = "Lo que más demora: " + strings.ToLower(lento.Etiqueta[:1]) + lento.Etiqueta[1:]
	}
	ind.Detalle = append(append([]detalleDashboard{}, ind.Grafico.Partes...), linea("Trámites esperando hoy", float64(esperando), unidadCantidad))
	return ind, nil
}

// 3. Personas atendidas: RUT distintos que retiraron material en el año, y cuántos en cada mes.
func leerAtendidos(ctx context.Context, tx *sql.Tx, r rangoDashboard) (int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT COALESCE(t.rut,q.rut,cp.rut,''),pe.solicitante_id
		FROM movimientos_inventario_aridos mi
		JOIN retiros_aridos re ON re.id=mi.retiro_id
		JOIN ordenes_pago_aridos o ON o.id=re.orden_id
		JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
		JOIN pedidos_aridos pe ON pe.id=c.pedido_id
		LEFT JOIN tramites_municipales_aridos t ON t.orden_id=o.id
		LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id
		LEFT JOIN clientes_presenciales_aridos cp ON cp.solicitante_id=pe.solicitante_id
		WHERE mi.tipo='despacho' AND mi.registrado_en>=? AND mi.registrado_en<? AND `+ordenRealDashboardSQL+`
		AND NOT EXISTS(SELECT 1 FROM movimientos_inventario_aridos rv WHERE rv.viaje_id=mi.viaje_id AND rv.material_id=mi.material_id AND rv.tipo='reversa')`,
		r.desde(), r.hasta())
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	vistos := map[string]bool{}
	for rows.Next() {
		var rut string
		var id int64
		if err = rows.Scan(&rut, &id); err != nil {
			return 0, err
		}
		clave := "s" + strconv.FormatInt(id, 10)
		if rut != "" {
			clave = "r" + strings.ToUpper(strings.ReplaceAll(rut, ".", ""))
		}
		vistos[clave] = true
	}
	return len(vistos), rows.Err()
}

func plural(n int, uno, varios string) string {
	if n == 1 {
		return "1 " + uno
	}
	return strings.TrimPrefix(pesosCompra(int64(n)), "$") + " " + varios
}

var mesesCortos = [...]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

func indicadorPersonas(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "personas", Titulo: "¿A cuántas personas atendimos?", Listo: true, Unidad: unidadCantidad, Periodo: "año " + c.nombreAnio(),
		Calculo: "Personas u organizaciones distintas (por RUT) que retiraron material en la chancadora durante el año. Las barras muestran cuántas retiraron cada mes: " +
			"quien retira en varios meses aparece en cada uno, pero en el total del año cuenta una sola vez.",
		Grafico: &graficoDashboard{Tipo: "columnas"}}
	anio, err := leerAtendidos(ctx, tx, c.anio)
	if err != nil {
		return ind, err
	}
	var esteMes int
	for inicio := c.anio.inicio; !inicio.After(c.mes.inicio); inicio = inicio.AddDate(0, 1, 0) {
		n, err := leerAtendidos(ctx, tx, rangoDashboard{inicio, inicio.AddDate(0, 1, 0)})
		if err != nil {
			return ind, err
		}
		ind.Grafico.Partes = append(ind.Grafico.Partes, linea(mesesCortos[inicio.Month()-1], float64(n), unidadCantidad))
		esteMes = n
	}
	ind.Valor = numero(float64(anio))
	ind.Texto = plural(esteMes, "persona atendida", "personas atendidas") + " en " + c.mes.nombreCorto(c.mes.inicio)
	ind.Detalle = []detalleDashboard{
		linea("Atendidas en el año", float64(anio), unidadCantidad),
		linea("Atendidas este mes", float64(esteMes), unidadCantidad),
	}
	return ind, nil
}

// 4. Memos del mes: cuántos ya volvieron con el CIM timbrado, cuántos siguen esperando y cuántos vencieron sin pagar.
type memosDashboard struct{ emitidos, pagados, vencidos int }

func leerMemos(ctx context.Context, tx *sql.Tx, r rangoDashboard) (memosDashboard, error) {
	var m memosDashboard
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(t.pago_id),COUNT(CASE WHEN t.pago_id IS NULL AND o.estado='vencida' THEN 1 END)
		FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id
		WHERE t.modalidad='memo_cim' AND t.anulado_en IS NULL AND o.estado<>'anulada' AND o.emitida_en>=? AND o.emitida_en<? AND `+ordenRealDashboardSQL,
		r.desde(), r.hasta()).Scan(&m.emitidos, &m.pagados, &m.vencidos)
	if tablaMySQLNoExiste(err) || columnaMySQLNoExiste(err) {
		return m, nil
	}
	return m, err
}

func indicadorMemos(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "memos", Titulo: "¿Cuántos memos se pagaron?", Listo: true, Unidad: unidadCantidad, Periodo: c.mes.nombreMes(),
		Calculo: "Memos que el MOP entregó este mes y en qué van. Pagados: el vecino pagó en el banco, pasó a la municipalidad y volvió con el CIM, que el MOP timbró. " +
			"Esperando pago: todavía están dentro del plazo. Vencidos: pasó el plazo sin pagar y su material quedó libre para otros.",
		Grafico: &graficoDashboard{Tipo: "apilada"}}
	actual, err := leerMemos(ctx, tx, c.mes)
	if err != nil {
		return ind, err
	}
	previo, err := leerMemos(ctx, tx, c.mesAnterior)
	if err != nil {
		return ind, err
	}
	esperando := actual.emitidos - actual.pagados - actual.vencidos
	partes := []detalleDashboard{
		{Etiqueta: "Pagados", Valor: numero(float64(actual.pagados)), Unidad: unidadCantidad, Tono: tonoBien},
		{Etiqueta: "Esperando pago", Valor: numero(float64(esperando)), Unidad: unidadCantidad},
		{Etiqueta: "Vencidos sin pagar", Valor: numero(float64(actual.vencidos)), Unidad: unidadCantidad, Tono: tonoProblema},
	}
	ind.Detalle = append(append([]detalleDashboard{}, partes...), linea("Memos entregados en el mes", float64(actual.emitidos), unidadCantidad))
	if actual.emitidos == 0 {
		ind.Texto = "Todavía no se entregan memos este mes"
		return ind, nil
	}
	ind.Grafico.Partes = partes
	ind.Valor = numero(float64(actual.pagados))
	if previo.emitidos > 0 {
		ind.Anterior = numero(float64(previo.pagados))
	}
	ind.Texto = "de " + plural(actual.emitidos, "memo entregado", "memos entregados") + " este mes"
	if actual.vencidos > 0 {
		ind.Tono = tonoAlerta
	}
	return ind, nil
}

// 4. Material pagado que todavía está en planta.
func indicadorPagadoSinRetirar(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "pagado-sin-retirar", Titulo: "Pagado y aún sin retirar", Listo: true, Unidad: unidadM3, Periodo: "hoy",
		Calculo: "m³ que la gente ya pagó (el MOP timbró su CIM) y que todavía no retira en la chancadora, con lo que se pagó por ellos. Se marca en ámbar lo que pasó el plazo para retirar: " +
			strconv.Itoa(diasPlazoRetiro) + " días desde que se timbró el CIM.",
		Grafico: &graficoDashboard{Tipo: "barras"}}
	rows, err := tx.QueryContext(ctx, `SELECT m.nombre,
		SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3),
		SUM((a.cantidad_m3-a.entregado_m3-a.liberado_m3)*cm.precio_unitario_clp),
		SUM(CASE WHEN p.pagado<=? THEN a.cantidad_m3-a.entregado_m3-a.liberado_m3 ELSE 0 END),
		COUNT(DISTINCT re.id),COUNT(DISTINCT CASE WHEN p.pagado<=? THEN re.id END)
		FROM reservas_aridos a
		JOIN retiros_aridos re ON re.id=a.retiro_id AND re.estado NOT IN ('cerrado','revocado')
		JOIN ordenes_pago_aridos o ON o.id=re.orden_id AND o.estado<>'anulada'
		JOIN (SELECT orden_id,MIN(confirmado_en) pagado FROM pagos_aridos WHERE estado='confirmado' AND canal<>'simulado' GROUP BY orden_id) p ON p.orden_id=o.id
		JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=o.cotizacion_id AND cm.material_id=a.material_id
		JOIN materiales m ON m.id=a.material_id
		WHERE a.cantidad_m3>a.entregado_m3+a.liberado_m3 AND `+ordenRealDashboardSQL+`
		GROUP BY m.id,m.nombre ORDER BY m.nombre`, c.ahora.UTC().AddDate(0, 0, -diasPlazoRetiro), c.ahora.UTC().AddDate(0, 0, -diasPlazoRetiro))
	if err != nil {
		return ind, err
	}
	defer rows.Close()
	var total, monto, antiguo float64
	var tramites, antiguos int
	for rows.Next() {
		var nombre string
		var m3, pesos, viejo float64
		var n, nViejos int
		if err = rows.Scan(&nombre, &m3, &pesos, &viejo, &n, &nViejos); err != nil {
			return ind, err
		}
		d := linea(nombre, redondear(m3, 3), unidadM3)
		d.Nota = pesosCompra(int64(math.Round(pesos)))
		ind.Detalle = append(ind.Detalle, d)
		ind.Grafico.Partes = append(ind.Grafico.Partes, linea(nombre, redondear(m3, 1), unidadM3))
		total, monto, antiguo = total+m3, monto+pesos, antiguo+viejo
		tramites, antiguos = tramites+n, antiguos+nViejos
	}
	if err = rows.Err(); err != nil {
		return ind, err
	}
	ind.Valor = numero(redondear(total, 1))
	ind.Texto = pesosCompra(int64(math.Round(monto))) + " pagados · " + plural(tramites, "trámite", "trámites")
	extra := linea("Fuera del plazo de "+strconv.Itoa(diasPlazoRetiro)+" días", redondear(antiguo, 1), unidadM3)
	extra.Nota = plural(antiguos, "trámite", "trámites")
	if antiguos > 0 {
		ind.Tono, extra.Tono = tonoAlerta, tonoAlerta
		verbo := " llevan "
		if antiguos == 1 {
			verbo = " lleva "
		}
		ind.Texto += " · " + strconv.Itoa(antiguos) + verbo + "más de " + strconv.Itoa(diasPlazoRetiro) + " días"
	}
	ind.Detalle = append(ind.Detalle, linea("Valor de lo pendiente", math.Round(monto), unidadPesos), extra)
	return ind, nil
}

// 5. Días de continuidad: cuánto dura el stock disponible al ritmo de salida de los últimos 30 días.
type continuidadMaterial struct {
	nombre       string
	disponible   float64
	salidaDiaria float64
}

func (m continuidadMaterial) dias() *float64 {
	if m.salidaDiaria <= 0 {
		return nil
	}
	return numero(math.Floor(max(m.disponible, 0)/m.salidaDiaria + 1e-9))
}

// diasEscalaContinuidad es el largo de la barra llena: dos meses o más se ven completos.
const diasEscalaContinuidad = 60

func tonoContinuidad(dias *float64) string {
	switch {
	case dias == nil:
		return ""
	case *dias <= 7:
		return tonoProblema
	case *dias <= 21:
		return tonoAlerta
	default:
		return tonoBien
	}
}

func indicadorContinuidad(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "continuidad", Titulo: "¿Para cuántos días alcanza?", Listo: true, Unidad: unidadDias, Periodo: "hoy",
		Calculo: "Para cada material: lo que hay en la chancadora sin reservar ÷ lo que sale en un día normal (promedio de los últimos 30 días). La cifra grande es el material que se acaba primero. " +
			"Verde: más de 3 semanas. Ámbar: entre 1 y 3 semanas. Rojo: 1 semana o menos.",
		Grafico: &graficoDashboard{Tipo: "barras", Maximo: numero(diasEscalaContinuidad)}}
	desde := c.ahora.In(zonaRapaNui()).AddDate(0, 0, -30).Format(time.DateOnly)
	rows, err := tx.QueryContext(ctx, `SELECT m.nombre,
		COALESCE((SELECT SUM(i.fisico_m3-i.reservado_m3) FROM inventario_aridos i JOIN plantas p ON p.id=i.planta_id AND p.activa=1 WHERE i.material_id=m.id),0),
		COALESCE((SELECT -SUM(x.cambio_fisico_m3) FROM movimientos_inventario_aridos x JOIN plantas p ON p.id=x.planta_id AND p.activa=1
			WHERE x.material_id=m.id AND x.tipo IN ('despacho','reversa') AND x.fecha_operativa>=?),0)
		FROM materiales m WHERE m.activo=1 AND m.unidad_medida='m3'
		AND EXISTS(SELECT 1 FROM inventario_aridos i WHERE i.material_id=m.id)
		ORDER BY m.nombre`, desde)
	if err != nil {
		return ind, err
	}
	defer rows.Close()
	var critico *continuidadMaterial
	for rows.Next() {
		var m continuidadMaterial
		if err = rows.Scan(&m.nombre, &m.disponible, &m.salidaDiaria); err != nil {
			return ind, err
		}
		m.salidaDiaria /= 30
		d := detalleDashboard{Etiqueta: m.nombre, Valor: m.dias(), Unidad: unidadDias,
			Nota: m3Texto(m.disponible) + " disponibles · salen " + cantidadCompra(redondear(m.salidaDiaria, 2)) + " m³ al día"}
		if d.Valor == nil {
			d.Nota = m3Texto(m.disponible) + " disponibles · sin salidas en 30 días"
		}
		d.Tono = tonoContinuidad(d.Valor)
		ind.Detalle = append(ind.Detalle, d)
		ind.Grafico.Partes = append(ind.Grafico.Partes, d)
		if dias := m.dias(); dias != nil && (critico == nil || *dias < *critico.dias()) {
			copia := m
			critico = &copia
		}
	}
	if err = rows.Err(); err != nil {
		return ind, err
	}
	if critico == nil {
		ind.Texto = "Sin salidas de material en los últimos 30 días"
		return ind, nil
	}
	ind.Valor = critico.dias()
	ind.Tono = tonoContinuidad(ind.Valor)
	ind.Texto = "El material que se acaba primero: " + critico.nombre
	return ind, nil
}

// 7. Plata del mes: lo que se pagó con CIM timbrado frente a lo que suman los memos entregados.
type plataDashboard struct{ emitido, pagado float64 }

func leerPlata(ctx context.Context, tx *sql.Tx, r rangoDashboard) (plataDashboard, error) {
	var p plataDashboard
	err := tx.QueryRowContext(ctx, `SELECT
		(SELECT COALESCE(SUM(o.monto_clp),0) FROM ordenes_pago_aridos o WHERE o.emitida_en>=? AND o.emitida_en<? AND o.estado<>'anulada' AND `+ordenRealDashboardSQL+`),
		(SELECT COALESCE(SUM(p.monto_clp),0) FROM pagos_aridos p WHERE p.estado='confirmado' AND p.canal<>'simulado' AND p.pagado_en>=? AND p.pagado_en<?)`,
		r.desde(), r.hasta(), r.desde(), r.hasta()).Scan(&p.emitido, &p.pagado)
	return p, err
}

func indicadorPlata(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "plata", Titulo: "¿Cuánta plata entró?", Listo: true, Unidad: unidadPesos, Periodo: c.mes.nombreMes(),
		Calculo: "Pagado: suma de los CIM que el MOP timbró este mes, es decir, lo que la gente pagó en el banco. En memos entregados: suma de los memos que el MOP entregó este mes. " +
			"Un memo de fin de mes puede pagarse el mes siguiente, por eso las dos cifras no tienen que ser iguales.",
		Grafico: &graficoDashboard{Tipo: "barras"}}
	actual, err := leerPlata(ctx, tx, c.mes)
	if err != nil {
		return ind, err
	}
	previo, err := leerPlata(ctx, tx, c.mesAnterior)
	if err != nil {
		return ind, err
	}
	ind.Valor, ind.Anterior = numero(actual.pagado), numero(previo.pagado)
	ind.Texto = "pagado este mes con CIM timbrado"
	ind.Grafico.Partes = []detalleDashboard{
		{Etiqueta: "Pagado", Valor: numero(actual.pagado), Unidad: unidadPesos, Tono: tonoBien},
		{Etiqueta: "En memos entregados", Valor: numero(actual.emitido), Unidad: unidadPesos},
	}
	ind.Detalle = []detalleDashboard{
		{Etiqueta: "Pagado (CIM timbrados)", Valor: numero(actual.pagado), Unidad: unidadPesos},
		{Etiqueta: "En memos entregados", Valor: numero(actual.emitido), Unidad: unidadPesos},
		{Etiqueta: "Pagado el mes anterior", Valor: numero(previo.pagado), Unidad: unidadPesos, Nota: c.mesAnterior.nombreMes()},
	}
	return ind, nil
}

// costoMensual es el costo de un mes cargado por Administración y la producción de ese mes.
type costoMensual struct {
	periodo    time.Time
	total      float64
	producido  float64
	vendidoM3  float64
	vendidoClp float64
	entregado  float64
}

func (c costoMensual) costoM3() *float64 {
	if c.producido <= 0 {
		return nil
	}
	return numero(math.Round(c.total / c.producido))
}

func (c costoMensual) tarifa() *float64 {
	if c.vendidoM3 <= 0 {
		return nil
	}
	return numero(math.Round(c.vendidoClp / c.vendidoM3))
}

func leerCostosMensuales(ctx context.Context, tx *sql.Tx, hasta time.Time, meses int) ([]costoMensual, error) {
	zona := zonaRapaNui()
	rows, err := tx.QueryContext(ctx, `SELECT periodo,combustible_clp+mantencion_clp+remuneraciones_clp+repuestos_clp+otros_clp
		FROM costos_operacion_aridos WHERE periodo<? AND periodo>=? ORDER BY periodo DESC`,
		hasta.Format(time.DateOnly), hasta.AddDate(0, -meses, 0).Format(time.DateOnly))
	if tablaMySQLNoExiste(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var costos []costoMensual
	for rows.Next() {
		var c costoMensual
		if err = rows.Scan(&c.periodo, &c.total); err != nil {
			rows.Close()
			return nil, err
		}
		c.periodo = time.Date(c.periodo.Year(), c.periodo.Month(), 1, 0, 0, 0, 0, zona)
		costos = append(costos, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i := range costos {
		r := rangoDashboard{costos[i].periodo, costos[i].periodo.AddDate(0, 1, 0)}
		if err = tx.QueryRowContext(ctx, `SELECT
			(SELECT COALESCE(SUM(x.cambio_fisico_m3),0) FROM movimientos_inventario_aridos x WHERE x.tipo='produccion' AND x.fecha_operativa>=? AND x.fecha_operativa<?),
			(SELECT COALESCE(SUM(-x.cambio_fisico_m3),0) FROM movimientos_inventario_aridos x WHERE x.tipo IN ('despacho','reversa') AND x.fecha_operativa>=? AND x.fecha_operativa<?),
			(SELECT COALESCE(SUM(cm.cantidad_m3),0) FROM ordenes_pago_aridos o JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=o.cotizacion_id
				WHERE o.emitida_en>=? AND o.emitida_en<? AND o.estado<>'anulada' AND `+ordenRealDashboardSQL+`),
			(SELECT COALESCE(SUM(cm.cantidad_m3*cm.precio_unitario_clp),0) FROM ordenes_pago_aridos o JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=o.cotizacion_id
				WHERE o.emitida_en>=? AND o.emitida_en<? AND o.estado<>'anulada' AND `+ordenRealDashboardSQL+`)`,
			r.fechaDesde(), r.fechaHasta(), r.fechaDesde(), r.fechaHasta(), r.desde(), r.hasta(), r.desde(), r.hasta()).
			Scan(&costos[i].producido, &costos[i].entregado, &costos[i].vendidoM3, &costos[i].vendidoClp); err != nil {
			return nil, err
		}
	}
	return costos, nil
}

func tarifaVigente(ctx context.Context, tx *sql.Tx) (*float64, error) {
	var promedio sql.NullFloat64
	err := tx.QueryRowContext(ctx, `SELECT AVG(precio_unitario_actual_clp) FROM materiales
		WHERE activo=1 AND unidad_medida='m3' AND precio_unitario_actual_clp>0`).Scan(&promedio)
	if err != nil || !promedio.Valid {
		return nil, err
	}
	return numero(math.Round(promedio.Float64)), nil
}

// 9. Costo real por m³ frente a la tarifa, con el subsidio que resulta.
func indicadorCostoTarifa(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "costo-tarifa", Titulo: "¿Cuánto cuesta producir 1 m³?", Unidad: unidadPesos,
		Calculo: "Costo por m³: costo de operación del último mes cargado ÷ m³ producidos ese mes. Tarifa: precio promedio cobrado por m³ en las órdenes de ese mes (o el precio vigente si no hubo ventas). Subsidio por m³: lo que el costo supera a la tarifa; si la tarifa cubre el costo, es cero.",
		Falta:   "Carga el costo de operación de cada mes en Dashboard → Cargar datos → Costos."}
	costos, err := leerCostosMensuales(ctx, tx, c.mes.fin, 13)
	if err != nil {
		return ind, err
	}
	var ultimo, previo *costoMensual
	for i := range costos {
		if costos[i].costoM3() == nil {
			continue
		}
		if ultimo == nil {
			ultimo = &costos[i]
		} else if previo == nil {
			previo = &costos[i]
		}
	}
	if len(costos) > 0 && ultimo == nil {
		ind.Falta = "Hay costos cargados, pero no hay producción registrada en esos meses para dividir el costo."
	}
	if ultimo == nil {
		return ind, nil
	}
	ind.Listo, ind.Falta = true, ""
	r := rangoDashboard{ultimo.periodo, ultimo.periodo.AddDate(0, 1, 0)}
	ind.Periodo = r.nombreMes()
	ind.Valor = ultimo.costoM3()
	if previo != nil {
		ind.Anterior = previo.costoM3()
		ind.PeriodoAnterior = rangoDashboard{previo.periodo, previo.periodo.AddDate(0, 1, 0)}.nombreCorto(ultimo.periodo)
	}
	tarifa := ultimo.tarifa()
	notaTarifa := "promedio cobrado en " + r.nombreMes()
	if tarifa == nil {
		if tarifa, err = tarifaVigente(ctx, tx); err != nil {
			return ind, err
		}
		notaTarifa = "precio vigente promedio"
	}
	ind.Detalle = []detalleDashboard{
		linea("Costo de operación del mes", ultimo.total, unidadPesos),
		linea("m³ producidos", ultimo.producido, unidadM3),
		{Etiqueta: "Costo por m³", Valor: ind.Valor, Unidad: unidadPesos},
		{Etiqueta: "Tarifa por m³", Valor: tarifa, Unidad: unidadPesos, Nota: notaTarifa},
	}
	if tarifa == nil {
		ind.Texto = "Sin tarifa vigente para comparar"
		return ind, nil
	}
	ind.Grafico = &graficoDashboard{Tipo: "barras", Partes: []detalleDashboard{
		{Etiqueta: "Cuesta producirlo", Valor: ind.Valor, Unidad: unidadPesos},
		{Etiqueta: "Se cobra", Valor: tarifa, Unidad: unidadPesos},
	}}
	subsidio := max(0, *ind.Valor-*tarifa)
	total := subsidio * ultimo.entregado
	ind.Texto = "Tarifa " + pesosCompra(int64(*tarifa)) + " · subsidio " + pesosCompra(int64(subsidio)) + " por m³"
	if subsidio > 0 {
		ind.Tono = tonoAlerta
	} else {
		ind.Tono = tonoBien
	}
	ind.Detalle = append(ind.Detalle,
		detalleDashboard{Etiqueta: "Subsidio por m³", Valor: numero(subsidio), Unidad: unidadPesos, Tono: ind.Tono},
		detalleDashboard{Etiqueta: "Subsidio del mes", Valor: numero(total), Unidad: unidadPesos, Nota: "por " + m3Texto(ultimo.entregado) + " entregados"},
	)
	return ind, nil
}

// 10. Repuestos críticos que vienen del continente.
type repuestoDashboard struct {
	nombre, origen, via string
	cantidad, consumo   float64
	diasReposicion      int
	costo               sql.NullInt64
}

func (r repuestoDashboard) diasQueAlcanza() *float64 {
	if r.consumo <= 0 {
		return nil
	}
	return numero(math.Floor(r.cantidad/(r.consumo/30) + 1e-9))
}

func (r repuestoDashboard) enRiesgo() bool {
	d := r.diasQueAlcanza()
	return d != nil && *d < float64(r.diasReposicion)
}

func leerRepuestos(ctx context.Context, tx *sql.Tx) ([]repuestoDashboard, error) {
	rows, err := tx.QueryContext(ctx, `SELECT nombre,origen,via,cantidad,consumo_mensual,dias_reposicion,costo_unitario_clp
		FROM repuestos_criticos_aridos WHERE activo=1 ORDER BY nombre,id`)
	if tablaMySQLNoExiste(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lista []repuestoDashboard
	for rows.Next() {
		var r repuestoDashboard
		if err = rows.Scan(&r.nombre, &r.origen, &r.via, &r.cantidad, &r.consumo, &r.diasReposicion, &r.costo); err != nil {
			return nil, err
		}
		lista = append(lista, r)
	}
	return lista, rows.Err()
}

var viasRepuesto = map[string]string{"barco": "en barco", "avion": "en avión", "local": "en la isla"}

func indicadorRepuestos(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	ind := indicadorDashboard{Clave: "repuestos", Titulo: "¿Hay repuestos en riesgo?", Unidad: unidadCantidad, Periodo: "hoy",
		Calculo: "Para cada repuesto crítico: días que alcanza = cantidad en bodega ÷ consumo diario. Queda en riesgo cuando alcanza para menos días de los que demora reponerlo. La cifra grande es cuántos están en riesgo.",
		Falta:   "Registra los repuestos críticos en Dashboard → Cargar datos → Repuestos."}
	lista, err := leerRepuestos(ctx, tx)
	if err != nil || len(lista) == 0 {
		return ind, err
	}
	ind.Listo, ind.Falta = true, ""
	continentales, riesgo := 0, 0
	sort.SliceStable(lista, func(i, j int) bool { return lista[i].enRiesgo() && !lista[j].enRiesgo() })
	for _, r := range lista {
		if r.origen == "continente" {
			continentales++
		}
		d := detalleDashboard{Etiqueta: r.nombre, Valor: r.diasQueAlcanza(), Unidad: unidadDias,
			Nota: "reponer toma " + plural(r.diasReposicion, "día", "días") + " " + viasRepuesto[r.via]}
		if r.enRiesgo() {
			riesgo++
			d.Tono = tonoProblema
		}
		ind.Detalle = append(ind.Detalle, d)
	}
	ind.Valor = numero(float64(riesgo))
	ind.Texto = "en riesgo · " + strconv.Itoa(continentales) + " de " + strconv.Itoa(len(lista)) + " vienen del continente"
	if riesgo > 0 {
		ind.Tono = tonoProblema
	} else {
		ind.Tono = tonoBien
	}
	return ind, nil
}

// 11. Ejecución presupuestaria del año.
type presupuestoItem struct {
	item                string
	asignado, ejecutado float64
}

func leerPresupuesto(ctx context.Context, tx *sql.Tx, anio int) ([]presupuestoItem, error) {
	rows, err := tx.QueryContext(ctx, `SELECT item,asignado_clp,ejecutado_clp FROM presupuesto_aridos WHERE anio=? ORDER BY item`, anio)
	if tablaMySQLNoExiste(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []presupuestoItem
	for rows.Next() {
		var p presupuestoItem
		if err = rows.Scan(&p.item, &p.asignado, &p.ejecutado); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func indicadorPresupuesto(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	anio := c.anio.inicio.Year()
	ind := indicadorDashboard{Clave: "presupuesto", Titulo: "¿Cuánto presupuesto se usó?", Unidad: unidadPorcentaje, Periodo: "año " + c.nombreAnio(),
		Calculo: "Gasto acumulado ÷ presupuesto asignado del año, junto a la parte del año que ya pasó para comparar el ritmo.",
		Falta:   "Carga el presupuesto " + strconv.Itoa(anio) + " por ítem en Dashboard → Cargar datos → Presupuesto."}
	items, err := leerPresupuesto(ctx, tx, anio)
	if err != nil || len(items) == 0 {
		return ind, err
	}
	ind.Listo, ind.Falta = true, ""
	var asignado, ejecutado float64
	for _, p := range items {
		asignado += p.asignado
		ejecutado += p.ejecutado
		d := detalleDashboard{Etiqueta: p.item, Valor: porcentaje(p.ejecutado, p.asignado), Unidad: unidadPorcentaje,
			Nota: pesosCompra(int64(p.ejecutado)) + " de " + pesosCompra(int64(p.asignado))}
		if p.ejecutado > p.asignado {
			d.Tono = tonoProblema
		}
		ind.Detalle = append(ind.Detalle, d)
	}
	transcurrido := redondear(100*c.ahora.Sub(c.anio.desde()).Hours()/24/c.anio.dias(), 0)
	ind.Valor = porcentaje(ejecutado, asignado)
	ind.Grafico = &graficoDashboard{Tipo: "anillo"}
	ind.Texto = "Pasó el " + strconv.Itoa(int(transcurrido)) + "% del año · " + pesosCompra(int64(ejecutado)) + " de " + pesosCompra(int64(asignado))
	if ejecutado > asignado {
		ind.Tono = tonoProblema
	}
	ind.Detalle = append([]detalleDashboard{
		linea("Presupuesto asignado", asignado, unidadPesos),
		linea("Gastado a la fecha", ejecutado, unidadPesos),
		linea("Saldo por gastar", asignado-ejecutado, unidadPesos),
		linea("Parte del año transcurrida", transcurrido, unidadPorcentaje),
	}, ind.Detalle...)
	return ind, nil
}

// 12. Recursos necesarios para el próximo año.
func indicadorRecursos(ctx context.Context, tx *sql.Tx, c contextoDashboard) (indicadorDashboard, error) {
	proximo := c.anio.inicio.Year() + 1
	ind := indicadorDashboard{Clave: "recursos", Titulo: "¿Cuánto se necesita el próximo año?", Unidad: unidadPesos, Periodo: "año " + strconv.Itoa(proximo),
		Calculo: "m³ autorizados en los últimos 12 meses (la demanda que se espera repetir) × costo promedio por m³ de los meses con costo cargado. Es una estimación para planificar, no un presupuesto oficial.",
		Falta:   "Necesita el costo de operación de al menos un mes con producción registrada (Dashboard → Cargar datos → Costos)."}
	costos, err := leerCostosMensuales(ctx, tx, c.mes.fin, 12)
	if err != nil {
		return ind, err
	}
	var total, producido float64
	meses := 0
	for _, m := range costos {
		if m.producido > 0 {
			total += m.total
			producido += m.producido
			meses++
		}
	}
	if producido <= 0 {
		return ind, nil
	}
	ind.Listo, ind.Falta = true, ""
	hace12 := rangoDashboard{c.mes.fin.AddDate(-1, 0, 0), c.mes.fin}
	var demanda float64
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(cm.cantidad_m3),0) FROM ordenes_pago_aridos o
		JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=o.cotizacion_id
		WHERE o.emitida_en>=? AND o.emitida_en<? AND o.estado<>'anulada' AND `+ordenRealDashboardSQL, hace12.desde(), hace12.hasta()).Scan(&demanda); err != nil {
		return ind, err
	}
	costoM3 := math.Round(total / producido)
	ind.Valor = numero(math.Round(demanda * costoM3))
	ind.Texto = m3Texto(demanda) + " × " + pesosCompra(int64(costoM3)) + " por m³"
	ind.Detalle = []detalleDashboard{
		{Etiqueta: "Demanda esperada", Valor: numero(demanda), Unidad: unidadM3, Nota: "autorizado en los últimos 12 meses"},
		{Etiqueta: "Costo promedio por m³", Valor: numero(costoM3), Unidad: unidadPesos, Nota: "con " + plural(meses, "mes", "meses") + " de costo cargado"},
	}
	if meses < 12 {
		ind.Detalle[1].Tono = tonoAlerta
		ind.Detalle[1].Nota += "; la estimación mejora con 12 meses"
	}
	repuestos, err := leerRepuestos(ctx, tx)
	if err != nil {
		return ind, err
	}
	var anual float64
	conCosto := 0
	for _, r := range repuestos {
		if r.costo.Valid {
			anual += r.consumo * 12 * float64(r.costo.Int64)
			conCosto++
		}
	}
	if conCosto > 0 {
		ind.Detalle = append(ind.Detalle, detalleDashboard{Etiqueta: "Repuestos críticos para un año", Valor: numero(math.Round(anual)), Unidad: unidadPesos,
			Nota: "ya incluido en el costo por m³; sirve para planificar las compras al continente"})
	}
	if items, err := leerPresupuesto(ctx, tx, proximo); err != nil {
		return ind, err
	} else if len(items) > 0 {
		var asignado float64
		for _, p := range items {
			asignado += p.asignado
		}
		d := linea("Presupuesto ya asignado para "+strconv.Itoa(proximo), asignado, unidadPesos)
		if asignado < *ind.Valor {
			d.Tono, d.Nota = tonoAlerta, "faltan "+pesosCompra(int64(*ind.Valor-asignado))
		}
		ind.Detalle = append(ind.Detalle, d)
	}
	return ind, nil
}

// --- Configuración y enlace de pantalla (solo Administración) ---

func (s *Servidor) leerConfiguracionDashboard(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite() {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	c, err := leerConfiguracionDashboard(r.Context(), s.db)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	escribirJSON(w, http.StatusOK, c)
}

func (s *Servidor) guardarConfiguracionDashboard(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() || p.ID <= 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	var e struct {
		RUTOrganizacionDesde int64 `json:"rutOrganizacionDesde"`
		MesInicio            int   `json:"mesInicio"`
		SegundosRotacion     int   `json:"segundosRotacion"`
	}
	if !leerJSON(w, r, &e) {
		return
	}
	if e.RUTOrganizacionDesde < 1_000_000 || e.RUTOrganizacionDesde > 99_999_999 || e.MesInicio < 1 || e.MesInicio > 12 ||
		e.SegundosRotacion < 10 || e.SegundosRotacion > 300 {
		s.errorFlujo(w, conflicto("Revisa los valores: el RUT va entre 1.000.000 y 99.999.999, el mes entre 1 y 12 y la rotación entre 10 y 300 segundos"))
		return
	}
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO configuracion_dashboard_aridos(id,rut_organizacion_desde,mes_inicio,segundos_rotacion,actualizado_por)
		VALUES(1,?,?,?,?) ON DUPLICATE KEY UPDATE rut_organizacion_desde=VALUES(rut_organizacion_desde),mes_inicio=VALUES(mes_inicio),
		segundos_rotacion=VALUES(segundos_rotacion),actualizado_por=VALUES(actualizado_por)`,
		e.RUTOrganizacionDesde, e.MesInicio, e.SegundosRotacion, p.ID)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	s.leerConfiguracionDashboard(w, r)
}

// crearEnlaceDashboard reemplaza el enlace anterior: el televisor viejo deja de ver datos de inmediato.
func (s *Servidor) crearEnlaceDashboard(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() || p.ID <= 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	bruto := make([]byte, 32)
	if _, err := rand.Read(bruto); err != nil {
		s.errorFlujo(w, err)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(bruto)
	huella := sha256.Sum256([]byte(token))
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO configuracion_dashboard_aridos(id,token_pantalla,token_creado_en,actualizado_por)
		VALUES(1,?,UTC_TIMESTAMP(3),?) ON DUPLICATE KEY UPDATE token_pantalla=VALUES(token_pantalla),
		token_creado_en=VALUES(token_creado_en),actualizado_por=VALUES(actualizado_por)`, huella[:], p.ID)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	escribirJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Servidor) anularEnlaceDashboard(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() || p.ID <= 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	_, err := s.db.ExecContext(r.Context(), `UPDATE configuracion_dashboard_aridos SET token_pantalla=NULL,token_creado_en=NULL,actualizado_por=? WHERE id=1`, p.ID)
	if err != nil && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
