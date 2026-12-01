package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestNormalizarRUTRetiro(t *testing.T) {
	for _, prueba := range []struct{ entrada, esperado string }{
		{"12.345.678-5", "12345678-5"},
		{"123456785", "12345678-5"},
		{" 6-k ", "6-K"},
		{"1-9", "1-9"},
		{"12.345.678-9", ""},
		{"12345678A", ""},
		{"12x345678-5", ""},
		{"00000000-0", ""},
		{"", ""},
	} {
		t.Run(prueba.entrada, func(t *testing.T) {
			actual, valido := normalizarRUTRetiro(prueba.entrada)
			if actual != prueba.esperado || valido != (prueba.esperado != "") {
				t.Fatalf("normalizar RUT: %q (%t), esperado %q", actual, valido, prueba.esperado)
			}
		})
	}
}

func TestRutaRegistroHTTPProtegeTokenRetiro(t *testing.T) {
	token := strings.Repeat("A", 43)
	for _, prueba := range []struct{ ruta, esperada string }{
		{"/retiro/" + token, "/retiro/{token}"},
		{"/api/flujo/retiro-qr/" + token, "/api/flujo/retiro-qr/{token}"},
		{"/api/flujo/retiro-qr/" + token + "/imagen", "/api/flujo/retiro-qr/{token}/imagen"},
		{"/api/flujo/retiro-qr/" + token + "/emitir", "/api/flujo/retiro-qr/{token}/emitir"},
		{"/api/flujo/retiro-qr/" + token + "/entregar", "/api/flujo/retiro-qr/{token}/entregar"},
		{"/api/flujo/retiro-qr/" + token + "/" + token, "/api/flujo/retiro-qr/{token}"},
		{"/api/flujo/retiro-qr", "/api/flujo/retiro-qr"},
		{"/api/health", "/api/health"},
	} {
		if actual := rutaRegistroHTTP(prueba.ruta); actual != prueba.esperada {
			t.Errorf("la ruta se registra como %q; se esperaba %q", actual, prueba.esperada)
		}
	}
}

func TestEmisionYEntregaQRMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_QR")
	if dsn == "" {
		t.Skip("Requiere MySQL de pruebas con la migración de retiro QR")
	}
	config, err := mysql.ParseDSN(dsn)
	if err != nil || config.DBName != "gestion_aridos_pruebas" {
		t.Fatal("Usa la base aislada gestion_aridos_pruebas")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Servidor{db: db, modoPruebas: true}
	compartido := &Servidor{db: db, pagoSimulado: true}
	operativo := &Servidor{db: db}
	ctx := context.Background()
	semilla := func(q string, args ...any) int64 {
		t.Helper()
		r, err := db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	sufijo := strconv.FormatInt(time.Now().UnixNano(), 36)
	rol := func(nombre, codigo string) perfil {
		correo := strings.ReplaceAll(strings.ToLower(nombre), " ", "-") + sufijo + "@example.test"
		id := semilla("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", correo, nombre, "sin-acceso")
		return perfil{ID: id, Roles: []string{codigo}}
	}
	mop, plantaOp := rol("MOP QR QA", "mop"), rol("Planta QR QA", "operador_chancadora")
	cliente, otro := rol("Cliente QR QA", "cliente"), rol("Otro QR QA", "cliente")
	clienteID := semilla("INSERT INTO solicitantes(nombre) VALUES('Cliente QR de pruebas')")
	semilla("INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?)", cliente.ID, clienteID, mop.ID)
	planta := semilla("INSERT INTO plantas(codigo,nombre) VALUES(?,'Planta QR de pruebas')", "p-"+sufijo)
	semilla("INSERT INTO usuarios_plantas(usuario_id,planta_id) VALUES(?,?)", plantaOp.ID, planta)
	chofer := semilla("INSERT INTO choferes(nombre) VALUES('Chofer QR de pruebas')")
	vehiculo := semilla("INSERT INTO vehiculos(patente) VALUES(?)", sufijo[len(sufijo)-6:])
	var material int64
	if err = db.QueryRow("SELECT id FROM materiales WHERE codigo='arena'").Scan(&material); err != nil {
		t.Fatal(err)
	}
	semilla("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,40)", planta, material)
	cuenta := semilla(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa)
		VALUES(?,'QA','QA','corriente','1',1)`, "c-"+sufijo)
	correoCliente := "cliente-" + sufijo + "@example.test"
	pedido := semilla("INSERT INTO pedidos_aridos(solicitante_id,origen,contacto,creado_por) VALUES(?,'portal',?,?)", clienteID, correoCliente, cliente.ID)
	cotizacion := semilla(`INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por,emitida_en)
		VALUES(?,?,'aceptada',?,UTC_TIMESTAMP(3))`, pedido, "coti-"+sufijo, mop.ID)
	semilla(`INSERT INTO cotizaciones_aridos_materiales(cotizacion_id,material_id,cantidad_m3,precio_unitario_clp)
		VALUES(?,?,12,10000)`, cotizacion, material)
	orden := semilla(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por)
		VALUES(?,?,?,120000,'QA',?)`, "venta-"+sufijo, cotizacion, cuenta, mop.ID)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	const rut = "12.345.678-5"
	pago, err := s.confirmarPagoSimulado(ctx, tx, cliente, entradaPagoSimulado{ID: orden, RUT: rut})
	if err != nil {
		t.Fatal(err)
	}
	token := pago.Token
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, conPresenciales := range []bool{true, false} {
		filas, err := s.ventasMOP(ctx, correoCliente, conPresenciales)
		if err != nil || len(filas) != 1 || filas[0].Presencial || filas[0].Folio != "venta-"+sufijo ||
			filas[0].Estado != "pendiente_validacion" || filas[0].Token == nil || *filas[0].Token != token {
			t.Fatalf("el listado del MOP debe encontrar la compra del portal por correo: %+v (%v)", filas, err)
		}
	}
	for _, p := range []perfil{otro, plantaOp} {
		if _, err = s.cargarFichaRetiroQR(ctx, token, p); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("El QR anterior a la emisión debe quedar fuera del alcance: %v", err)
		}
	}
	if f, err := compartido.cargarFichaRetiroQR(ctx, token, cliente); err != nil || f.Estado != "pendiente_validacion" || f.PuedeEmitir || !f.Simulado {
		t.Fatalf("Ficha de cliente inesperada: estado %s, permiso %t, error %v", f.Estado, f.PuedeEmitir, err)
	}
	if f, err := s.cargarFichaRetiroQR(ctx, token, mop); err != nil || !f.PuedeEmitir || f.RUT != "12345678-5" ||
		!slices.ContainsFunc(f.Plantas, func(p plantaRetiroQR) bool { return p.ID == planta }) {
		t.Fatalf("Ficha del MOP inesperada: permiso %t, plantas %d, error %v", f.PuedeEmitir, len(f.Plantas), err)
	}
	emision := entradaRetiroQR{RUT: "1-9", IdentidadVerificada: true, Planta: planta}
	if err = s.emitirComprobanteRetiroQR(ctx, mop, token, emision); err == nil {
		t.Fatal("Se emitió un comprobante con RUT distinto")
	}
	emision.RUT = rut
	for _, servidor := range []*Servidor{compartido, s} {
		if err = servidor.emitirComprobanteRetiroQR(ctx, mop, token, emision); err != nil {
			t.Fatal(err)
		}
	}
	f, err := s.cargarFichaRetiroQR(ctx, token, plantaOp)
	if err != nil || !f.PuedeEntregar || f.Comprobante == nil || len(f.Materiales) != 1 || f.Materiales[0].Pendiente != 12 {
		t.Fatalf("Ficha de planta inesperada: estado %s, permiso %t, error %v", f.Estado, f.PuedeEntregar, err)
	}
	comprobante := f.Comprobante.Folio
	datos := entradaEntregaRetiroQR{
		RUT: rut, IdentidadVerificada: true, FolioComprobante: comprobante,
		Operacion: "b80a8a14-6899-4ee7-9184-92e3224d1dff", Fecha: "2026-11-28", Chofer: chofer, Vehiculo: vehiculo,
		Lineas: []lineaFlujo{{Material: material, Cantidad: 5}}, ReferenciaContingencia: "QA hoja 1 fila 8",
	}
	if err = compartido.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err != nil {
		t.Fatal(err)
	}
	datos.Operacion = "fe233228-e028-4834-a335-382540ec3562"
	if err = s.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err != nil {
		t.Fatalf("La misma anotación de contingencia debe poder reintentarse: %v", err)
	}
	datos.Lineas[0].Cantidad = 6
	if err = s.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err == nil {
		t.Fatal("La misma referencia permitió cambiar la cantidad registrada")
	}
	f, err = s.cargarFichaRetiroQR(ctx, token, plantaOp)
	if err != nil || len(f.Materiales) != 1 || f.Materiales[0].Pendiente != 7 || f.Materiales[0].Entregado != 5 || f.Comprobante.Folio != comprobante {
		t.Fatalf("El reintento alteró el retiro: %v", err)
	}
	datos.ReferenciaContingencia = ""
	datos.Lineas[0].Cantidad = 8
	if err = s.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err == nil {
		t.Fatal("Se entregó más que el saldo autorizado")
	}
	datos.Lineas[0].Cantidad = 7
	if err = operativo.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err != nil {
		t.Fatalf("Desactivar la tarjeta simulada no debe interrumpir un retiro autorizado: %v", err)
	}
	if err = s.registrarEntregaRetiroQR(ctx, plantaOp, token, datos); err != nil {
		t.Fatalf("El reintento del despacho final debe ser idempotente: %v", err)
	}
	f, err = s.cargarFichaRetiroQR(ctx, token, plantaOp)
	if err != nil || f.Estado != "cerrado" || f.PuedeEntregar || f.Materiales[0].Pendiente != 0 {
		t.Fatalf("El retiro debería estar cerrado: estado %s, error %v", f.Estado, err)
	}
	var fisico, reservado float64
	if err = db.QueryRow("SELECT fisico_m3,reservado_m3 FROM inventario_aridos WHERE planta_id=? AND material_id=?", planta, material).
		Scan(&fisico, &reservado); err != nil || fisico != 28 || reservado != 0 {
		t.Fatalf("Saldo físico %g y reservas %g: %v", fisico, reservado, err)
	}
}
