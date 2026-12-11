package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"aridos/internal/seguridad"

	"github.com/go-sql-driver/mysql"
)

func TestDashboardReglas(t *testing.T) {
	for _, caso := range []struct {
		dias *float64
		tono string
	}{{nil, ""}, {numero(0), tonoProblema}, {numero(7), tonoProblema}, {numero(8), tonoAlerta}, {numero(21), tonoAlerta}, {numero(22), tonoBien}} {
		if tonoContinuidad(caso.dias) != caso.tono {
			t.Errorf("tonoContinuidad(%v) debió ser %q", caso.dias, caso.tono)
		}
	}

	zona := zonaRapaNui()
	ahora := time.Date(2026, 3, 15, 10, 0, 0, 0, zona)
	c := nuevoContextoDashboard(ahora, configuracionDashboard{MesInicio: 1})
	if c.mes.fechaDesde() != "2026-03-01" || c.mes.fechaHasta() != "2026-04-01" || c.mesAnterior.fechaDesde() != "2026-02-01" || c.nombreAnio() != "2026" {
		t.Fatalf("períodos de calendario: %+v %s", c.mes, c.nombreAnio())
	}
	if c.mes.nombreMes() != "marzo de 2026" {
		t.Fatalf("nombre del mes: %s", c.mes.nombreMes())
	}
	c = nuevoContextoDashboard(ahora, configuracionDashboard{MesInicio: 7})
	if c.anio.fechaDesde() != "2025-07-01" || c.anio.fechaHasta() != "2026-07-01" || c.nombreAnio() != "2025-2026" {
		t.Fatalf("año que parte en julio: %+v %s", c.anio, c.nombreAnio())
	}
	if c.mes.desde() != time.Date(2026, 3, 1, 5, 0, 0, 0, time.UTC) {
		t.Fatalf("el mes debe partir a medianoche de Rapa Nui: %v", c.mes.desde())
	}

	enRiesgo := repuestoDashboard{cantidad: 2, consumo: 3, diasReposicion: 45}
	if d := enRiesgo.diasQueAlcanza(); d == nil || *d != 20 || !enRiesgo.enRiesgo() {
		t.Fatalf("2 unidades a 3 por mes alcanzan 20 días y reponer toma 45: %v", d)
	}
	sinConsumo := repuestoDashboard{cantidad: 1, consumo: 0, diasReposicion: 45}
	if sinConsumo.diasQueAlcanza() != nil || sinConsumo.enRiesgo() {
		t.Fatal("un repuesto que no se consume no está en riesgo")
	}
	m := continuidadMaterial{disponible: 10, salidaDiaria: 3}
	if d := m.dias(); d == nil || *d != 3 {
		t.Fatalf("10 m³ a 3 m³ diarios alcanzan 3 días completos: %v", d)
	}
	d := demandaDashboard{solicitado: 10, enRevision: 2, autorizado: 6}
	if p := d.porcentaje(); p == nil || *p != 75 {
		t.Fatalf("6 de 8 m³ respondidos es 75%%: %v", p)
	}
	if p := (demandaDashboard{solicitado: 4, enRevision: 4}).porcentaje(); p != nil {
		t.Fatal("sin solicitudes respondidas no hay porcentaje")
	}
}

func TestDashboardMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_DASHBOARD")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con migracion_dashboard_aridos.sql")
	}
	conf, err := mysql.ParseDSN(dsn)
	if err != nil || conf.DBName != "gestion_aridos_pruebas" {
		t.Fatal("Usa la base aislada gestion_aridos_pruebas")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gestor, err := seguridad.NuevoGestor([]byte("0123456789abcdef0123456789abcdef"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s := &Servidor{db: db, sesiones: gestor, origenPermitido: "https://aridos.example.test"}
	ctx := context.Background()
	sufijo := strconv.FormatInt(time.Now().UnixNano(), 36)
	insertar := func(q string, a ...any) int64 {
		t.Helper()
		r, e := db.Exec(q, a...)
		if e != nil {
			t.Fatal(e)
		}
		id, _ := r.LastInsertId()
		return id
	}
	perfilQA := func(rol string) perfil {
		id := insertar("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", rol+sufijo+"@example.test", rol, "sin-acceso")
		return perfil{ID: id, Roles: []string{rol}}
	}
	mop, atencion, caja, operador, admin := perfilQA("mop"), perfilQA("atencion_municipal"), perfilQA("tesoreria"), perfilQA("operador_chancadora"), perfilQA("administrador")
	planta := insertar("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", "dash-"+sufijo, "Planta dashboard QA")
	insertar("INSERT INTO usuarios_plantas VALUES(?,?),(?,?)", mop.ID, planta, operador.ID, planta)
	material := insertar("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',100)", "d-"+sufijo, "Gravilla QA")
	insertar("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,6)", planta, material)
	transaccion := func(fn func(*sql.Tx) error) {
		t.Helper()
		tx, e := db.BeginTx(ctx, nil)
		if e == nil {
			defer tx.Rollback()
			if e = fn(tx); e == nil {
				e = tx.Commit()
			}
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	tablero := func() map[string]indicadorDashboard {
		t.Helper()
		var d dashboardMOP
		transaccion(func(tx *sql.Tx) error {
			var e error
			d, e = calcularDashboard(ctx, tx, time.Now())
			return e
		})
		if len(d.Indicadores) != 11 {
			t.Fatalf("deben ser 11 indicadores: %d", len(d.Indicadores))
		}
		porClave := map[string]indicadorDashboard{}
		for _, ind := range d.Indicadores {
			porClave[ind.Clave] = ind
		}
		return porClave
	}
	valor := func(ind indicadorDashboard) float64 {
		t.Helper()
		if ind.Valor == nil {
			t.Fatalf("%s sin valor: %+v", ind.Clave, ind)
		}
		return *ind.Valor
	}

	vacio := tablero()
	for _, clave := range []string{"costo-tarifa", "repuestos", "presupuesto", "recursos"} {
		if vacio[clave].Listo || vacio[clave].Falta == "" {
			t.Fatalf("%s debe pedir cargar datos: %+v", clave, vacio[clave])
		}
	}
	if !vacio["demanda"].Listo || vacio["demanda"].Valor != nil {
		t.Fatalf("sin solicitudes la demanda queda sin cifra: %+v", vacio["demanda"])
	}

	// Un trámite municipal completo: pide 8 m³, el MOP autoriza 6, se paga y se cargan 2.
	e := solicitudMunicipal{Operacion: "00000000-0000-4000-8000-0000000000d1", Planta: planta, RUT: "12.345.678-5", Nombre: "Ana", Apellido: "Tablero",
		Correo: "ana@example.test", Celular: "999999999", Total: 600, Lineas: []lineaSolicitudMunicipal{{Material: material, Cantidad: 6, Solicitada: 8}}}
	if err = normalizarSolicitudMunicipal(&e); err != nil {
		t.Fatal(err)
	}
	var folio string
	transaccion(func(tx *sql.Tx) error {
		var e2 error
		folio, e2 = registrarSolicitudMunicipal(ctx, tx, mop, e, modalidadGiroCaja)
		return e2
	})
	hoy, err := fechaMinimaRetiroQR(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	transaccion(func(tx *sql.Tx) error {
		return s.registrarDocumentoMunicipal(ctx, tx, atencion, folio, "giro", documentoMunicipal{Giro: "GIRO-D-" + sufijo})
	})
	transaccion(func(tx *sql.Tx) error {
		return s.registrarDocumentoMunicipal(ctx, tx, caja, folio, "pago", documentoMunicipal{Comprobante: "CAJA-D-" + sufijo, Fecha: hoy, Monto: 600})
	})
	var tramite []tramiteMunicipal
	transaccion(func(tx *sql.Tx) error {
		var e2 error
		tramite, e2 = leerFilasMunicipales(ctx, tx, "o.folio=?", []any{folio}, 0)
		return e2
	})
	f := tramite[0]
	if err = s.emitirComprobanteRetiroQR(ctx, mop, f.Token, entradaRetiroQR{RUT: f.RUT, Planta: planta, FechaRetiro: hoy, IdentidadVerificada: true}); err != nil {
		t.Fatal(err)
	}
	transaccion(func(tx *sql.Tx) error {
		var e2 error
		tramite, e2 = leerFilasMunicipales(ctx, tx, "o.folio=?", []any{folio}, 0)
		return e2
	})
	f = tramite[0]
	chofer := insertar("INSERT INTO choferes(nombre) VALUES(?)", "Chofer "+sufijo)
	vehiculo := insertar("INSERT INTO vehiculos(patente) VALUES(?)", sufijo[len(sufijo)-6:])
	carga := entradaEntregaRetiroQR{RUT: f.RUT, FolioComprobante: f.FolioRetiro, IdentidadVerificada: true, Operacion: "00000000-0000-4000-8000-0000000000d2",
		Fecha: hoy, Chofer: chofer, Vehiculo: vehiculo, Lineas: []lineaFlujo{{Material: material, Cantidad: 2}}}
	if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, carga); err != nil {
		t.Fatal(err)
	}
	// Producción del mes: 10 m³ entran al stock.
	insertar(`INSERT INTO movimientos_inventario_aridos(operacion,planta_id,material_id,tipo,cambio_fisico_m3,motivo,fecha_operativa,registrado_por)
		VALUES(?,?,?,'produccion',10,'Producción QA',?,?)`, "prod-"+sufijo, planta, material, hoy, operador.ID)
	insertar("UPDATE inventario_aridos SET fisico_m3=fisico_m3+10 WHERE planta_id=? AND material_id=?", planta, material)

	ind := tablero()
	if v := valor(ind["demanda"]); v != 75 {
		t.Fatalf("6 de 8 m³ autorizados es 75%%: %v", v)
	}
	if g := ind["demanda"].Grafico; g == nil || g.Tipo != "anillo" || ind["demanda"].Texto != "Se autorizaron 6 m³ de 8 m³ pedidos" {
		t.Fatalf("la demanda se dibuja como anillo: %+v", ind["demanda"])
	}
	if v := valor(ind["personas"]); v != 1 || !strings.HasPrefix(ind["personas"].Texto, "1 persona atendida en ") {
		t.Fatalf("personas atendidas: %+v", ind["personas"])
	}
	if g := ind["personas"].Grafico; g == nil || g.Tipo != "columnas" || len(g.Partes) == 0 || *g.Partes[len(g.Partes)-1].Valor != 1 {
		t.Fatalf("columnas por mes, la última es este mes: %+v", ind["personas"].Grafico)
	}
	if v := valor(ind["pagado-sin-retirar"]); v != 4 || !strings.HasPrefix(ind["pagado-sin-retirar"].Texto, "$400 pagados") || ind["pagado-sin-retirar"].Tono != "" {
		t.Fatalf("quedan 4 m³ pagados ($400): %+v", ind["pagado-sin-retirar"])
	}
	// Stock 14 físico, 4 reservado: 10 disponibles; salieron 2 m³ en 30 días.
	if v := valor(ind["continuidad"]); v != 150 || ind["continuidad"].Tono != tonoBien || len(ind["continuidad"].Grafico.Partes) != 1 {
		t.Fatalf("10 m³ a 2/30 m³ diarios son 150 días: %+v", ind["continuidad"])
	}
	if v := valor(ind["plata"]); v != 600 || len(ind["plata"].Grafico.Partes) != 2 || *ind["plata"].Grafico.Partes[1].Valor != 600 {
		t.Fatalf("plata del mes: %+v", ind["plata"])
	}
	if ind["memos"].Valor != nil || len(ind["memos"].Grafico.Partes) != 0 {
		t.Fatalf("un trámite con giro y Caja no es memo: %+v", ind["memos"])
	}
	if g := ind["tramite"].Grafico; !ind["tramite"].Listo || g == nil || len(g.Partes) != 2 || len(g.Hitos) != 3 || ind["tramite"].Valor == nil {
		t.Fatalf("tramos del trámite: %+v", ind["tramite"])
	}
	for _, clave := range []string{"tramite", "memos", "plata", "personas"} {
		if strings.Contains(strings.ToLower(ind[clave].Texto+ind[clave].Calculo), "flow") || strings.Contains(ind[clave].Calculo, "cartola") {
			t.Fatalf("%s no debe hablar de pagos en línea: %+v", clave, ind[clave])
		}
	}

	// Dos memos del mes: uno vuelve con el CIM timbrado y el otro sigue esperando el pago.
	memo := func(op, rut string) string {
		t.Helper()
		e := solicitudMunicipal{Operacion: op, Planta: planta, RUT: rut, Nombre: "Vecino", Apellido: "Memo",
			Correo: "memo@example.test", Total: 100, Lineas: []lineaSolicitudMunicipal{{Material: material, Cantidad: 1}}}
		if err := normalizarSolicitudMunicipal(&e); err != nil {
			t.Fatal(err)
		}
		var folio string
		transaccion(func(tx *sql.Tx) error {
			var e2 error
			folio, e2 = registrarSolicitudMunicipal(ctx, tx, mop, e, modalidadMemoCIM)
			return e2
		})
		return folio
	}
	pagado := memo("00000000-0000-4000-8000-0000000000d3", "11.111.111-1")
	memo("00000000-0000-4000-8000-0000000000d4", "22.222.222-2")
	transaccion(func(tx *sql.Tx) error {
		return registrarCIM(ctx, tx, mop, pagado, entradaCIM{CIM: "D" + sufijo, FechaPago: hoy, Monto: 100, RUT: "11.111.111-1", FechaRetiro: hoy,
			Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan Pakarati"})
	})
	ind = tablero()
	if v := valor(ind["memos"]); v != 1 || ind["memos"].Texto != "de 2 memos entregados este mes" || *ind["memos"].Grafico.Partes[1].Valor != 1 {
		t.Fatalf("1 de 2 memos pagado y 1 esperando: %+v", ind["memos"])
	}
	if v := valor(ind["plata"]); v != 700 {
		t.Fatalf("lo pagado suma el CIM del memo: %+v", ind["plata"])
	}

	// Privacidad: el tablero no debe exponer nombre, RUT, correo ni folios.
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/dashboard", nil)
	s.dashboardSesion(w, r.WithContext(context.WithValue(r.Context(), clavePerfil, mop)))
	if w.Code != 200 {
		t.Fatalf("dashboard del MOP: %d %s", w.Code, w.Body)
	}
	for _, dato := range []string{"Tablero", "12345678", "12.345.678", "ana@example.test", folio, f.Token, "GIRO-D-", "CAJA-D-"} {
		if strings.Contains(w.Body.String(), dato) {
			t.Fatalf("el dashboard expone %q", dato)
		}
	}
	w = httptest.NewRecorder()
	s.dashboardSesion(w, r.WithContext(context.WithValue(r.Context(), clavePerfil, caja)))
	if w.Code != http.StatusForbidden {
		t.Fatalf("Tesorería no debe ver el dashboard: %d", w.Code)
	}
	estadisticas := perfil{ID: mop.ID, Roles: []string{perfilEstadisticas}}
	w = httptest.NewRecorder()
	s.dashboardSesion(w, r.WithContext(context.WithValue(r.Context(), clavePerfil, estadisticas)))
	if w.Code != 200 {
		t.Fatalf("el perfil Estadísticas ve el dashboard: %d %s", w.Code, w.Body)
	}
	if estadisticas.permite("mop") || estadisticas.permite("operador_chancadora") || estadisticas.permite() {
		t.Fatal("el perfil Estadísticas no entra a Ventas, Entregas ni Administración")
	}

	// Enlace del televisor: solo Administración lo crea; el anterior deja de servir.
	llamar := func(p perfil, metodo, ruta string, cuerpo any, h func(http.ResponseWriter, *http.Request)) *httptest.ResponseRecorder {
		t.Helper()
		var b []byte
		if cuerpo != nil {
			b, _ = json.Marshal(cuerpo)
		}
		r := httptest.NewRequest(metodo, ruta, bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h(w, r.WithContext(context.WithValue(r.Context(), clavePerfil, p)))
		return w
	}
	if w := llamar(mop, "POST", "/api/dashboard/enlace", nil, s.crearEnlaceDashboard); w.Code != http.StatusForbidden {
		t.Fatalf("el MOP no crea enlaces de pantalla: %d", w.Code)
	}
	pantalla := func(token string) int {
		r := httptest.NewRequest("GET", "/api/pantalla/dashboard", nil)
		r.Header.Set("X-Pantalla", token)
		w := httptest.NewRecorder()
		s.dashboardPantalla(w, r)
		return w.Code
	}
	var enlace struct{ Token string }
	w = llamar(admin, "POST", "/api/dashboard/enlace", nil, s.crearEnlaceDashboard)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &enlace) != nil || len(enlace.Token) < 40 {
		t.Fatalf("crear enlace: %d %s", w.Code, w.Body)
	}
	if pantalla(enlace.Token) != 200 || pantalla("") != 401 || pantalla(strings.Repeat("x", 43)) != 401 {
		t.Fatal("el televisor debe entrar solo con el enlace vigente")
	}
	viejo := enlace.Token
	llamar(admin, "POST", "/api/dashboard/enlace", nil, s.crearEnlaceDashboard)
	if pantalla(viejo) != 401 {
		t.Fatal("al crear otro enlace el anterior debe dejar de servir")
	}
	if w := llamar(admin, "DELETE", "/api/dashboard/enlace", nil, s.anularEnlaceDashboard); w.Code != 204 {
		t.Fatalf("anular enlace: %d", w.Code)
	}
	var config configuracionDashboard
	if w := llamar(admin, "GET", "/api/dashboard/configuracion", nil, s.leerConfiguracionDashboard); json.Unmarshal(w.Body.Bytes(), &config) != nil || config.EnlaceActivo {
		t.Fatalf("configuración tras anular: %s", w.Body)
	}
	if w := llamar(admin, "PUT", "/api/dashboard/configuracion", map[string]int{"rutOrganizacionDesde": 10_000_000, "mesInicio": 1, "segundosRotacion": 30}, s.guardarConfiguracionDashboard); w.Code != 200 {
		t.Fatalf("guardar configuración: %d %s", w.Code, w.Body)
	}
	if ind := tablero(); valor(ind["personas"]) != 1 {
		t.Fatalf("la regla de RUT ya no separa a las personas atendidas: %+v", ind["personas"])
	}

	// Datos cargados a mano: costos, repuestos y presupuesto.
	datos := func(p perfil, metodo, ruta string, cuerpo any, valores map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		var b []byte
		if cuerpo != nil {
			b, _ = json.Marshal(cuerpo)
		}
		r := httptest.NewRequest(metodo, ruta, bytes.NewReader(b))
		for k, v := range valores {
			r.SetPathValue(k, v)
		}
		w := httptest.NewRecorder()
		manejadores := map[string]func(http.ResponseWriter, *http.Request, perfil){
			"PUT costos": s.guardarCostoDashboard, "GET costos": s.listarCostosDashboard, "DELETE costos": s.borrarCostoDashboard,
			"POST repuestos": s.guardarRepuestoDashboard, "PUT repuestos": s.guardarRepuestoDashboard, "DELETE repuestos": s.quitarRepuestoDashboard,
			"GET repuestos": s.listarRepuestosDashboard, "POST presupuesto": s.guardarPresupuestoDashboard, "GET presupuesto": s.listarPresupuestoDashboard,
		}
		partes := strings.Split(strings.Trim(strings.SplitN(ruta, "?", 2)[0], "/"), "/")
		manejadores[metodo+" "+partes[2]](w, r.WithContext(context.WithValue(r.Context(), clavePerfil, p)), p)
		return w
	}
	mesActual := time.Now().In(zonaRapaNui()).Format("2006-01")
	mesFuturo := time.Now().In(zonaRapaNui()).AddDate(0, 2, 0).Format("2006-01")
	if w := datos(mop, "PUT", "/api/dashboard/costos/"+mesFuturo, map[string]int64{"combustible": 100}, map[string]string{"periodo": mesFuturo}); w.Code != 409 {
		t.Fatalf("no se cargan costos de meses futuros: %d", w.Code)
	}
	if w := datos(mop, "PUT", "/api/dashboard/costos/"+mesActual, map[string]int64{"combustible": -1}, map[string]string{"periodo": mesActual}); w.Code != 409 {
		t.Fatalf("no se aceptan costos negativos: %d", w.Code)
	}
	if w := datos(mop, "PUT", "/api/dashboard/costos/"+mesActual, map[string]any{"combustible": 600, "remuneraciones": 900, "observacion": "  Mes   QA "}, map[string]string{"periodo": mesActual}); w.Code != 204 {
		t.Fatalf("guardar costo: %d %s", w.Code, w.Body)
	}
	var costos struct{ Filas []costoOperacion }
	if w := datos(mop, "GET", "/api/dashboard/costos?anio="+mesActual[:4], nil, nil); json.Unmarshal(w.Body.Bytes(), &costos) != nil || len(costos.Filas) != 12 {
		t.Fatalf("listar costos: %s", w.Body)
	}
	mesNumero, _ := strconv.Atoi(mesActual[5:])
	if c := costos.Filas[mesNumero-1]; !c.Cargado || c.Total != 1500 || c.ProducidoM3 != 10 || c.CostoM3 == nil || *c.CostoM3 != 150 || c.Observacion != "Mes QA" {
		t.Fatalf("costo del mes: %+v", c)
	}
	ind = tablero()
	costo := ind["costo-tarifa"]
	if !costo.Listo || valor(costo) != 150 || costo.Tono != tonoAlerta || costo.Texto != "Tarifa $100 · subsidio $50 por m³" {
		t.Fatalf("1.500 ÷ 10 m³ = $150 por m³ contra tarifa $100: %+v", costo)
	}
	if g := costo.Grafico; g == nil || len(g.Partes) != 2 || *g.Partes[0].Valor != 150 || *g.Partes[1].Valor != 100 {
		t.Fatalf("barras de costo y tarifa: %+v", costo.Grafico)
	}
	if rec := ind["recursos"]; !rec.Listo || valor(rec) != 1200 {
		t.Fatalf("8 m³ autorizados (6 del trámite y 2 de los memos) × $150 = $1.200: %+v", rec)
	}

	if w := datos(mop, "POST", "/api/dashboard/repuestos", map[string]any{"nombre": "Mandíbula chancadora", "origen": "marte", "via": "barco"}, nil); w.Code != 409 {
		t.Fatalf("origen inválido: %d", w.Code)
	}
	var nuevo struct{ ID int64 }
	w = datos(mop, "POST", "/api/dashboard/repuestos", map[string]any{"nombre": "Mandíbula chancadora", "origen": "continente", "via": "barco",
		"cantidad": 2, "consumoMensual": 3, "diasReposicion": 45, "costoUnitario": 1000}, nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &nuevo) != nil || nuevo.ID == 0 {
		t.Fatalf("crear repuesto: %d %s", w.Code, w.Body)
	}
	datos(mop, "POST", "/api/dashboard/repuestos", map[string]any{"nombre": "Filtro de aceite", "origen": "isla", "via": "local", "cantidad": 10, "consumoMensual": 1, "diasReposicion": 2}, nil)
	ind = tablero()
	if rep := ind["repuestos"]; !rep.Listo || valor(rep) != 1 || rep.Tono != tonoProblema || rep.Texto != "en riesgo · 1 de 2 vienen del continente" {
		t.Fatalf("repuestos: %+v", rep)
	}
	if w := datos(mop, "PUT", fmt.Sprintf("/api/dashboard/repuestos/%d", nuevo.ID), map[string]any{"nombre": "Mandíbula chancadora", "origen": "continente", "via": "avion",
		"cantidad": 10, "consumoMensual": 3, "diasReposicion": 45}, map[string]string{"id": strconv.FormatInt(nuevo.ID, 10)}); w.Code != 200 {
		t.Fatalf("editar repuesto: %d %s", w.Code, w.Body)
	}
	if rep := tablero()["repuestos"]; valor(rep) != 0 || rep.Tono != tonoBien {
		t.Fatalf("con 10 unidades alcanza 100 días: %+v", rep)
	}
	if w := datos(mop, "DELETE", fmt.Sprintf("/api/dashboard/repuestos/%d", nuevo.ID), nil, map[string]string{"id": strconv.FormatInt(nuevo.ID, 10)}); w.Code != 204 {
		t.Fatalf("quitar repuesto: %d", w.Code)
	}

	anio := time.Now().In(zonaRapaNui()).Year()
	if w := datos(mop, "POST", "/api/dashboard/presupuesto", map[string]any{"anio": anio, "item": "Combustible", "asignado": 1000, "ejecutado": 250}, nil); w.Code != 200 {
		t.Fatalf("crear ítem: %d %s", w.Code, w.Body)
	}
	if w := datos(mop, "POST", "/api/dashboard/presupuesto", map[string]any{"anio": anio, "item": "Combustible", "asignado": 5}, nil); w.Code != 409 {
		t.Fatalf("ítem repetido: %d", w.Code)
	}
	datos(mop, "POST", "/api/dashboard/presupuesto", map[string]any{"anio": anio + 1, "item": "Operación", "asignado": 500}, nil)
	ind = tablero()
	if p := ind["presupuesto"]; !p.Listo || valor(p) != 25 || p.Grafico == nil || p.Grafico.Tipo != "anillo" {
		t.Fatalf("$250 de $1.000 es 25%%: %+v", p)
	}
	ultimo := ind["recursos"].Detalle[len(ind["recursos"].Detalle)-1]
	if ultimo.Valor == nil || *ultimo.Valor != 500 || ultimo.Tono != tonoAlerta || ultimo.Nota != "faltan $700" {
		t.Fatalf("lo asignado para el próximo año se compara con lo estimado: %+v", ultimo)
	}
	var auditados int
	if err = db.QueryRow(`SELECT COUNT(*) FROM auditoria_aridos WHERE entidad IN ('costo_operacion','repuesto_critico','presupuesto') AND usuario_id=?`, mop.ID).Scan(&auditados); err != nil || auditados < 6 {
		t.Fatalf("cada carga debe quedar en el historial: %d %v", auditados, err)
	}
}
