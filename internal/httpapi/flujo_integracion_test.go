package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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
	s, err := Nuevo(Opciones{DB: db, Sesiones: gestor, UsuarioAdministrador: "admin-qa", ClaveAdministrador: "clave-local-qa"})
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
	solicitante := semilla("INSERT INTO solicitantes(nombre) VALUES('Cliente aislado de pruebas')")
	otro := semilla("INSERT INTO solicitantes(nombre) VALUES('Otro cliente de pruebas')")
	chofer := semilla("INSERT INTO choferes(nombre) VALUES('Chofer QA')")
	vehiculo := semilla("INSERT INTO vehiculos(patente) VALUES('QA1234')")
	var material int64
	if err = db.QueryRow("SELECT id FROM materiales WHERE codigo='arena'").Scan(&material); err != nil {
		t.Fatal(err)
	}

	const clave = "Clave exclusiva QA!"
	bootstrap := iniciar("admin-qa", "clave-local-qa")
	accion(bootstrap, "usuario", fmt.Sprintf("{\"nombre\":\"Admin QA\",\"correo\":\"admin@example.test\",\"clave\":%q,\"rol\":\"administrador\"}", clave))
	admin := iniciar("admin@example.test", clave)
	planta := accion(admin, "planta", "{\"nombre\":\"Planta QA\",\"codigo\":\"QA\"}")
	cuenta := accion(admin, "cuenta", "{\"nombre\":\"Cuenta QA\",\"codigo\":\"QA\",\"tipo\":\"corriente\",\"nota\":\"Banco QA\",\"referencia\":\"12345\"}")
	crear := func(nombre, rol string, cliente, planta int64) *http.Cookie {
		correo := nombre + "@example.test"
		accion(admin, "usuario", fmt.Sprintf("{\"nombre\":%q,\"correo\":%q,\"clave\":%q,\"rol\":%q,\"cliente\":%d,\"planta\":%d}", nombre, correo, clave, rol, cliente, planta))
		return iniciar(correo, clave)
	}
	cliente := crear("cliente", "cliente", solicitante, 0)
	tercero := crear("tercero", "cliente", otro, 0)
	muni := crear("muni", "atencion_municipal", 0, 0)
	teso := crear("teso", "tesoreria", 0, 0)
	operador := crear("planta", "operador_chancadora", 0, planta)
	mop := crear("mop", "mop", 0, 0)

	accion(operador, "stock", fmt.Sprintf("{\"planta\":%d,\"tipo\":\"inicial\",\"nota\":\"Conteo QA\",\"lineas\":[{\"material\":%d,\"cantidad\":30}]}", planta, material))
	pedido := accion(cliente, "pedido", fmt.Sprintf("{\"cliente\":%d,\"lineas\":[{\"material\":%d,\"cantidad\":12}]}", solicitante, material))
	consultaOtro := llamada("GET", fmt.Sprintf("/api/flujo/pedido-lineas/%d", pedido), "", tercero, 200)
	if !strings.Contains(consultaOtro.Body.String(), "\"filas\":[]") {
		t.Fatal("Se filtró un pedido de otro cliente")
	}
	llamada("GET", "/api/solicitantes", "", cliente, 403)
	cotizacion := accion(muni, "cotizar", fmt.Sprintf("{\"id\":%d,\"hasta\":\"2099-01-01\",\"lineas\":[{\"material\":%d,\"cantidad\":12,\"precio\":10000}]}", pedido, material))
	llamada("POST", "/api/flujo/aceptar", fmt.Sprintf("{\"id\":%d}", cotizacion), tercero, 403)
	accion(cliente, "aceptar", fmt.Sprintf("{\"id\":%d}", cotizacion))
	orden := accion(muni, "orden", fmt.Sprintf("{\"id\":%d,\"cuenta\":%d}", cotizacion, cuenta))
	autorizar := fmt.Sprintf("{\"id\":%d,\"planta\":%d,\"tipo\":\"cim\",\"nombre\":\"QA-2026\"}", orden, planta)
	llamada("POST", "/api/flujo/autorizar", autorizar, teso, 409)
	pago := accion(cliente, "informar-pago", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-27\",\"monto\":120000,\"referencia\":\"Pago QA\"}", orden))
	archivo := llamada("POST", fmt.Sprintf("/api/flujo/comprobantes/%d", pago), "%PDF-1.7\n%%EOF", cliente, 201)
	var doc struct{ ID int64 }
	if err = json.Unmarshal(archivo.Body.Bytes(), &doc); err != nil || doc.ID <= 0 {
		t.Fatalf("Comprobante inválido: %s", archivo.Body.String())
	}
	llamada("GET", fmt.Sprintf("/api/flujo/archivo/%d", doc.ID), "", tercero, 404)
	llamada("GET", fmt.Sprintf("/api/flujo/archivo/%d", doc.ID), "", teso, 200)
	accion(teso, "confirmar-pago", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-27\",\"monto\":120000,\"referencia\":\"Cartola QA\"}", pago))
	retiro := accion(teso, "autorizar", autorizar)
	entrega := func(cantidad int) int64 {
		viaje := accion(operador, "coordinar", fmt.Sprintf("{\"id\":%d,\"planta\":%d,\"fecha\":\"2026-11-28\"}", retiro, planta))
		accion(operador, "despachar", fmt.Sprintf("{\"id\":%d,\"fecha\":\"2026-11-28\",\"chofer\":%d,\"vehiculo\":%d,\"lineas\":[{\"material\":%d,\"cantidad\":%d}]}", viaje, chofer, vehiculo, material, cantidad))
		return viaje
	}
	ultimo := entrega(6)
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
	abonos := llamada("GET", "/api/flujo/abonos", "", teso, 200)
	var a struct{ Filas []struct{ ID int64 } }
	if err = json.Unmarshal(abonos.Body.Bytes(), &a); err != nil || len(a.Filas) != 1 {
		t.Fatalf("Abonos inválidos: %s (%v)", abonos.Body.String(), err)
	}
	rendicion := accion(teso, "rendir", fmt.Sprintf("{\"cuenta\":%d,\"fecha\":\"2026-11-01\",\"hasta\":\"2026-11-30\",\"ids\":[%d]}", cuenta, a.Filas[0].ID))
	accion(mop, "revisar-rendicion", fmt.Sprintf("{\"id\":%d,\"tipo\":\"revisada\"}", rendicion))
	llamada("GET", "/api/flujo/rendiciones?desde=2026-11-01&formato=csv", "", mop, 200)
	llamada("GET", "/api/flujo/panel?desde=2026-11-01&hasta=2026-11-30", "", mop, 200)
}
