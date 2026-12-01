package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestNormalizarRutVentaPresencial(t *testing.T) {
	for _, prueba := range []struct {
		nombre, rut, esperado, errorEsperado string
	}{
		{nombre: "formato aceptado", rut: "123456785", esperado: "12345678-5"},
		{nombre: "menos de 9 dígitos", rut: "12345678", errorEsperado: "9 dígitos"},
		{nombre: "más de 9 dígitos", rut: "0123456785", errorEsperado: "9 dígitos"},
		{nombre: "letra", rut: "12345678K", errorEsperado: "9 dígitos"},
		{nombre: "puntos y guion", rut: "12.345.678-5", errorEsperado: "9 dígitos"},
		{nombre: "verificador erróneo", rut: "123456784", errorEsperado: "RUT válido"},
	} {
		t.Run(prueba.nombre, func(t *testing.T) {
			e := entradaVentaPresencial{
				entradaCompraDirecta: entradaCompraDirecta{
					RUT: prueba.rut, Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a6", Total: 400,
					Lineas: []lineaCompraDirecta{{Material: 1, Cantidad: 2}},
				},
				Nombre: "Vecina", Apellido: "De ensayo", Celular: "+56 9 9999 9999", Correo: "vecina@example.test", Medio: medioTarjetaVenta,
			}
			err := normalizarVentaPresencial(&e)
			if prueba.errorEsperado != "" {
				if err == nil || !strings.Contains(err.Error(), prueba.errorEsperado) {
					t.Fatalf("error esperado %q, recibido %v", prueba.errorEsperado, err)
				}
				return
			}
			if err != nil || e.RUT != prueba.esperado {
				t.Fatalf("RUT normalizado %q, error %v", e.RUT, err)
			}
		})
	}
}

func TestVentaPresencialMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_VENTA_PRESENCIAL")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Skip("Requiere MySQL aislado con la migración de venta presencial")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := t.Context()
	semilla, err := folioFlujo("VQA")
	if err != nil {
		t.Fatal(err)
	}
	crear := func(q string, args ...any) int64 {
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
	correoFunc := strings.ToLower(semilla) + "@example.test"
	const correoVecina = "vecina@example.test"
	const fecha = "2026-10-27"
	funcionario := perfil{ID: crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", correoFunc, "Personal MOP", "qa"), Roles: []string{"mop"}}
	tesorero := perfil{ID: crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", "teso-"+correoFunc, "Tesorería", "qa"), Roles: []string{"tesoreria"}}
	planta := crear("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", semilla, "Planta de prueba")
	material := crear("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',200)", strings.ToLower(semilla), "Arena de prueba")
	crear("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,10)", planta, material)
	cuenta := crear(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa,admite_flow)
		VALUES(?,'Pruebas','Ficticio','corriente','0',1,1)`, semilla)
	s := &Servidor{db: db, pagoSimulado: true, origenPermitido: "https://aridos.example.test"}
	e := entradaVentaPresencial{
		entradaCompraDirecta: entradaCompraDirecta{RUT: "123456785", Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a6", Total: 400, Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2}}},
		Nombre:               "Vecina", Apellido: "De ensayo", Celular: "+56 9 9999 9999", Correo: correoVecina,
		Medio: medioTransferenciaVenta, Cuenta: cuenta, Referencia: "ABONO-" + semilla, Fecha: fecha,
	}
	registrar := func(e entradaVentaPresencial) (resultadoVentaPresencial, error) {
		t.Helper()
		if err := normalizarVentaPresencial(&e); err != nil {
			return resultadoVentaPresencial{}, err
		}
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		resultado, err := s.registrarVentaPresencial(ctx, tx, funcionario, e, nil)
		if err == nil {
			err = tx.Commit()
		}
		return resultado, err
	}
	transferencia, err := registrar(e)
	if err != nil || transferencia.Estado != "en_revision" || transferencia.Token != "" || transferencia.PagoID <= 0 || transferencia.Simulado {
		t.Fatalf("transferencia antes de Tesorería: %+v (%v)", transferencia, err)
	}
	buscarVenta := func(busqueda string) filaVentaMOP {
		t.Helper()
		filas, err := s.ventasMOP(ctx, busqueda, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, fila := range filas {
			if fila.Folio == transferencia.Folio {
				return fila
			}
		}
		t.Fatalf("la búsqueda de %q no encontró la transferencia", busqueda)
		return filaVentaMOP{}
	}
	for _, termino := range []string{"", transferencia.Folio, "12.345.678-5", "vecina", "DE ENSAYO", correoVecina, "999999999"} {
		fila := buscarVenta(termino)
		if !fila.Presencial || fila.Cliente != "Vecina De ensayo" || fila.Estado != "en_revision" || fila.Token != nil || fila.PagadoEn.IsZero() || fila.MontoClp != 400 {
			t.Fatalf("venta pendiente en el listado: %+v", fila)
		}
	}
	filas, err := s.ventasMOP(ctx, "vecina%example.test", true)
	if err != nil || len(filas) != 0 {
		t.Fatalf("el buscador debe tratar el porcentaje como literal: %+v (%v)", filas, err)
	}
	pendienteJSON, err := json.Marshal(buscarVenta(transferencia.Folio))
	if err != nil || strings.Contains(string(pendienteJSON), correoVecina) || strings.Contains(string(pendienteJSON), e.Celular) ||
		strings.Contains(string(pendienteJSON), `"rut"`) || strings.Contains(string(pendienteJSON), `"token"`) {
		t.Fatalf("el listado pendiente expone datos reservados: %s (%v)", pendienteJSON, err)
	}
	if reintento, err := registrar(e); err != nil || reintento != transferencia {
		t.Fatalf("reintento de transferencia: %+v (%v)", reintento, err)
	}
	modificada := e
	modificada.Correo = "otra-persona@example.test"
	if _, err := registrar(modificada); err == nil {
		t.Fatal("se aceptaron datos distintos con la misma operación")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = s.confirmarPagoFlujo(ctx, tx, tesorero, entradaFlujo{ID: transferencia.PagoID, Monto: 400, Fecha: fecha, Referencia: e.Referencia}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	confirmada, err := leerVentaPresencial(ctx, db, "o.folio", transferencia.Folio, false)
	if err != nil || confirmada.Estado != "confirmado" || !tokenValidoRetiroQR(confirmada.Token) || confirmada.Medio != medioTransferenciaVenta {
		t.Fatalf("transferencia confirmada: %+v (%v)", confirmada, err)
	}
	for _, termino := range []string{confirmada.Token, "https://aridos.example.test/retiro/" + confirmada.Token} {
		if fila := buscarVenta(termino); fila.Estado != "pendiente_validacion" || fila.Token == nil || *fila.Token != confirmada.Token {
			t.Fatalf("la búsqueda debe abrir la compra lista para emitir: %+v", fila)
		}
	}
	if err := s.emitirComprobanteRetiroQR(ctx, funcionario, confirmada.Token, entradaRetiroQR{
		RUT: e.RUT, Planta: planta, IdentidadVerificada: true,
	}); err != nil {
		t.Fatal(err)
	}
	operador := perfil{ID: crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)",
		"planta-"+correoFunc, "Operador de prueba", "qa"), Roles: []string{"operador_chancadora"}}
	crear("INSERT INTO usuarios_plantas(usuario_id,planta_id) VALUES(?,?)", operador.ID, planta)
	ficha, err := s.cargarFichaRetiroQR(ctx, confirmada.Token, operador)
	if err != nil || ficha.Comprobante == nil || ficha.Estado != "autorizado" || !ficha.PuedeEntregar {
		t.Fatalf("retiro por transferencia no autorizado para entregar (%v)", err)
	}
	if fila := buscarVenta(ficha.Comprobante.Folio); fila.Estado != "autorizado" || fila.Planta == nil || *fila.Planta != "Planta de prueba" {
		t.Fatalf("la venta presencial debe aparecer por folio del comprobante: %+v", fila)
	}
	chofer := crear("INSERT INTO choferes(nombre) VALUES('Chofer de prueba')")
	vehiculo := crear("INSERT INTO vehiculos(patente) VALUES(?)", semilla[len(semilla)-6:])
	if err := s.registrarEntregaRetiroQR(ctx, operador, confirmada.Token, entradaEntregaRetiroQR{
		RUT: e.RUT, IdentidadVerificada: true, FolioComprobante: ficha.Comprobante.Folio,
		Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a9", Fecha: fecha, Chofer: chofer, Vehiculo: vehiculo,
		Lineas: []lineaFlujo{{Material: material, Cantidad: 2}},
	}); err != nil {
		t.Fatal(err)
	}
	var fisico, reservado float64
	if err := db.QueryRowContext(ctx, `SELECT fisico_m3,reservado_m3 FROM inventario_aridos
		WHERE planta_id=? AND material_id=?`, planta, material).Scan(&fisico, &reservado); err != nil || fisico != 8 || reservado != 0 {
		t.Fatalf("stock después de entregar: físico %g, reservado %g (%v)", fisico, reservado, err)
	}
	if fila := buscarVenta(confirmada.Folio); fila.Estado != "cerrado" || fila.Token == nil {
		t.Fatalf("listado de venta completada: %+v", fila)
	}
	tarjeta := e
	tarjeta.Medio = medioTarjetaVenta
	tarjeta.Apellido = "Corregido"
	tarjeta.Operacion = "a69c2401-bc77-4882-b07d-c96e977bb1a7"
	simulada, err := registrar(tarjeta)
	if err != nil || !simulada.Simulado || simulada.Estado != "confirmado" || !tokenValidoRetiroQR(simulada.Token) {
		t.Fatalf("tarjeta simulada: %+v (%v)", simulada, err)
	}
	if ficha, err := s.cargarFichaRetiroQR(ctx, simulada.Token, funcionario); err != nil || ficha.Cliente != "Vecina Corregido" {
		t.Fatalf("el retiro debe mostrar el nombre de la venta (%v)", err)
	}
	for _, venta := range []resultadoVentaPresencial{confirmada, simulada} {
		var enCola bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM correos_compra_aridos WHERE orden_id=?)`, venta.OrdenID).Scan(&enCola); err != nil || !enCola {
			t.Fatalf("la venta %d debe tener correo en cola (%v)", venta.OrdenID, err)
		}
		_, _, comprador, vigente, err := s.leerReciboCorreoCompra(ctx, venta.OrdenID, venta.Simulado)
		if err != nil || !vigente || comprador != correoVecina {
			t.Fatalf("debe notificar el correo indicado en la venta (%v)", err)
		}
	}
	var fichas int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT p.solicitante_id) FROM compras_directas_aridos d
		JOIN ordenes_pago_aridos o ON o.id=d.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
		JOIN pedidos_aridos p ON p.id=c.pedido_id WHERE d.usuario_id=?`, funcionario.ID).Scan(&fichas); err != nil || fichas != 1 {
		t.Fatalf("debe reutilizarse la ficha presencial por RUT (%d, %v)", fichas, err)
	}
	// La pasarela ficticia comprueba su contrato sin enviar cobros o correos externos.
	t.Setenv("APP_ENV", "development")
	t.Setenv("FLOW_AMBIENTE", "sandbox")
	t.Setenv("FLOW_API_KEY", "simulacion-local")
	t.Setenv("FLOW_SECRET_KEY", "simulacion-local")
	t.Setenv("ARIDOS_SMTP_HOST", "smtp.example.test")
	t.Setenv("ARIDOS_SMTP_USUARIO", "remitente@example.test")
	t.Setenv("ARIDOS_SMTP_CLAVE", "simulacion-local")
	t.Setenv("ARIDOS_SMTP_REMITENTE", "remitente@example.test")
	t.Setenv("ARIDOS_CORREOS_COPIA", "")
	t.Setenv("ARIDOS_CUENTA_FLOW", semilla)
	s.pagoSimulado = false
	tarjeta.Operacion = "a69c2401-bc77-4882-b07d-c96e977bb1a8"
	real, err := registrar(tarjeta)
	if err != nil || real.Estado != "pendiente" || real.Token != "" || real.Simulado {
		t.Fatalf("tarjeta antes de la pasarela: %+v (%v)", real, err)
	}
	iniciada, err := s.iniciarPagoCompraFlow(ctx, funcionario, real.OrdenID, func(_ context.Context, metodo, ruta string, datos url.Values) (datosFlow, error) {
		if metodo != "POST" || ruta != "payment/create" || datos.Get("email") != correoVecina || datos.Get("paymentMethod") != "42" ||
			!strings.Contains(datos.Get("urlReturn"), "venta=mop") || datos.Get("amount") != "400" {
			t.Fatal("parámetros de la tarjeta presencial incorrectos")
		}
		return datosFlow{FlowOrder: time.Now().UnixNano() % 1_000_000_000, Token: "token-de-prueba", URL: "https://sandbox.flow.cl/app/web/pay.php"}, nil
	}, false, "42")
	if err != nil || iniciada.URLPago == "" || iniciada.Estado != "pendiente" {
		t.Fatalf("inicio de tarjeta presencial: %+v (%v)", iniciada, err)
	}
}
