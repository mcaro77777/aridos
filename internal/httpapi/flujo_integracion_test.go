package httpapi

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"aridos/internal/seguridad"
)

func TestFlujoAridosMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con ambos scripts de esquema aplicados")
	}
	t.Setenv("ARIDOS_DOCUMENTOS_DIR", t.TempDir())
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gestor, err := seguridad.NuevoGestor([]byte(strings.Repeat("a", 32)), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s, err := Nuevo(Opciones{DB: db, Sesiones: gestor, CompraDirecta: true, UsuarioAdministrador: "admin-qa", ClaveAdministrador: "clave-local-qa"})
	if err != nil {
		t.Fatal(err)
	}

	llamada := func(metodo, ruta, cuerpo string, cookie *http.Cookie, esperado int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != esperado {
			t.Fatalf("%s %s: esperado %d, recibido %d: %s", metodo, ruta, esperado, w.Code, w.Body.String())
		}
		return w
	}
	iniciar := func(usuario, clave string) *http.Cookie {
		t.Helper()
		w := llamada("POST", "/api/auth/login", fmt.Sprintf("{\"usuario\":%q,\"contrasena\":%q}", usuario, clave), nil, 200)
		return w.Result().Cookies()[0]
	}
	accion := func(cookie *http.Cookie, accion, body string) int64 {
		t.Helper()
		w := llamada("POST", "/api/flujo/"+accion, body, cookie, 200)
		var res struct{ Resultado int64 }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if res.Resultado <= 0 {
			t.Fatalf("acción %s sin identificador", accion)
		}
		return res.Resultado
	}
	semilla := func(q string) int64 {
		t.Helper()
		res, err := db.Exec(q)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	otro := semilla("INSERT INTO solicitantes(nombre) VALUES('Otro cliente de pruebas')")
	semilla("INSERT INTO solicitantes(nombre,activo) VALUES('Ficha inactiva QA',0)")
	semilla(fmt.Sprintf("INSERT INTO solicitudes(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra,observaciones) VALUES('cim','CIM-ANTERIOR-QA',2026,%d,'2026-01-01','Observación interna QA')", otro))
	chofer := semilla("INSERT INTO choferes(nombre) VALUES('Chofer QA')")
	vehiculo := semilla("INSERT INTO vehiculos(patente) VALUES('QA1234')")
	var material int64
	if err = db.QueryRow("SELECT id FROM materiales WHERE codigo='arena'").Scan(&material); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE materiales SET precio_unitario_actual_clp=NULL WHERE id=?", material); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("UPDATE materiales SET precio_unitario_actual_clp=NULL,activo=1 WHERE id=?", material)

	const clave = "Clave exclusiva QA!"
	bootstrap := iniciar("admin-qa", "clave-local-qa")
	llamada("GET", "/api/auth/session", "", bootstrap, 200)
	var idAdministradorConfigurado int64
	if err := db.QueryRow("SELECT id FROM usuarios WHERE correo=? AND nombre='admin-qa'", identificadorAdministradorConfigurado("admin-qa")).Scan(&idAdministradorConfigurado); err != nil || idAdministradorConfigurado <= 0 {
		t.Fatalf("El administrador configurado no tiene identidad de auditoría: %d (%v)", idAdministradorConfigurado, err)
	}
	llamada("GET", fmt.Sprintf("/api/flujo/usuarios/%d/perfiles", idAdministradorConfigurado), "", bootstrap, 404)
	accion(bootstrap, "usuario", fmt.Sprintf("{\"nombre\":\"Admin QA\",\"correo\":\"admin@example.test\",\"clave\":%q,\"rol\":\"administrador\"}", clave))
	admin := iniciar("admin@example.test", clave)
	planta := accion(admin, "planta", "{\"nombre\":\"Planta QA\",\"codigo\":\"QA\"}")
	cuenta := accion(admin, "cuenta", "{\"nombre\":\"Cuenta QA\",\"codigo\":\"QA\",\"tipo\":\"corriente\",\"nota\":\"Banco QA\",\"referencia\":\"12345\"}")
	crear := func(nombre, rol string, cliente, planta int64) *http.Cookie {
		correo := nombre + "@example.test"
		accion(admin, "usuario", fmt.Sprintf("{\"nombre\":%q,\"correo\":%q,\"clave\":%q,\"rol\":%q,\"cliente\":%d,\"planta\":%d}", nombre, correo, clave, rol, cliente, planta))
		return iniciar(correo, clave)
	}
	muni := crear("muni", "atencion_municipal", 0, 0)
	solicitante := accion(muni, "cliente", `{"nombre":"Cliente aislado de pruebas"}`)
	habilitar := fmt.Sprintf(`{"id":%d,"correo":"cliente@example.test","clave":%q}`, solicitante, clave)
	llamada("POST", "/api/flujo/habilitar-portal", habilitar, muni, 403)
	accion(admin, "habilitar-portal", habilitar)
	cliente := iniciar("cliente@example.test", clave)
	tercero := crear("tercero", "cliente", otro, 0)
	teso := crear("teso", "tesoreria", 0, 0)
	operador := crear("planta", "operador_chancadora", 0, planta)
	mop := crear("mop", "mop", 0, 0)
	for _, prueba := range []struct {
		cookie *http.Cookie
		ver    bool
	}{{muni, false}, {mop, true}, {admin, true}} {
		respuesta := llamada("GET", "/api/flujo/clientes?incluir_inactivos=1", "", prueba.cookie, 200)
		if strings.Contains(respuesta.Body.String(), "Ficha inactiva QA") != prueba.ver {
			t.Fatalf("Visibilidad incorrecta de fichas inactivas: %s", respuesta.Body.String())
		}
	}

	movimientoStock := func(plantaID int64, tipo string, cantidad int) string {
		return fmt.Sprintf(`{"planta":%d,"tipo":%q,"nota":"Conteo QA","lineas":[{"material":%d,"cantidad":%d}]}`, plantaID, tipo, material, cantidad)
	}
	apertura := movimientoStock(planta, "inicial", 30)
	llamada("POST", "/api/flujo/stock", apertura, operador, 403)
	llamada("POST", "/api/flujo/stock", apertura, mop, 403)
	idCuenta := func(correo string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow("SELECT id FROM usuarios WHERE correo=?", correo).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	idMop := idCuenta("mop@example.test")
	rutaPlantasGestion := "/api/flujo/plantas?ambito=gestion-stock"
	llamada("GET", rutaPlantasGestion, "", operador, 403)
	sinPlantaMop := llamada("GET", rutaPlantasGestion, "", mop, 200)
	if !strings.Contains(sinPlantaMop.Body.String(), `"filas":[]`) {
		t.Fatalf("El MOP sin planta asignada no debe recibir plantas editables: %s", sinPlantaMop.Body.String())
	}
	llamada("PUT", fmt.Sprintf("/api/flujo/usuarios/%d/perfiles", idMop),
		fmt.Sprintf(`{"perfiles":["mop"],"plantas":[%d]}`, planta), admin, 200)
	mop = iniciar("mop@example.test", clave)
	plantasMop := llamada("GET", rutaPlantasGestion, "", mop, 200)
	if !strings.Contains(plantasMop.Body.String(), fmt.Sprintf(`"id":%d`, planta)) {
		t.Fatalf("Falta la planta asignada en el alcance de gestión del MOP: %s", plantasMop.Body.String())
	}
	accion(mop, "stock", apertura)
	llamada("POST", "/api/flujo/stock", apertura, admin, 409)
	llamada("POST", "/api/flujo/stock", movimientoStock(planta, "ajuste", 5), muni, 403)
	llamada("POST", "/api/flujo/stock", movimientoStock(planta, "ajuste", 5), operador, 403)
	accion(mop, "stock", movimientoStock(planta, "ajuste", 5))
	accion(admin, "stock", movimientoStock(planta, "ajuste", -5))
	llamada("POST", "/api/flujo/cliente", `{"nombre":"No autorizado"}`, cliente, 403)
	clientes := llamada("GET", "/api/flujo/clientes", "", cliente, 200)
	if strings.Contains(clientes.Body.String(), "Otro cliente") || !strings.Contains(clientes.Body.String(), `"acceso_portal":1`) {
		t.Fatalf("Fichas del cliente inválidas: %s", clientes.Body.String())
	}
	llamada("POST", "/api/flujo/pedido", fmt.Sprintf(`{"cliente":%d,"lineas":[{"material":%d,"cantidad":12}]}`, otro, material), cliente, 403)
	pedidoSinFicha := fmt.Sprintf(`{"lineas":[{"material":%d,"cantidad":12}]}`, material)
	const notaSolicitante = "Indicación del cliente QA"
	pedido := accion(cliente, "pedido", fmt.Sprintf(`{"nota":%q,"lineas":[{"material":%d,"cantidad":12}]}`, notaSolicitante, material))
	if pedidos := llamada("GET", "/api/flujo/pedidos?pendientes=1", "", muni, 200); !strings.Contains(pedidos.Body.String(), `"estado":"recibido"`) {
		t.Fatalf("La solicitud nueva no aparece entre las pendientes: %s", pedidos.Body.String())
	}
	if pedidos := llamada("GET", "/api/flujo/pedidos", "", muni, 200); !strings.Contains(pedidos.Body.String(), `"contacto":"cliente@example.test"`) {
		t.Fatalf("El pedido no conserva el correo de contacto: %s", pedidos.Body.String())
	}
	if anterior := llamada("GET", "/api/flujo/historico-cliente", "", cliente, 200); !strings.Contains(anterior.Body.String(), `"filas":[]`) {
		t.Fatalf("Se filtró el historial de una ficha ajena: %s", anterior.Body.String())
	}
	consultaOtro := llamada("GET", fmt.Sprintf("/api/flujo/pedido-lineas/%d", pedido), "", tercero, 200)
	if !strings.Contains(consultaOtro.Body.String(), "\"filas\":[]") {
		t.Fatal("Se filtró un pedido de otro cliente")
	}
	llamada("GET", "/api/solicitantes", "", cliente, 403)
	rutaPropuesta := fmt.Sprintf("/api/flujo/cotizacion-propuesta/%d", pedido)
	llamada("GET", rutaPropuesta, "", nil, 401)
	llamada("GET", rutaPropuesta, "", cliente, 403)
	llamada("GET", rutaPropuesta, "", teso, 403)
	llamada("GET", "/api/flujo/cotizacion-propuesta/9223372036854775807", "", muni, 404)
	leerPropuesta := func(cookie *http.Cookie) propuestaCotizacion {
		t.Helper()
		respuesta := llamada("GET", rutaPropuesta, "", cookie, 200)
		var propuesta propuestaCotizacion
		if err := json.Unmarshal(respuesta.Body.Bytes(), &propuesta); err != nil {
			t.Fatal(err)
		}
		if len(propuesta.Lineas) != 1 {
			t.Fatalf("Materiales de propuesta incorrectos: %s", respuesta.Body.String())
		}
		return propuesta
	}
	sinTarifa := leerPropuesta(muni)
	if !sinTarifa.Lineas[0].MaterialActivo || sinTarifa.Lineas[0].Precio != nil {
		t.Fatal("Una tarifa sin configurar debe quedar vacía")
	}
	if _, err = db.Exec("UPDATE materiales SET precio_unitario_actual_clp=9800,activo=0 WHERE id=?", material); err != nil {
		t.Fatal(err)
	}
	if inactiva := leerPropuesta(muni); inactiva.Lineas[0].MaterialActivo || inactiva.Lineas[0].Precio != nil {
		t.Fatal("Un material inactivo debe quedar identificado y sin precio sugerido")
	}
	if _, err = db.Exec("UPDATE materiales SET activo=1 WHERE id=?", material); err != nil {
		t.Fatal(err)
	}
	vigenciaAntes := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	propuesta := leerPropuesta(admin)
	vigenciaDespues := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	linea := propuesta.Lineas[0]
	if propuesta.PedidoID != pedido || propuesta.Cliente != "Cliente aislado de pruebas" ||
		propuesta.Observaciones != notaSolicitante || !propuesta.AccesoPortal ||
		(propuesta.Hasta != vigenciaAntes && propuesta.Hasta != vigenciaDespues) ||
		linea.MaterialID != material || linea.Material == "" || linea.CantidadM3 != 12 || !linea.MaterialActivo || linea.Precio == nil || *linea.Precio != 9800 {
		t.Fatalf("Propuesta incorrecta: %+v, material: %+v", propuesta, linea)
	}
	if previo := llamada("GET", "/api/flujo/cotizaciones", "", cliente, 200); !strings.Contains(previo.Body.String(), `"filas":[]`) {
		t.Fatalf("Preparar una propuesta no debe publicar una cotización: %s", previo.Body.String())
	}
	const notaCotizacion = "Condiciones revisadas QA"
	armarCotizacion := func(hasta string) string {
		return fmt.Sprintf(`{"id":%d,"hasta":%q,"nota":%q,"lineas":[{"material":%d,"cantidad":12,"precio":10000}]}`, pedido, hasta, notaCotizacion, material)
	}
	llamada("POST", "/api/flujo/cotizar", armarCotizacion("2000-01-01"), muni, 409)
	cuerpoCotizacion := armarCotizacion(propuesta.Hasta)
	cotizacion := accion(muni, "cotizar", cuerpoCotizacion)
	llamada("POST", "/api/flujo/cotizar", cuerpoCotizacion, admin, 409)
	llamada("GET", rutaPropuesta, "", muni, 409)
	publicada := llamada("GET", "/api/flujo/cotizaciones", "", cliente, 200)
	var publicadas struct {
		Filas []struct {
			ID            int64
			Estado        string
			Observaciones string
			Monto         json.Number `json:"monto_clp"`
		}
	}
	if err = json.Unmarshal(publicada.Body.Bytes(), &publicadas); err != nil || len(publicadas.Filas) != 1 ||
		publicadas.Filas[0].ID != cotizacion || publicadas.Filas[0].Estado != "emitida" || publicadas.Filas[0].Observaciones != notaCotizacion || publicadas.Filas[0].Monto.String() != "120000" {
		t.Fatalf("Cotización publicada incorrecta: %s (%v)", publicada.Body.String(), err)
	}
	detalle := llamada("GET", fmt.Sprintf("/api/flujo/cotizacion-lineas/%d", cotizacion), "", cliente, 200)
	var detallePublicado struct {
		Filas []struct{ Precio json.Number }
	}
	if err = json.Unmarshal(detalle.Body.Bytes(), &detallePublicado); err != nil || len(detallePublicado.Filas) != 1 || detallePublicado.Filas[0].Precio.String() != "10000" {
		t.Fatalf("El precio editado no llegó al cliente: %s (%v)", detalle.Body.String(), err)
	}
	if ajena := llamada("GET", "/api/flujo/cotizaciones", "", tercero, 200); !strings.Contains(ajena.Body.String(), `"filas":[]`) {
		t.Fatalf("Se filtró la cotización de otro cliente: %s", ajena.Body.String())
	}
	if pedidos := llamada("GET", "/api/flujo/pedidos?pendientes=1", "", muni, 200); !strings.Contains(pedidos.Body.String(), `"filas":[]`) {
		t.Fatalf("La solicitud cotizada sigue entre las pendientes: %s", pedidos.Body.String())
	}
	llamada("POST", "/api/flujo/aceptar", fmt.Sprintf("{\"id\":%d}", cotizacion), tercero, 403)
	accion(cliente, "aceptar", fmt.Sprintf("{\"id\":%d}", cotizacion))
	orden := accion(muni, "orden", fmt.Sprintf("{\"id\":%d,\"cuenta\":%d}", cotizacion, cuenta))
	autorizar := fmt.Sprintf("{\"id\":%d,\"planta\":%d,\"tipo\":\"cim\",\"nombre\":\"QA-2026\"}", orden, planta)
	llamada("POST", "/api/flujo/autorizar", autorizar, teso, 409)
	pago := accion(cliente, "informar-pago", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-27\",\"monto\":120000,\"referencia\":\"Pago QA\"}", orden))
	if pagos := llamada("GET", "/api/flujo/pagos?pendientes=1", "", teso, 200); !strings.Contains(pagos.Body.String(), `"estado":"en_revision"`) {
		t.Fatalf("El pago informado no aparece entre los pendientes: %s", pagos.Body.String())
	}
	archivo := llamada("POST", fmt.Sprintf("/api/flujo/comprobantes/%d", pago), "%PDF-1.7\n%%EOF", cliente, 201)
	var doc struct{ ID int64 }
	if err = json.Unmarshal(archivo.Body.Bytes(), &doc); err != nil || doc.ID <= 0 {
		t.Fatalf("Comprobante inválido: %s", archivo.Body.String())
	}
	llamada("GET", fmt.Sprintf("/api/flujo/archivo/%d", doc.ID), "", tercero, 404)
	llamada("GET", fmt.Sprintf("/api/flujo/archivo/%d", doc.ID), "", teso, 200)
	accion(teso, "confirmar-pago", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-27\",\"monto\":120000,\"referencia\":\"Cartola QA\"}", pago))
	if pagos := llamada("GET", "/api/flujo/pagos?pendientes=1", "", teso, 200); !strings.Contains(pagos.Body.String(), `"filas":[]`) {
		t.Fatalf("El pago confirmado sigue entre los pendientes: %s", pagos.Body.String())
	}
	retiro := accion(teso, "autorizar", autorizar)
	llamada("POST", "/api/flujo/stock", movimientoStock(planta, "ajuste", -19), admin, 409)
	if disponibilidad := llamada("GET", "/api/portal/flujo/disponibilidad", "", cliente, 200); !strings.Contains(disponibilidad.Body.String(),
		`"columnas":["planta","material","disponible_m3"]`) || !strings.Contains(disponibilidad.Body.String(), `"disponible_m3":"18.000"`) {
		t.Fatalf("Disponibilidad del portal incorrecta tras la reserva: %s", disponibilidad.Body.String())
	}
	llamada("GET", "/api/flujo/movimientos", "", cliente, 403)
	llamada("GET", "/api/flujo/inventario?ambito=chancadora", "", muni, 403)
	entrega := func(cantidad int) int64 {
		viaje := accion(operador, "coordinar", fmt.Sprintf("{\"id\":%d,\"planta\":%d,\"fecha\":\"2026-11-28\"}", retiro, planta))
		accion(operador, "despachar", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-28\",\"chofer\":%d,\"vehiculo\":%d,\"lineas\":[{\"material\":%d,\"cantidad\":%d}]}", viaje, chofer, vehiculo, material, cantidad))
		return viaje
	}
	ultimo := entrega(6)
	var solicitudVenta, entregaVenta int64
	err = db.QueryRow("SELECT o.solicitud_id,v.entrega_id FROM viajes_aridos v JOIN retiros_aridos r ON r.id=v.retiro_id JOIN ordenes_pago_aridos o ON o.id=r.orden_id WHERE v.id=?", ultimo).
		Scan(&solicitudVenta, &entregaVenta)
	if err != nil {
		t.Fatal(err)
	}
	rutaSolicitudVenta := fmt.Sprintf("/api/solicitudes/%d", solicitudVenta)
	const anularHistorico = `{"motivo":"Corrección histórica QA"}`
	llamada("PATCH", rutaSolicitudVenta, `{"observaciones":"Edición histórica QA"}`, admin, 409)
	llamada("POST", rutaSolicitudVenta+"/anular", anularHistorico, admin, 409)
	llamada("POST", rutaSolicitudVenta+"/entregas", fmt.Sprintf(`{"fechaEntrega":"2026-11-28","materiales":[{"materialId":%d,"cantidadEntregada":1}]}`, material), admin, 409)
	llamada("POST", fmt.Sprintf("/api/entregas/%d/anular", entregaVenta), anularHistorico, admin, 409)
	filtroStock := fmt.Sprintf("?planta_id=%d&material_id=%d", planta, material)
	if inventario := llamada("GET", "/api/flujo/inventario"+filtroStock, "", teso, 200); !strings.Contains(inventario.Body.String(),
		`"saldo_inicial_m3":"30.000"`) || !strings.Contains(inventario.Body.String(), `"disponible_m3":"18.000"`) {
		t.Fatalf("El despacho debe conservar el saldo disponible: %s", inventario.Body.String())
	}
	var historial struct {
		Filas []struct {
			ID          int64
			Tipo        string
			Responsable string
			Motivo      string
			Cambio      string `json:"cambio_disponible_m3"`
			Saldo       string `json:"saldo_disponible_m3"`
			Folio       string `json:"folio_orden"`
			Referencia  string `json:"codigo_referencia"`
			Cliente     string
			Fecha       string `json:"fecha_operativa"`
		}
	}
	rutaMovimientos := "/api/flujo/movimientos" + filtroStock
	movimientos := llamada("GET", rutaMovimientos, "", muni, 200)
	if err = json.Unmarshal(movimientos.Body.Bytes(), &historial); err != nil || len(historial.Filas) != 5 {
		t.Fatalf("Historial de inventario incompleto: %s (%v)", movimientos.Body.String(), err)
	}
	despacho, reserva, resta, suma, inicial := historial.Filas[0], historial.Filas[1], historial.Filas[2], historial.Filas[3], historial.Filas[4]
	if despacho.Tipo != "despacho" || despacho.Responsable != "planta" || despacho.Cambio != "0.000" || despacho.Saldo != "18.000" ||
		!strings.HasPrefix(despacho.Fecha, "2026-11-28") || reserva.Tipo != "reserva" || reserva.Responsable != "teso" ||
		reserva.Cambio != "-12.000" || reserva.Saldo != "18.000" || reserva.Folio == "" || reserva.Referencia != "QA-2026" ||
		reserva.Cliente != "Cliente aislado de pruebas" || despacho.Cliente != reserva.Cliente ||
		resta.Tipo != "ajuste" || resta.Cambio != "-5.000" || resta.Motivo != "Conteo QA" || suma.Cambio != "5.000" || inicial.Tipo != "inicial" {
		t.Fatalf("Detalles de movimientos incorrectos: %s", movimientos.Body.String())
	}
	conCursor := llamada("GET", fmt.Sprintf("%s&antes_id=%d", rutaMovimientos, despacho.ID), "", mop, 200)
	if err = json.Unmarshal(conCursor.Body.Bytes(), &historial); err != nil || len(historial.Filas) != 4 ||
		historial.Filas[0].ID != reserva.ID || historial.Filas[0].Saldo != "18.000" {
		t.Fatalf("El cursor debe conservar el saldo acumulado: %s (%v)", conCursor.Body.String(), err)
	}
	var fisico, reservado int
	if err = db.QueryRow("SELECT CAST(fisico_m3 AS SIGNED),CAST(reservado_m3 AS SIGNED) FROM inventario_aridos WHERE planta_id=? AND material_id=?", planta, material).Scan(&fisico, &reservado); err != nil || fisico != 24 || reservado != 6 {
		t.Fatalf("Stock tras entrega parcial: %d %d %v", fisico, reservado, err)
	}
	entrega(6)
	if err = db.QueryRow("SELECT CAST(fisico_m3 AS SIGNED),CAST(reservado_m3 AS SIGNED) FROM inventario_aridos WHERE planta_id=? AND material_id=?", planta, material).Scan(&fisico, &reservado); err != nil || fisico != 18 || reservado != 0 {
		t.Fatalf("Stock tras cierre: %d %d %v", fisico, reservado, err)
	}
	accion(operador, "revertir-despacho", fmt.Sprintf("{\"id\":%d,\"nota\":\"Corrección QA\"}", ultimo))
	if err = db.QueryRow("SELECT CAST(fisico_m3 AS SIGNED),CAST(reservado_m3 AS SIGNED) FROM inventario_aridos WHERE planta_id=? AND material_id=?", planta, material).Scan(&fisico, &reservado); err != nil || fisico != 24 || reservado != 6 {
		t.Fatalf("Stock tras reversa: %d %d %v", fisico, reservado, err)
	}
	entrega(6)
	accion(mop, "stock", movimientoStock(planta, "produccion", 2))
	accion(admin, "stock", movimientoStock(planta, "ingreso", 1))
	rutaOperativa := rutaMovimientos + "&alcance=operativo"
	operativos := llamada("GET", rutaOperativa, "", operador, 200)
	if err = json.Unmarshal(operativos.Body.Bytes(), &historial); err != nil || len(historial.Filas) != 5 {
		t.Fatalf("Historial operativo incompleto: %s (%v)", operativos.Body.String(), err)
	}
	tiposOperativos := []string{"ingreso", "produccion", "ajuste", "ajuste", "inicial"}
	for i, tipo := range tiposOperativos {
		if historial.Filas[i].Tipo != tipo {
			t.Fatalf("Historial operativo contiene movimientos incorrectos: %s", operativos.Body.String())
		}
	}
	if historial.Filas[0].Saldo != "21.000" || historial.Filas[1].Saldo != "20.000" {
		t.Fatalf("El saldo histórico debe conservar las reservas previas: %s", operativos.Body.String())
	}
	cursorOperativo := llamada("GET", fmt.Sprintf("%s&antes_id=%d", rutaOperativa, historial.Filas[1].ID), "", mop, 200)
	if err = json.Unmarshal(cursorOperativo.Body.Bytes(), &historial); err != nil || len(historial.Filas) != 3 || historial.Filas[0].ID != resta.ID {
		t.Fatalf("El cursor del historial operativo debe saltar ventas y despachos: %s (%v)", cursorOperativo.Body.String(), err)
	}
	exportado := llamada("GET", rutaOperativa+"&formato=csv", "", mop, 200)
	filasCSV, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(exportado.Body.String(), "\ufeff"))).ReadAll()
	if err != nil || len(filasCSV) != len(tiposOperativos)+1 || !slices.Contains(filasCSV[0], "tipo") {
		t.Fatalf("CSV operativo inválido: %s (%v)", exportado.Body.String(), err)
	}
	columnaTipo := slices.Index(filasCSV[0], "tipo")
	for i, tipo := range tiposOperativos {
		if filasCSV[i+1][columnaTipo] != tipo {
			t.Fatalf("El CSV operativo no coincide con el historial: %s", exportado.Body.String())
		}
	}
	abonos := llamada("GET", "/api/flujo/abonos", "", teso, 200)
	var a struct{ Filas []struct{ ID int64 } }
	if err = json.Unmarshal(abonos.Body.Bytes(), &a); err != nil || len(a.Filas) != 1 {
		t.Fatalf("Abonos inválidos: %s (%v)", abonos.Body.String(), err)
	}
	rendicion := accion(teso, "rendir", fmt.Sprintf("{\"cuenta\":%d,\"fecha\":\"2026-11-01\",\"hasta\":\"2026-11-30\",\"ids\":[%d]}", cuenta, a.Filas[0].ID))
	accion(mop, "revisar-rendicion", fmt.Sprintf("{\"id\":%d,\"tipo\":\"revisada\"}", rendicion))
	llamada("GET", "/api/flujo/rendiciones?desde=2026-11-01&formato=csv", "", mop, 200)
	llamada("GET", "/api/flujo/panel?desde=2026-11-01&hasta=2026-11-30", "", mop, 200)
	vinculo := fmt.Sprintf(`{"id":%d,"correo":"cliente@example.test"}`, otro)
	llamada("POST", "/api/flujo/vincular-historial", vinculo, muni, 403)
	accion(admin, "vincular-historial", vinculo)
	anterior := llamada("GET", "/api/flujo/historico-cliente", "", cliente, 200)
	if !strings.Contains(anterior.Body.String(), "CIM-ANTERIOR-QA") || strings.Contains(anterior.Body.String(), "Observación interna QA") || strings.Contains(anterior.Body.String(), "QA-2026") {
		t.Fatalf("El historial vinculado expone datos incorrectos: %s", anterior.Body.String())
	}
	llamada("POST", "/api/flujo/pedido", pedidoSinFicha, cliente, 409)

	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "1")
	t.Setenv("ARIDOS_REGISTRO_MODO", "")
	t.Setenv("ARIDOS_SMTP_HOST", "")
	const nuevoCorreo = "vecino-directo@example.test"
	altaDirecta := func(correo, contrasena string, esperado int) {
		t.Helper()
		cuerpo := fmt.Sprintf(`{"nombre":"Otro cliente de pruebas","correo":%q,"contrasena":%q}`, correo, contrasena)
		llamada("POST", "/api/auth/registro", cuerpo, nil, esperado)
	}
	altaDirecta(nuevoCorreo, "corta", 400)
	altaDirecta(nuevoCorreo, clave, 201)
	altaDirecta(nuevoCorreo, "Otra clave válida QA", 409)
	altaDirecta("admin@example.test", "Otra clave válida QA", 409)
	vecino := iniciar(nuevoCorreo, clave)
	llamada("GET", "/api/flujo/usuarios", "", vecino, 403)
	vinculoDirecto := fmt.Sprintf(`{"id":%d,"correo":%q}`, otro, nuevoCorreo)
	llamada("POST", "/api/flujo/vincular-historial", vinculoDirecto, admin, 409)
	if historico := llamada("GET", "/api/flujo/historico-cliente", "", vecino, 200); !strings.Contains(historico.Body.String(), `"filas":[]`) {
		t.Fatalf("El alta directa recibió historial ajeno: %s", historico.Body.String())
	}
	accion(vecino, "pedido", pedidoSinFicha)
	ventanilla := accion(muni, "cliente", `{"nombre":"Cliente de ventanilla QA"}`)
	pedidoVentanilla := accion(muni, "pedido", fmt.Sprintf(`{"cliente":%d,"lineas":[{"material":%d,"cantidad":1}]}`, ventanilla, material))
	respuestaVentanilla := llamada("GET", fmt.Sprintf("/api/flujo/cotizacion-propuesta/%d", pedidoVentanilla), "", muni, 200)
	var propuestaVentanilla propuestaCotizacion
	if err = json.Unmarshal(respuestaVentanilla.Body.Bytes(), &propuestaVentanilla); err != nil || propuestaVentanilla.AccesoPortal {
		t.Fatalf("Una ficha de ventanilla sin cuenta no tiene acceso al portal: %s (%v)", respuestaVentanilla.Body.String(), err)
	}

	rutaCuenta := func(correo string) string {
		return fmt.Sprintf("/api/flujo/usuarios/%d/perfiles", idCuenta(correo))
	}
	comprobarPerfiles := func(respuesta *httptest.ResponseRecorder, perfiles []string, plantas []int64, vinculado, puedeEditar bool) {
		t.Helper()
		var asignacion struct {
			Perfiles         []string
			Plantas          []int64
			VinculadoCliente bool `json:"vinculado_cliente"`
			PuedeEditar      bool `json:"puede_editar"`
		}
		err := json.Unmarshal(respuesta.Body.Bytes(), &asignacion)
		slices.Sort(asignacion.Perfiles)
		slices.Sort(asignacion.Plantas)
		if err != nil || asignacion.Perfiles == nil || asignacion.Plantas == nil ||
			!slices.Equal(asignacion.Perfiles, perfiles) || !slices.Equal(asignacion.Plantas, plantas) ||
			asignacion.VinculadoCliente != vinculado || asignacion.PuedeEditar != puedeEditar {
			t.Fatalf("Asignación incorrecta: %s (%v)", respuesta.Body.String(), err)
		}
	}

	rutaOperador := rutaCuenta("planta@example.test")
	llamada("GET", rutaOperador, "", nil, 401)
	llamada("GET", rutaOperador, "", muni, 403)
	comprobarPerfiles(llamada("GET", rutaOperador, "", bootstrap, 200), []string{"operador_chancadora"}, []int64{planta}, false, true)
	const soloMOP = `{"perfiles":["mop"],"plantas":[]}`
	llamada("PUT", rutaOperador, soloMOP, muni, 403)
	llamada("PUT", rutaCuenta("admin@example.test"), soloMOP, admin, 409)
	llamada("GET", "/api/flujo/usuarios/9223372036854775807/perfiles", "", admin, 404)

	nuevaPlanta := `{"nombre":"Segunda planta QA","codigo":"QA2"}`
	llamada("POST", "/api/flujo/planta", nuevaPlanta, muni, 403)
	segundaPlanta := accion(bootstrap, "planta", nuevaPlanta)
	llamada("POST", "/api/flujo/stock", movimientoStock(segundaPlanta, "inicial", 6), operador, 403)
	llamada("POST", "/api/flujo/stock", movimientoStock(segundaPlanta, "inicial", 6), mop, 403)
	accion(admin, "stock", movimientoStock(segundaPlanta, "inicial", 6))
	for _, recurso := range []string{"plantas", "inventario", "movimientos"} {
		ruta := "/api/flujo/" + recurso + "?ambito=chancadora"
		if ajena := llamada("GET", ruta, "", operador, 200); strings.Contains(ajena.Body.String(), "Segunda planta QA") {
			t.Fatalf("Se mostró una planta ajena en %s: %s", recurso, ajena.Body.String())
		}
	}
	var altaAuditada bool
	if err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM auditoria_aridos
		WHERE entidad='flujo' AND entidad_id=? AND accion='planta' AND origen='usuario' AND usuario_id=?)`, segundaPlanta, idAdministradorConfigurado).Scan(&altaAuditada); err != nil || !altaAuditada {
		t.Fatalf("El alta de planta desde el administrador configurado debe quedar auditada: %t (%v)", altaAuditada, err)
	}
	plantaInactiva := semilla("INSERT INTO plantas(codigo,nombre,activa) VALUES('QA3','Planta inactiva QA',0)")
	for _, invalida := range []string{
		`{"perfiles":[],"plantas":[]}`,
		`{"perfiles":["sin_registrar"],"plantas":[]}`,
		`{"perfiles":["mop","mop"],"plantas":[]}`,
		`{"perfiles":["operador_chancadora"],"plantas":[]}`,
		fmt.Sprintf(`{"perfiles":["tesoreria"],"plantas":[%d]}`, planta),
	} {
		llamada("PUT", rutaOperador, invalida, admin, 400)
	}
	llamada("PUT", rutaOperador, fmt.Sprintf(`{"perfiles":["operador_chancadora"],"plantas":[%d]}`, plantaInactiva), admin, 409)
	comprobarPerfiles(llamada("GET", rutaOperador, "", admin, 200), []string{"operador_chancadora"}, []int64{planta}, false, true)
	cambioOperador := fmt.Sprintf(`{"perfiles":["operador_chancadora","mop"],"plantas":[%d,%d]}`, segundaPlanta, planta)
	perfilesOperador := []string{"mop", "operador_chancadora"}
	plantasOperador := []int64{planta, segundaPlanta}
	comprobarPerfiles(llamada("PUT", rutaOperador, cambioOperador, admin, 200), perfilesOperador, plantasOperador, false, true)
	comprobarPerfiles(llamada("GET", rutaOperador, "", admin, 200), perfilesOperador, plantasOperador, false, true)
	llamada("GET", "/api/auth/session", "", operador, 401)
	operador = iniciar("planta@example.test", clave)
	comprobarPerfiles(llamada("PUT", rutaOperador, cambioOperador, admin, 200), perfilesOperador, plantasOperador, false, true)
	llamada("GET", "/api/auth/session", "", operador, 200)

	listado := llamada("GET", "/api/flujo/usuarios", "", admin, 200)
	var usuarios struct {
		Filas []struct{ Correo, Perfiles, Plantas string }
	}
	if err := json.Unmarshal(listado.Body.Bytes(), &usuarios); err != nil {
		t.Fatal(err)
	}
	// Los nombres visibles de los perfiles vienen de la tabla roles (la migración del perfil Estadísticas los cambia).
	var nombreMop, nombreOperador string
	if err := db.QueryRow("SELECT (SELECT nombre FROM roles WHERE codigo='mop'),(SELECT nombre FROM roles WHERE codigo='operador_chancadora')").Scan(&nombreMop, &nombreOperador); err != nil {
		t.Fatal(err)
	}
	esperados := []string{nombreMop, nombreOperador}
	slices.Sort(esperados)
	encontrado := false
	for _, usuario := range usuarios.Filas {
		if usuario.Correo == "planta@example.test" {
			perfiles := strings.Split(usuario.Perfiles, " | ")
			plantas := strings.Split(usuario.Plantas, " | ")
			slices.Sort(perfiles)
			slices.Sort(plantas)
			encontrado = slices.Equal(perfiles, esperados) &&
				slices.Equal(plantas, []string{"Planta QA", "Segunda planta QA"})
			break
		}
	}
	if !encontrado {
		t.Fatal("El listado no presenta los perfiles y las plantas del operador")
	}
	var auditorias int
	if err := db.QueryRow("SELECT COUNT(*) FROM auditoria_aridos WHERE entidad='usuario' AND entidad_id=? AND accion='actualizar_perfiles'", idCuenta("planta@example.test")).Scan(&auditorias); err != nil || auditorias != 1 {
		t.Fatalf("Cambios de perfil auditados: %d (%v)", auditorias, err)
	}

	const soloCliente = `{"perfiles":["cliente"],"plantas":[]}`
	rutaVecino := rutaCuenta(nuevoCorreo)
	comprobarPerfiles(llamada("GET", rutaVecino, "", admin, 200), []string{"cliente"}, nil, true, true)
	duplicada := llamada("POST", "/api/flujo/usuario", fmt.Sprintf(`{"nombre":"Cliente duplicado","correo":%q,"clave":%q,"rol":"administrador"}`, nuevoCorreo, clave), bootstrap, 409)
	var resDuplicada struct {
		Error struct {
			Codigo   string
			Detalles struct{ ID int64 }
		}
	}
	if err := json.Unmarshal(duplicada.Body.Bytes(), &resDuplicada); err != nil || resDuplicada.Error.Codigo != "correo_existente" || resDuplicada.Error.Detalles.ID != idCuenta(nuevoCorreo) {
		t.Fatalf("El correo existente no identifica la cuenta a editar: %s (%v)", duplicada.Body.String(), err)
	}
	llamada("POST", "/api/flujo/rol", fmt.Sprintf(`{"id":%d,"rol":"mop"}`, idCuenta(nuevoCorreo)), admin, 409)
	const clienteAdmin = `{"perfiles":["cliente","administrador"],"plantas":[]}`
	llamada("PUT", rutaVecino, clienteAdmin, bootstrap, 409)
	llamada("GET", "/api/auth/session", "", vecino, 200)
	confirmado := `{"perfiles":["cliente","administrador"],"plantas":[],"confirmar_cambio_cliente":true}`
	comprobarPerfiles(llamada("PUT", rutaVecino, confirmado, bootstrap, 200), []string{"administrador", "cliente"}, nil, true, true)
	llamada("GET", "/api/auth/session", "", vecino, 401)
	mixto := iniciar(nuevoCorreo, clave)
	llamada("GET", "/api/flujo/usuarios", "", mixto, 200)
	llamada("GET", "/api/portal/flujo/pedidos", "", nil, 401)
	llamada("GET", "/api/portal/flujo/pedidos", "", admin, 403)
	llamada("GET", "/api/portal/flujo/usuarios", "", mixto, 404)
	if pedidosPortal := llamada("GET", "/api/portal/flujo/pedidos", "", mixto, 200); !strings.Contains(pedidosPortal.Body.String(), "Otro cliente de pruebas") || strings.Contains(pedidosPortal.Body.String(), "Cliente de ventanilla QA") {
		t.Fatalf("El portal mixto debe mostrar los pedidos propios: %s", pedidosPortal.Body.String())
	}
	if detalleAjeno := llamada("GET", fmt.Sprintf("/api/portal/flujo/pedido-lineas/%d", pedidoVentanilla), "", mixto, 200); !strings.Contains(detalleAjeno.Body.String(), `"filas":[]`) {
		t.Fatalf("El portal mixto expone un pedido ajeno: %s", detalleAjeno.Body.String())
	}
	llamada("POST", "/api/portal/flujo/pedido", fmt.Sprintf(`{"cliente":%d,"lineas":[{"material":%d,"cantidad":1}]}`, ventanilla, material), mixto, 403)
	llamada("POST", "/api/portal/flujo/confirmar-pago", `{}`, mixto, 404)
	comprobarPerfiles(llamada("PUT", rutaVecino, soloCliente, bootstrap, 200), []string{"cliente"}, nil, true, true)
	llamada("GET", "/api/auth/session", "", mixto, 401)

	const claveNueva = "Otra clave exclusiva QA!"
	rutaClave := fmt.Sprintf("/api/flujo/usuarios/%d/clave", idCuenta("planta@example.test"))
	cuerpoClave := func(clave string) string { return fmt.Sprintf(`{"clave":%q}`, clave) }
	llamada("PUT", rutaClave, cuerpoClave(claveNueva), nil, 401)
	llamada("PUT", rutaClave, cuerpoClave(claveNueva), operador, 403)
	llamada("PUT", "/api/flujo/usuarios/9223372036854775807/clave", cuerpoClave(claveNueva), admin, 404)
	llamada("PUT", rutaClave, cuerpoClave("corta"), admin, 400)
	llamada("PUT", rutaClave, cuerpoClave(strings.Repeat("a", 257)), admin, 400)
	llamada("GET", "/api/auth/session", "", operador, 200)
	if respuesta := llamada("PUT", rutaClave, cuerpoClave(claveNueva), bootstrap, 204); respuesta.Body.Len() != 0 {
		t.Fatal("El cambio de contraseña devolvió contenido")
	}
	llamada("GET", "/api/auth/session", "", operador, 401)
	llamada("POST", "/api/auth/login", fmt.Sprintf(`{"usuario":"planta@example.test","contrasena":%q}`, clave), nil, 401)
	operador = iniciar("planta@example.test", claveNueva)
	llamada("GET", "/api/auth/session", "", operador, 200)
	comprobarPerfiles(llamada("GET", rutaOperador, "", admin, 200), perfilesOperador, plantasOperador, false, true)
	var detalleClave sql.NullString
	var actorClave sql.NullInt64
	var origenClave string
	if err := db.QueryRow("SELECT detalle,usuario_id,origen FROM auditoria_aridos WHERE entidad='usuario' AND entidad_id=? AND accion='cambiar_clave'", idCuenta("planta@example.test")).Scan(&detalleClave, &actorClave, &origenClave); err != nil {
		t.Fatalf("El cambio de contraseña no quedó auditado: %v", err)
	}
	if detalleClave.Valid || !actorClave.Valid || actorClave.Int64 != idAdministradorConfigurado || origenClave != "usuario" {
		t.Fatal("El cambio debe identificar al administrador configurado y excluir los datos de la contraseña")
	}

	operadorConCliente := fmt.Sprintf(`{"perfiles":["cliente","operador_chancadora","mop"],"plantas":[%d,%d]}`, planta, segundaPlanta)
	perfilesMixtos := []string{"cliente", "mop", "operador_chancadora"}
	comprobarPerfiles(llamada("PUT", rutaOperador, operadorConCliente, bootstrap, 200), perfilesMixtos, plantasOperador, true, true)
	comprobarPerfiles(llamada("PUT", rutaOperador, cambioOperador, admin, 200), perfilesOperador, plantasOperador, true, true)
	comprobarPerfiles(llamada("PUT", rutaOperador, operadorConCliente, admin, 200), perfilesMixtos, plantasOperador, true, true)
	var fichas int
	if err := db.QueryRow("SELECT COUNT(*) FROM usuarios_solicitantes WHERE usuario_id=?", idCuenta("planta@example.test")).Scan(&fichas); err != nil || fichas != 1 {
		t.Fatalf("El perfil Cliente debe vincular una sola ficha: %d (%v)", fichas, err)
	}

	const rutaSolicitudes = "/api/solicitudes"
	const filtrosPagina = "anio=2046&buscar=PAGINA-QA"
	paginaSinEntrega := semilla(fmt.Sprintf(`INSERT INTO solicitudes
		(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra,observaciones)
		VALUES('cim','PAGINA-QA-1',2046,%d,'2046-05-02','Observación solo del listado original')`, otro))
	paginaAnulada := semilla(fmt.Sprintf(`INSERT INTO solicitudes
		(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra,estado)
		VALUES('cim','PAGINA-QA-2',2046,%d,'2046-05-02','anulada')`, otro))
	paginaSobre := semilla(fmt.Sprintf(`INSERT INTO solicitudes
		(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra)
		VALUES('cim','PAGINA-QA-3',2046,%d,'2046-05-01')`, otro))
	lineaPagina := semilla(fmt.Sprintf(`INSERT INTO solicitudes_materiales
		(solicitud_id,material_id,cantidad_comprada) VALUES(%d,%d,12)`, paginaSobre, material))
	entregaPagina := semilla(fmt.Sprintf(`INSERT INTO entregas
		(solicitud_id,fecha_entrega) VALUES(%d,'2046-05-02')`, paginaSobre))
	semilla(fmt.Sprintf(`INSERT INTO entregas_materiales
		(entrega_id,solicitud_material_id,cantidad_entregada) VALUES(%d,%d,15)`, entregaPagina, lineaPagina))

	original := llamada("GET", rutaSolicitudes+"?"+filtrosPagina, "", admin, 200)
	var sinPaginar []ResumenSolicitud
	if err := json.Unmarshal(original.Body.Bytes(), &sinPaginar); err != nil || len(sinPaginar) != 3 ||
		sinPaginar[1].Observaciones == nil || sinPaginar[0].ID != paginaAnulada || sinPaginar[1].ID != paginaSinEntrega {
		t.Fatalf("El listado original cambió su forma u orden: %s (%v)", original.Body.String(), err)
	}
	comprobarPagina := func(query string, numero, tamano, total int, esperados ...int64) []ResumenSolicitud {
		t.Helper()
		recibida := llamada("GET", rutaSolicitudes+"?"+query, "", mop, 200)
		var pagina struct {
			Items                    []ResumenSolicitud
			Total, Pagina, PorPagina int
		}
		if err := json.Unmarshal(recibida.Body.Bytes(), &pagina); err != nil || pagina.Pagina != numero ||
			pagina.PorPagina != tamano || pagina.Total != total || pagina.Items == nil || len(pagina.Items) != len(esperados) {
			t.Fatalf("Página inválida: %s (%v)", recibida.Body.String(), err)
		}
		for i, id := range esperados {
			if pagina.Items[i].ID != id {
				t.Fatalf("Orden incorrecto en página %d: %s", numero, recibida.Body.String())
			}
		}
		if strings.Contains(recibida.Body.String(), `"observaciones":`) {
			t.Fatalf("La página debe entregar solo campos usados por la tabla: %s", recibida.Body.String())
		}
		return pagina.Items
	}
	comprobarPagina(filtrosPagina+"&porPagina=1", 1, 1, 3, paginaAnulada)
	comprobarPagina(filtrosPagina+"&porPagina=1&pagina=2", 2, 1, 3, paginaSinEntrega)
	comprobarPagina(filtrosPagina+"&porPagina=2&pagina=3", 3, 2, 3)
	comprobarPagina(filtrosPagina+"&pagina=1", 1, 25, 3, paginaAnulada, paginaSinEntrega, paginaSobre)
	filtradas := comprobarPagina(filtrosPagina+"&pagina=1&porPagina=1&estado=sobreentrega", 1, 1, 1, paginaSobre)
	if filtradas[0].EstadoCumplimiento != "sobreentrega" || filtradas[0].CantidadTotalEntregada != 15 || filtradas[0].PorcentajeEntregado != 125 {
		t.Fatalf("El listado paginado cambió el cálculo de la entrega: %+v", filtradas[0])
	}
	comprobarPagina(fmt.Sprintf("%s&pagina=1&solicitanteId=%d", filtrosPagina, solicitante), 1, 25, 0)
	llamada("GET", rutaSolicitudes+"?pagina=0", "", mop, 400)
	llamada("GET", rutaSolicitudes+"?porPagina=101", "", mop, 400)
	llamada("GET", rutaSolicitudes+"?pagina=1", "", cliente, 403)
	llamada("GET", rutaSolicitudes+"/solicitantes", "", cliente, 403)
	listaSolicitantes := llamada("GET", rutaSolicitudes+"/solicitantes", "", mop, 200)
	if !strings.Contains(listaSolicitantes.Body.String(), "Otro cliente de pruebas") ||
		strings.Contains(listaSolicitantes.Body.String(), "Ficha inactiva QA") ||
		strings.Contains(listaSolicitantes.Body.String(), "creadoEn") {
		t.Fatalf("El selector devolvió registros o campos incorrectos: %s", listaSolicitantes.Body.String())
	}

	var precioVigente int64
	if err := db.QueryRow("SELECT precio_unitario_actual_clp FROM materiales WHERE id=?", material).Scan(&precioVigente); err != nil {
		t.Fatal(err)
	}
	rutaPrecio := fmt.Sprintf("/api/flujo/precios-aridos/%d", material)
	cambioPrecio := fmt.Sprintf(`{"precio":%d,"precioAnterior":%d,"motivo":"Tarifa anual QA"}`, precioVigente+1500, precioVigente)
	llamada("PUT", rutaPrecio, cambioPrecio, cliente, 403)
	llamada("GET", "/api/flujo/precios-aridos", "", mop, 200)
	llamada("PUT", rutaPrecio, cambioPrecio, mop, 403)
	llamada("PUT", rutaPrecio, cambioPrecio, bootstrap, 200)
	llamada("PUT", rutaPrecio, cambioPrecio, bootstrap, 409)
	var historia struct{ Filas []cambioPrecioArido }
	llamada("GET", rutaPrecio+"/historial", "", mop, 403)
	respuestaPrecio := llamada("GET", rutaPrecio+"/historial", "", bootstrap, 200)
	if err := json.Unmarshal(respuestaPrecio.Body.Bytes(), &historia); err != nil || len(historia.Filas) != 1 ||
		historia.Filas[0].Anterior == nil || *historia.Filas[0].Anterior != precioVigente ||
		historia.Filas[0].Nuevo == nil || *historia.Filas[0].Nuevo != precioVigente+1500 || historia.Filas[0].Motivo != "Tarifa anual QA" ||
		historia.Filas[0].RegistradoPor != "admin-qa" || historia.Filas[0].RegistradoEn.IsZero() {
		t.Fatalf("La tarifa no quedó trazable: %s (%v)", respuestaPrecio.Body.String(), err)
	}
	llamada("GET", "/api/flujo/auditoria", "", mop, 403)
	auditoria := llamada("GET", "/api/flujo/auditoria", "", bootstrap, 200)
	if !strings.Contains(auditoria.Body.String(), `"responsable":"admin-qa"`) ||
		!strings.Contains(auditoria.Body.String(), `"accion":"precio-actualizado"`) ||
		strings.Contains(auditoria.Body.String(), "clave_hash") || strings.Contains(auditoria.Body.String(), "Tarifa anual QA") {
		t.Fatalf("Error en la vista de auditoría: %s", auditoria.Body.String())
	}
}
