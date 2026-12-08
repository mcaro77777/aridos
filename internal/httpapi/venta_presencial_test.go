package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestNormalizarDatosVentaPresencial(t *testing.T) {
	for _, prueba := range []struct {
		nombre, rut, celular, rutNormalizado, celularNormalizado, errorEsperado string
	}{
		{nombre: "guion", rut: "13701161-1", celular: "56999999999", rutNormalizado: "13701161-1", celularNormalizado: "999999999"},
		{nombre: "puntos y guion", rut: "13.701.161-1", celular: "912345678", rutNormalizado: "13701161-1", celularNormalizado: "912345678"},
		{nombre: "sin separadores", rut: "137011611", celular: "+56 9 1234 5678", rutNormalizado: "13701161-1", celularNormalizado: "912345678"},
		{nombre: "verificador K", rut: "10.000.013-k", celular: "9 9999-9999", rutNormalizado: "10000013-K", celularNormalizado: "999999999"},
		{nombre: "RUT corto", rut: "1-9", celular: "322100000", rutNormalizado: "1-9", celularNormalizado: "322100000"},
		{nombre: "RUT demasiado largo", rut: "0123456785", celular: "56999999999", errorEsperado: "RUT válido"},
		{nombre: "verificador erróneo", rut: "13701161-2", celular: "56999999999", errorEsperado: "RUT válido"},
		{nombre: "celular con letras", rut: "13701161-1", celular: "569999A9999", errorEsperado: "9 dígitos"},
		{nombre: "celular corto", rut: "13701161-1", celular: "12345678", errorEsperado: "9 dígitos"},
		{nombre: "celular largo", rut: "13701161-1", celular: "9123456789", errorEsperado: "9 dígitos"},
	} {
		t.Run(prueba.nombre, func(t *testing.T) {
			e := entradaVentaPresencial{
				entradaCompraDirecta: entradaCompraDirecta{
					RUT: prueba.rut, Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a6", Total: 400,
					Lineas: []lineaCompraDirecta{{Material: 1, Cantidad: 2}},
				},
				Nombre: "Vecina", Apellido: "De ensayo", Celular: prueba.celular, Correo: "vecina@example.test", Medio: medioTarjetaVenta,
			}
			err := normalizarVentaPresencial(&e)
			if prueba.errorEsperado != "" {
				if err == nil || !strings.Contains(err.Error(), prueba.errorEsperado) {
					t.Fatalf("error esperado %q, recibido %v", prueba.errorEsperado, err)
				}
				return
			}
			if err != nil || e.RUT != prueba.rutNormalizado || e.Celular != prueba.celularNormalizado {
				t.Fatalf("RUT normalizado %q, celular %q, error %v", e.RUT, e.Celular, err)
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
	s := &Servidor{db: db, compraDirecta: true, pagoSimulado: true, origenPermitido: "https://aridos.example.test"}
	e := entradaVentaPresencial{
		entradaCompraDirecta: entradaCompraDirecta{RUT: "13.701.161-1", Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a6", Total: 400, Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2}}},
		Nombre:               "Vecina", Apellido: "De ensayo", Celular: "56999999999", Correo: correoVecina,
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
	for _, termino := range []string{"", transferencia.Folio, "13.701.161-1", "vecina", "DE ENSAYO", correoVecina, "999999999"} {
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
	fechaRetiro := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	if err := s.emitirComprobanteRetiroQR(ctx, funcionario, confirmada.Token, entradaRetiroQR{
		RUT: e.RUT, Planta: planta, FechaRetiro: fechaRetiro, IdentidadVerificada: true,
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
	if ficha.Comprobante.FechaRetiro == nil || *ficha.Comprobante.FechaRetiro != fechaRetiro {
		t.Fatalf("fecha de retiro esperada %q, comprobante %+v", fechaRetiro, ficha.Comprobante)
	}
	if fila := buscarVenta(ficha.Comprobante.Folio); fila.Estado != "autorizado" || fila.Planta == nil || *fila.Planta != "Planta de prueba" {
		t.Fatalf("la venta presencial debe aparecer por folio del comprobante: %+v", fila)
	}
	chofer := crear("INSERT INTO choferes(nombre) VALUES('Chofer de prueba')")
	vehiculo := crear("INSERT INTO vehiculos(patente) VALUES(?)", semilla[len(semilla)-6:])
	for _, actor := range []perfil{funcionario, operador} {
		for _, recurso := range []string{"choferes", "vehiculos"} {
			peticion := httptest.NewRequestWithContext(context.WithValue(ctx, clavePerfil, actor), http.MethodGet, "/api/flujo/"+recurso, nil)
			peticion.SetPathValue("recurso", recurso)
			respuesta := httptest.NewRecorder()
			s.listarFlujo(respuesta, peticion)
			// El MOP también los consulta: anota el camión y el conductor al timbrar el CIM.
			esperado := http.StatusOK
			if respuesta.Code != esperado {
				t.Fatalf("catálogo %s para %v: %d, esperado %d", recurso, actor.Roles, respuesta.Code, esperado)
			}
		}
	}
	registrarEntrega := func(actor perfil, datos entradaEntregaRetiroQR, codigo int) fichaRetiroQR {
		t.Helper()
		cuerpo, err := json.Marshal(datos)
		if err != nil {
			t.Fatal(err)
		}
		ruta := "/api/flujo/retiro-qr/" + confirmada.Token + "/entregar"
		peticion := httptest.NewRequestWithContext(context.WithValue(ctx, clavePerfil, actor), http.MethodPost, ruta, bytes.NewReader(cuerpo))
		peticion.SetPathValue("token", confirmada.Token)
		respuesta := httptest.NewRecorder()
		s.entregarRetiroQR(respuesta, peticion)
		if respuesta.Code != codigo {
			t.Fatalf("entrega de actor %d: %d en lugar de %d, %s", actor.ID, respuesta.Code, codigo, respuesta.Body.String())
		}
		var salida fichaRetiroQR
		if codigo == http.StatusOK {
			if err := json.Unmarshal(respuesta.Body.Bytes(), &salida); err != nil {
				t.Fatal(err)
			}
		}
		return salida
	}
	entradaEntrega := entradaEntregaRetiroQR{
		RUT: e.RUT, IdentidadVerificada: true, FolioComprobante: ficha.Comprobante.Folio,
		Operacion: "a69c2401-bc77-4882-b07d-c96e977bb1a9", Fecha: fecha, Chofer: chofer, Vehiculo: vehiculo,
		Lineas: []lineaFlujo{{Material: material, Cantidad: 1}},
	}
	otraPlanta := crear("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", "otra-"+semilla, "Otra planta de prueba")
	otroOperador := perfil{ID: crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", "otra-planta-"+correoFunc, "Operador de otra planta", "qa"), Roles: []string{"operador_chancadora"}}
	crear("INSERT INTO usuarios_plantas(usuario_id,planta_id) VALUES(?,?)", otroOperador.ID, otraPlanta)
	// Una cuenta de varias áreas puede consultar la venta como MOP, pero solo despachar en su planta.
	otroOperador.Roles = append(otroOperador.Roles, "mop")
	verificarCola := func(actor perfil, busqueda string, codigo int, cantidad int, pendiente float64) {
		t.Helper()
		peticion := httptest.NewRequestWithContext(context.WithValue(ctx, clavePerfil, actor), http.MethodGet,
			"/api/flujo/retiro-qr?ambito=chancadora&buscar="+busqueda, nil)
		respuesta := httptest.NewRecorder()
		s.listarRetirosQR(respuesta, peticion)
		if respuesta.Code != codigo {
			t.Fatalf("listado de entregas para %v: %d, esperado %d: %s", actor.Roles, respuesta.Code, codigo, respuesta.Body.String())
		}
		if codigo != http.StatusOK {
			return
		}
		var listado struct{ Filas []filaRetiroQR }
		if err := json.Unmarshal(respuesta.Body.Bytes(), &listado); err != nil || len(listado.Filas) != cantidad {
			t.Fatalf("listado de %v, esperadas %d filas: %+v (%v)", actor.Roles, cantidad, listado, err)
		}
		if cantidad == 1 {
			fila := listado.Filas[0]
			if fila.Token != confirmada.Token || fila.Estado != "autorizado" || fila.PendienteM3 == nil ||
				*fila.PendienteM3 != pendiente || fila.FechaRetiro == nil || *fila.FechaRetiro != fechaRetiro {
				t.Fatalf("fila de entrega inesperada: %+v", fila)
			}
		}
	}
	verificarFichaChancadora := func(actor perfil, estado int) {
		t.Helper()
		peticion := httptest.NewRequestWithContext(context.WithValue(ctx, clavePerfil, actor), http.MethodGet,
			"/api/flujo/retiro-qr/"+confirmada.Token+"?ambito=chancadora", nil)
		peticion.SetPathValue("token", confirmada.Token)
		respuesta := httptest.NewRecorder()
		s.obtenerRetiroQR(respuesta, peticion)
		if respuesta.Code != estado || (estado != http.StatusOK && strings.Contains(respuesta.Body.String(), confirmada.Token)) {
			t.Fatalf("ficha de planta para %v: %d, esperado %d: %s", actor.Roles, respuesta.Code, estado, respuesta.Body.String())
		}
	}
	verificarFichaChancadora(funcionario, http.StatusForbidden)
	verificarFichaChancadora(otroOperador, http.StatusNotFound)
	verificarFichaChancadora(operador, http.StatusOK)
	administrador := perfil{ID: funcionario.ID, Roles: []string{"administrador"}}
	verificarCola(funcionario, confirmada.Token, http.StatusForbidden, 0, 0)
	verificarCola(otroOperador, confirmada.Token, http.StatusOK, 0, 0)
	verificarCola(operador, confirmada.Folio, http.StatusOK, 1, 2)
	verificarCola(administrador, ficha.Comprobante.Folio, http.StatusOK, 1, 2)
	registrarEntrega(otroOperador, entradaEntrega, http.StatusForbidden)
	registrarEntrega(funcionario, entradaEntrega, http.StatusForbidden)
	if fichaMOP, err := s.cargarFichaRetiroQR(ctx, confirmada.Token, funcionario); err != nil || fichaMOP.PuedeEntregar {
		t.Fatalf("la ficha de MOP debe permitir consultar el retiro sin habilitar la entrega: %+v (%v)", fichaMOP, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE plantas SET activa=0 WHERE id=?", planta); err != nil {
		t.Fatal(err)
	}
	verificarCola(administrador, confirmada.Token, http.StatusOK, 0, 0)
	if fichaInactiva, err := s.cargarFichaRetiroQR(ctx, confirmada.Token, administrador); err != nil || fichaInactiva.PuedeEntregar {
		t.Fatalf("la ficha de una planta inactiva debe impedir entregar: %+v (%v)", fichaInactiva, err)
	}
	registrarEntrega(administrador, entradaEntrega, http.StatusForbidden)
	if _, err := db.ExecContext(ctx, "UPDATE plantas SET activa=1 WHERE id=?", planta); err != nil {
		t.Fatal(err)
	}
	parcial := registrarEntrega(operador, entradaEntrega, http.StatusOK)
	if parcial.Estado != "autorizado" || !parcial.PuedeEntregar || len(parcial.Materiales) != 1 || parcial.Materiales[0].Pendiente != 1 {
		t.Fatalf("entrega parcial en chancadora: %+v", parcial)
	}
	verificarCola(operador, confirmada.Token, http.StatusOK, 1, 1)
	entradaEntrega.Operacion = "a69c2401-bc77-4882-b07d-c96e977bb1b9"
	completa := registrarEntrega(operador, entradaEntrega, http.StatusOK)
	if completa.Estado != "cerrado" || completa.PuedeEntregar || len(completa.Materiales) != 1 || completa.Materiales[0].Pendiente != 0 {
		t.Fatalf("entrega completa en chancadora: %+v", completa)
	}
	verificarCola(operador, "", http.StatusOK, 0, 0)
	// Al buscar el folio, la planta encuentra el retiro completo para corregir una carga mal registrada.
	peticionCerrada := httptest.NewRequestWithContext(context.WithValue(ctx, clavePerfil, operador), http.MethodGet,
		"/api/flujo/retiro-qr?ambito=chancadora&buscar="+confirmada.Token, nil)
	respuestaCerrada := httptest.NewRecorder()
	s.listarRetirosQR(respuestaCerrada, peticionCerrada)
	var cerradas struct{ Filas []filaRetiroQR }
	if err := json.Unmarshal(respuestaCerrada.Body.Bytes(), &cerradas); err != nil || len(cerradas.Filas) != 1 ||
		cerradas.Filas[0].Estado != "cerrado" || cerradas.Filas[0].PendienteM3 == nil || *cerradas.Filas[0].PendienteM3 != 0 {
		t.Fatalf("búsqueda de un retiro completo en chancadora: %s", respuestaCerrada.Body.String())
	}
	verificarFichaChancadora(operador, http.StatusOK)
	if cerrada, err := s.cargarFichaRetiroQR(ctx, confirmada.Token, operador); err != nil || cerrada.PuedeEntregar || !cerrada.PuedeCorregir || len(cerrada.Cargas) != 2 {
		t.Fatalf("un retiro completo solo permite corregir sus cargas: %+v (%v)", cerrada, err)
	}
	verificarFichaChancadora(otroOperador, http.StatusNotFound)
	var registradas int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM entregas_retiro_qr_aridos qr JOIN auditoria_aridos a ON a.entidad_id=qr.viaje_id
		WHERE qr.retiro_id=? AND a.entidad='retiro_qr' AND a.accion='entregar' AND a.usuario_id=?`, ficha.Comprobante.RetiroID, operador.ID).Scan(&registradas); err != nil || registradas != 2 {
		t.Fatalf("auditoría de ambas entregas del operador: %d (%v)", registradas, err)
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
