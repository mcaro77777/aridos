package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestPagoSimuladoCompartidoMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_COMPARTIDO")
	cfg, err := mysql.ParseDSN(dsn)
	if dsn == "" || err != nil || cfg.DBName != "gestion_aridos" {
		t.Skip("Requiere una base desechable gestion_aridos con la migración de pago simulado compartido")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	s := &Servidor{db: db, compraDirecta: true, logger: slog.Default(), pagoSimulado: true}
	if !s.esquemaCompraDirectaListo(ctx, true) {
		t.Fatal("falta la migración de pago simulado compartido")
	}
	identificador, err := folioFlujo("QA")
	if err != nil {
		t.Fatal(err)
	}
	crear := func(q string, args ...any) int64 {
		t.Helper()
		r, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	planta := crear("INSERT INTO plantas(codigo,nombre) VALUES(?,'Planta QA')", identificador)
	material := crear("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp,activo) VALUES(?,'Material QA','m3',900,1)", identificador)
	crear("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,10)", planta, material)
	var actor perfil
	httpCall := func(metodo, ruta string, handler http.HandlerFunc, e any) *httptest.ResponseRecorder {
		t.Helper()
		cuerpo, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(metodo, ruta, bytes.NewReader(cuerpo))
		r = r.WithContext(context.WithValue(ctx, clavePerfil, actor))
		w := httptest.NewRecorder()
		handler(w, r)
		return w
	}
	correo := strings.ToLower(identificador) + "@example.test"
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "1")
	t.Setenv("ARIDOS_REGISTRO_MODO", altaDirecta)
	registro := solicitudRegistroPublico{Nombre: "Comprador QA", Correo: correo, Contrasena: "Clave temporal QA"}
	if w := httpCall(http.MethodPost, "/api/auth/registro", s.solicitarRegistroPublico, registro); w.Code != http.StatusCreated {
		t.Fatalf("no se pudo registrar la cuenta cliente de prueba: %d %s", w.Code, w.Body)
	}
	var comprador int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM usuarios WHERE correo=?", correo).Scan(&comprador); err != nil {
		t.Fatal(err)
	}
	configuracion := func(servidor *Servidor) estadoPagoPortal {
		t.Helper()
		w := httpCall(http.MethodGet, "/api/portal/flujo/configuracion-pago", servidor.configuracionPago, nil)
		var estado estadoPagoPortal
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &estado) != nil {
			t.Fatalf("respuesta de configuración inesperada: %d %s", w.Code, w.Body)
		}
		return estado
	}
	compra := entradaCompraDirecta{
		RUT: "11111111-1", Operacion: "90114387-a029-4f74-95c1-d2924f9d5bde", Total: 1800,
		Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2}},
	}
	otro := crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,'prueba')", "funcionario-"+correo, "Funcionario QA")
	crear("INSERT INTO usuarios_roles(usuario_id,rol_codigo) VALUES(?,'mop')", otro)
	actor = perfil{ID: otro, Roles: []string{"mop"}}
	if estado := configuracion(s); !estado.PagoSimulado || estado.ModoPruebas || estado.PagoHabilitado || estado.Motivo == "" {
		t.Fatalf("una cuenta sin perfil cliente no debe poder simular: %+v", estado)
	}
	if w := httpCall(http.MethodPost, "/api/portal/flujo/comprar", s.comprarDirecto, compra); w.Code != http.StatusForbidden {
		t.Fatalf("compra sin perfil cliente: %d %s", w.Code, w.Body)
	}
	actor = perfil{ID: comprador, Roles: []string{"cliente"}}
	if estado := configuracion(s); !estado.PagoSimulado || estado.ModoPruebas || !estado.PagoHabilitado || estado.Motivo != "" {
		t.Fatalf("la cuenta recién registrada debe poder simular: %+v", estado)
	}
	if w := httpCall(http.MethodPost, "/api/portal/flujo/simular-pago", s.simularPago, nil); w.Code != http.StatusNotFound {
		t.Fatalf("la ruta legado debe seguir reservada al esquema dedicado: %d %s", w.Code, w.Body)
	}
	if w := httpCall(http.MethodPost, "/api/portal/flujo/flow/1", s.iniciarFlow, nil); w.Code != http.StatusConflict {
		t.Fatalf("no debe iniciarse un cobro Flow con tarjeta de prueba activa: %d %s", w.Code, w.Body)
	}
	// Modela una compra directa real emitida antes de activar la simulación.
	codigoCuentaReal := identificador + "-FLOW"
	crear(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,admite_flow,activa)
		VALUES(?,'Cuenta QA','Banco QA','Corriente','123',1,1)`, codigoCuentaReal)
	t.Setenv("ARIDOS_CUENTA_FLOW", codigoCuentaReal)
	real := &Servidor{db: db, compraDirecta: true, logger: slog.Default()}
	t.Setenv("FLOW_API_KEY", "")
	t.Setenv("FLOW_SECRET_KEY", "")
	if estado := configuracion(real); estado.PagoSimulado || estado.PagoHabilitado {
		t.Fatalf("desactivar el simulador debe cerrar los pagos simulados nuevos: %+v", estado)
	}
	if w := httpCall(http.MethodPost, "/api/portal/flujo/comprar", real.comprarDirecto, compra); w.Code != http.StatusConflict {
		t.Fatalf("se inició un pago con el simulador apagado y sin Flow: %d %s", w.Code, w.Body)
	}
	compraReal := compra
	compraReal.Operacion = "1efc442e-5fba-4292-96d8-a5174374f420"
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	pendienteReal, err := real.registrarCompraDirecta(ctx, tx, actor, compraReal)
	if err != nil || pendienteReal.Estado != "pendiente" {
		t.Fatalf("no se pudo preparar el reintento real: %+v %v", pendienteReal, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if w := httpCall(http.MethodPost, "/api/portal/flujo/comprar", s.comprarDirecto, compraReal); w.Code != http.StatusConflict {
		t.Fatalf("una orden real pendiente no debe pagarse con la tarjeta de prueba: %d %s", w.Code, w.Body)
	}

	w := httpCall(http.MethodPost, "/api/portal/flujo/comprar", s.comprarDirecto, compra)
	var salida struct{ Resultado resultadoCompraDirecta }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &salida) != nil || !salida.Resultado.Simulado || !tokenValidoRetiroQR(salida.Resultado.Token) {
		t.Fatalf("la compra debe confirmarse y generar un QR: %d %s", w.Code, w.Body)
	}
	var cuenta, canal string
	err = db.QueryRowContext(ctx, `SELECT p.canal,c.codigo FROM pagos_aridos p JOIN cuentas_recaudadoras c ON c.id=p.cuenta_recaudadora_id
		WHERE p.id=?`, salida.Resultado.PagoID).Scan(&canal, &cuenta)
	if err != nil || canal != "simulado" || cuenta != codigoCuentaCompraPrueba {
		t.Fatalf("el pago debe estar marcado y usar la cuenta de prueba: %s/%s (%v)", cuenta, canal, err)
	}
	if _, _, err := real.reservarIntentoCompraFlow(ctx, actor, salida.Resultado.OrdenID, true, ""); err == nil || !strings.Contains(err.Error(), "pago de prueba") {
		t.Fatalf("una orden de prueba no debe convertirse en cobro real: %v", err)
	}
}
