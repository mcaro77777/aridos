package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMisComprasYRetiroFlowMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_PORTAL")
	if dsn == "" {
		t.Skip("Requiere MySQL desechable con la migración de compra directa")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	s := &Servidor{db: db}
	folio, err := folioFlujo("PORTAL")
	if err != nil {
		t.Fatal(err)
	}
	semilla := func(q string, args ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	usuario := func(tipo string) int64 {
		return semilla("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,'fixture')", strings.ToLower(folio)+"-"+tipo+"@example.test", tipo)
	}
	comprador, otro, mop := usuario("comprador"), usuario("otro"), usuario("mop")
	cliente := semilla("INSERT INTO solicitantes(nombre) VALUES('Comprador de prueba')")
	semilla("INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?),(?,?,?)",
		comprador, cliente, mop, otro, cliente, mop)
	semilla(`INSERT INTO solicitudes(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra)
		VALUES('cim',?,2020,?,'2020-03-06')`, folio+"-EXCEL", cliente)
	var material int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM materiales WHERE codigo='arena'").Scan(&material); err != nil {
		t.Fatal(err)
	}
	planta := semilla("INSERT INTO plantas(codigo,nombre) VALUES(?,'Planta de prueba portal')", folio)
	semilla("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,20)", planta, material)
	cuenta := semilla(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa)
		VALUES(?,'Ficticio','QA','corriente','1',1)`, folio)
	pedido := semilla("INSERT INTO pedidos_aridos(solicitante_id,origen,creado_por) VALUES(?,'portal',?)", cliente, comprador)
	cotizacion := semilla(`INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por,emitida_en)
		VALUES(?,?,'aceptada',?,UTC_TIMESTAMP(3))`, pedido, folio+"-C", comprador)
	semilla(`INSERT INTO cotizaciones_aridos_materiales(cotizacion_id,material_id,cantidad_m3,precio_unitario_clp)
		VALUES(?,?,4,7000)`, cotizacion, material)
	orden := semilla(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por)
		VALUES(?,?,?,28000,'Prueba',?)`, folio, cotizacion, cuenta, comprador)
	semilla(`INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,orden_id,rut)
		VALUES(?,'fbe744a7-49c0-41f1-9e23-0d147ec8acf2',UNHEX(REPEAT('00',32)),?,'11111111-1')`, comprador, orden)
	filas, err := s.comprasDelPortal(ctx, comprador, 1, true)
	if err != nil || len(filas) != 2 || filas[0].Estado != "pendiente" || filas[0].Token != nil || !filas[0].PuedePagar ||
		filas[1].Estado != "anterior" || filas[1].Fecha != "2020-03-06" || filas[1].Total != nil {
		t.Fatalf("Historial combinado y pago pendiente incorrectos: %+v (%v)", filas, err)
	}
	ajenas, err := s.comprasDelPortal(ctx, otro, 1, true)
	if err != nil || len(ajenas) != 1 || ajenas[0].OrdenID != nil {
		t.Fatalf("Un usuario vinculado a la misma ficha vio una compra directa ajena: %+v (%v)", ajenas, err)
	}
	perfilCompra := func(actor int64) string {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/portal/flujo/perfil-compra", nil)
		r = r.WithContext(context.WithValue(r.Context(), clavePerfil, perfil{ID: actor, Roles: []string{"cliente"}}))
		w := httptest.NewRecorder()
		s.perfilCompraDelPortal(w, r)
		var p struct{ Rut *string }
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusOK {
			t.Fatalf("Perfil de compra inválido: %s (%v)", w.Body.String(), err)
		}
		if p.Rut == nil {
			return ""
		}
		return *p.Rut
	}
	if perfilCompra(comprador) != "" {
		t.Fatal("El portal recuperó un RUT de una compra pendiente")
	}
	// Un pago real ya confirmado por el proveedor, representado por una fila del fixture.
	semilla(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,monto_clp,folio_cobro,orden_flow,
		estado,pagado_en,confirmado_en,creado_por) VALUES(?,?,'flow',28000,?,?,'confirmado',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),?)`,
		orden, cuenta, folio+"-P", folio+"-FLOW", comprador)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	token, err := registrarRetiroDigital(ctx, tx, orden, "11111111-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if perfilCompra(comprador) != "11111111-1" || perfilCompra(otro) != "" {
		t.Fatal("La sugerencia de RUT no mantuvo el alcance del comprador")
	}
	if _, err := s.cargarFichaRetiroQR(ctx, token, perfil{ID: otro, Roles: []string{"cliente"}}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Otro usuario accedió al QR de la compra: %v", err)
	}
	if _, err := (&Servidor{db: db, modoPruebas: true}).cargarFichaRetiroQR(ctx, token, perfil{ID: mop, Roles: []string{"mop"}}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("Una ficha real no debe aparecer en modo simulado: %v", err)
	}
	actor := perfil{ID: mop, Roles: []string{"mop"}}
	compartido := &Servidor{db: db, pagoSimulado: true}
	if err := compartido.emitirComprobanteRetiroQR(ctx, actor, token, entradaRetiroQR{Planta: planta, RUT: "11111111-1", IdentidadVerificada: true}); err != nil {
		t.Fatalf("La tarjeta simulada no debe interrumpir un retiro con pago real: %v", err)
	}
	filas, err = s.comprasDelPortal(ctx, comprador, 1, true)
	if err != nil || len(filas) != 2 || filas[0].Estado != "autorizado" || filas[0].Token == nil || *filas[0].Token != token ||
		filas[0].Simulado || filas[0].Comprobante == nil || filas[0].PuedePagar || filas[0].PendienteM3 == nil || *filas[0].PendienteM3 != 4 {
		t.Fatalf("El comprobante MOP de Flow no quedó visible en Mis compras: %+v (%v)", filas, err)
	}
}
