package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

func TestTramiteMunicipalValidarSolicitud(t *testing.T) {
	base := solicitudMunicipal{Operacion: "00000000-0000-4000-8000-000000000001", Planta: 1, RUT: "12.345.678-5", Nombre: "Ana", Apellido: "Pérez", Total: 400, Lineas: []lineaSolicitudMunicipal{{Material: 2, Cantidad: 4, Solicitada: 5}}}
	ok := base
	if err := normalizarSolicitudMunicipal(&ok); err != nil || ok.RUT != "12345678-5" {
		t.Fatalf("solicitud sin cuenta ni correo: %v", err)
	}
	conCelular := base
	conCelular.Nombre, conCelular.Apellido, conCelular.Celular = "María José", "Pakarati Tuki-ʻIka", "+56 9 1234 5678"
	if err := normalizarSolicitudMunicipal(&conCelular); err != nil || conCelular.Celular != "912345678" {
		t.Fatalf("nombres rapanui y celular con +56: %v %q", err, conCelular.Celular)
	}
	for _, caso := range []func(*solicitudMunicipal){
		func(x *solicitudMunicipal) { x.RUT = "12.345.678-1" },
		func(x *solicitudMunicipal) { x.Celular = "9ABC56789" },
		func(x *solicitudMunicipal) { x.Correo = "ana@" },
		func(x *solicitudMunicipal) { x.Correo = "ana@gmail" },
		func(x *solicitudMunicipal) { x.Celular = "12345678" },
		func(x *solicitudMunicipal) { x.Celular = "9123456789" },
		func(x *solicitudMunicipal) { x.Nombre = "Ana2" },
		func(x *solicitudMunicipal) { x.Apellido = "Pérez!" },
		func(x *solicitudMunicipal) {
			x.Lineas = []lineaSolicitudMunicipal{{Material: 1, Cantidad: 6, Solicitada: 5}}
		},
		func(x *solicitudMunicipal) { x.Lineas = []lineaSolicitudMunicipal{{Material: 1, Cantidad: 1.2345}} },
		func(x *solicitudMunicipal) { x.Total = -1 },
	} {
		x := base
		caso(&x)
		if err := normalizarSolicitudMunicipal(&x); err == nil {
			t.Errorf("se aceptó una solicitud inválida: %+v", x)
		}
	}
}

func TestTramiteMunicipalMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_MUNICIPAL")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con migracion_tramites_municipales_aridos.sql")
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
		id, e := r.LastInsertId()
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	perfilQA := func(rol string) perfil {
		id := insertar("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", rol+sufijo+"@example.test", rol, "sin-acceso")
		return perfil{ID: id, Roles: []string{rol}}
	}
	mop, atencion, caja, operador := perfilQA("mop"), perfilQA("atencion_municipal"), perfilQA("tesoreria"), perfilQA("operador_chancadora")
	clienteSinVinculo := perfilQA("cliente")
	planta := insertar("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", "mun-"+sufijo, "Planta municipal QA")
	otra := insertar("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", "mun2-"+sufijo, "Segunda planta QA")
	insertar("INSERT INTO usuarios_plantas VALUES(?,?),(?,?)", mop.ID, planta, operador.ID, planta)
	material := insertar("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',100)", "m-"+sufijo, "Material "+sufijo)
	insertar("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,6)", planta, material)
	stock := func(fisico, reservado float64) {
		t.Helper()
		var f, r float64
		if e := db.QueryRow("SELECT fisico_m3,reservado_m3 FROM inventario_aridos WHERE planta_id=? AND material_id=?", planta, material).Scan(&f, &r); e != nil || f != fisico || r != reservado {
			t.Fatalf("stock esperado %.3f/%.3f y recibido %.3f/%.3f: %v", fisico, reservado, f, r, e)
		}
	}
	transaccion := func(fn func(*sql.Tx) error) error {
		tx, e := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if e = fn(tx); e != nil {
			return e
		}
		return tx.Commit()
	}
	crear := func(op int, nombre string) (string, error) {
		e := solicitudMunicipal{Operacion: fmt.Sprintf("00000000-0000-4000-8000-%012d", op), Planta: planta, RUT: "12.345.678-5", Nombre: nombre, Apellido: "Municipal", Correo: "caja@example.test", Celular: "999999999", Total: 600, Lineas: []lineaSolicitudMunicipal{{Material: material, Cantidad: 6, Solicitada: 8}}}
		if err := normalizarSolicitudMunicipal(&e); err != nil {
			return "", err
		}
		var folio string
		err := transaccion(func(tx *sql.Tx) error {
			f, err := registrarSolicitudMunicipal(ctx, tx, mop, e, modalidadGiroCaja)
			folio = f
			return err
		})
		return folio, err
	}
	documento := func(p perfil, folio, accion string, d documentoMunicipal) error {
		return transaccion(func(tx *sql.Tx) error { return s.registrarDocumentoMunicipal(ctx, tx, p, folio, accion, d) })
	}
	detalle := func(folio string) tramiteMunicipal {
		t.Helper()
		var filas []tramiteMunicipal
		err := transaccion(func(tx *sql.Tx) error {
			var err error
			filas, err = leerFilasMunicipales(ctx, tx, "o.folio=?", []any{folio}, 0)
			return err
		})
		if err != nil || len(filas) != 1 {
			t.Fatalf("detalle %s: %v, %v", folio, filas, err)
		}
		return filas[0]
	}
	hoy, err := fechaMinimaRetiroQR(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pago := documentoMunicipal{Comprobante: "CAJA-" + sufijo, Fecha: hoy, Monto: 600}
	cancelado, err := crear(1, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = documento(mop, cancelado, "anular", documentoMunicipal{Motivo: "Desistimiento del vecino"}); err != nil {
			t.Fatal(err)
		}
	}
	stock(6, 0)
	if detalle(cancelado).Estado != "anulado" {
		t.Fatal("Falta el estado de anulación")
	}
	conGiro, err := crear(6, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if err = documento(atencion, conGiro, "giro", documentoMunicipal{Giro: "GIRO-A-" + sufijo}); err != nil {
		t.Fatal(err)
	}
	if err = documento(mop, conGiro, "anular", documentoMunicipal{Motivo: "Desistimiento"}); err == nil {
		t.Fatal("Se anuló un giro emitido sin confirmar que quedó sin efecto")
	}
	if err = documento(mop, conGiro, "anular", documentoMunicipal{Motivo: "Desistimiento", GiroSinEfecto: true}); err != nil {
		t.Fatal(err)
	}
	stock(6, 0)
	if f := detalle(conGiro); f.Estado != "anulado" || f.AnuladoEn == nil || f.Giro == "" {
		t.Fatalf("anulación con giro: %+v", f)
	}
	folio, err := crear(2, "Ana")
	if err != nil {
		t.Fatal(err)
	}
	if repetido, e := crear(2, "Ana"); e != nil || repetido != folio {
		t.Fatalf("reintento de solicitud: %s %v", repetido, e)
	}
	if _, e := crear(2, "Otra"); e == nil {
		t.Fatal("Se aceptó reusar el identificador para otra solicitud")
	}
	if _, e := crear(3, "Ana"); e == nil {
		t.Fatal("Se comprometió dos veces el mismo material")
	}
	stock(6, 6)
	f := detalle(folio)
	if f.Estado != "pendiente_giro" || f.Token != "" || len(f.Materiales) != 1 || f.Materiales[0].Solicitado != 8 || f.Materiales[0].Cantidad != 6 {
		t.Fatalf("solicitud: %+v", f)
	}
	if err = documento(caja, folio, "pago", pago); err == nil {
		t.Fatal("Se acreditó un pago sin giro")
	}
	giro := documentoMunicipal{Giro: "GIRO-" + sufijo}
	for i := 0; i < 2; i++ {
		if err = documento(atencion, folio, "giro", giro); err != nil {
			t.Fatal(err)
		}
	}
	if detalle(folio).Estado != "pendiente_pago" {
		t.Fatal("Falta giro")
	}
	diaHoy, _ := time.Parse(time.DateOnly, hoy)
	anterior := pago
	anterior.Fecha = diaHoy.AddDate(0, 0, -1).Format(time.DateOnly)
	if err = documento(caja, folio, "pago", anterior); err == nil {
		t.Fatal("Se acreditó un pago con fecha anterior al giro")
	}
	incorrecto := pago
	incorrecto.Monto--
	if err = documento(caja, folio, "pago", incorrecto); err == nil {
		t.Fatal("Se acreditó un monto distinto")
	}
	for i := 0; i < 2; i++ {
		if err = documento(caja, folio, "pago", pago); err != nil {
			t.Fatal(err)
		}
	}
	f = detalle(folio)
	if f.Estado != "pendiente_visacion" || f.Token == "" || f.Comprobante != pago.Comprobante || f.Giro != giro.Giro {
		t.Fatalf("pago: %+v", f)
	}
	if err = documento(mop, folio, "anular", documentoMunicipal{Motivo: "Prueba"}); err == nil {
		t.Fatal("Se liberó una reserva pagada")
	}
	var n int
	if err = db.QueryRow("SELECT COUNT(*) FROM correos_compra_aridos WHERE orden_id=?", f.orden).Scan(&n); err != nil || n != 1 {
		t.Fatalf("cola de correo %d %v", n, err)
	}
	recibo, tokenCorreo, destinatario, vigente, err := s.leerReciboCorreoCompra(ctx, f.orden, false)
	if err != nil || recibo.caja == nil || recibo.caja.comprobante != pago.Comprobante || recibo.caja.giro != giro.Giro || !vigente || tokenCorreo != f.Token || destinatario != "caja@example.test" {
		t.Fatalf("El comprobante debe dirigirse al correo del titular y mostrar los documentos oficiales de Caja: %v %v", recibo, err)
	}
	ficha, err := s.cargarFichaRetiroQR(ctx, f.Token, mop)
	if err != nil || len(ficha.Plantas) != 1 || ficha.Plantas[0].ID != planta || ficha.ComprobanteCaja != pago.Comprobante || ficha.GiroMunicipal != giro.Giro {
		t.Fatalf("planta ya reservada: %+v %v", ficha, err)
	}
	ensayo := &Servidor{db: db, modoPruebas: true}
	if vista, e := ensayo.cargarFichaRetiroQR(ctx, f.Token, mop); e != nil || !vista.PuedeEmitir || vista.Simulado {
		t.Fatalf("El flujo de Caja debe poder ensayarse en la base aislada: %+v %v", vista, e)
	}
	emitir := entradaRetiroQR{RUT: f.RUT, Planta: otra, FechaRetiro: hoy, IdentidadVerificada: true}
	if err = s.emitirComprobanteRetiroQR(ctx, mop, f.Token, emitir); !errors.Is(err, errSinPermiso) {
		t.Fatalf("se permite operar una planta ajena: %v", err)
	}
	emitir.Planta = planta
	for _, servidor := range []*Servidor{ensayo, s} {
		if err = servidor.emitirComprobanteRetiroQR(ctx, mop, f.Token, emitir); err != nil {
			t.Fatal(err)
		}
	}
	stock(6, 6)
	f = detalle(folio)
	if f.Estado != "autorizado" || f.FolioRetiro == "" {
		t.Fatalf("visación: %+v", f)
	}
	chofer := insertar("INSERT INTO choferes(nombre) VALUES(?)", "Chofer "+sufijo)
	vehiculo := insertar("INSERT INTO vehiculos(patente) VALUES(?)", sufijo[len(sufijo)-7:])
	viaje := entradaEntregaRetiroQR{RUT: f.RUT, FolioComprobante: f.FolioRetiro, IdentidadVerificada: true, Operacion: "00000000-0000-4000-8000-000000000010", Fecha: hoy, Chofer: chofer, Vehiculo: vehiculo, Lineas: []lineaFlujo{{Material: material, Cantidad: 2}}}
	futura := viaje
	futura.Operacion = "00000000-0000-4000-8000-000000000009"
	futura.Fecha = diaHoy.AddDate(0, 0, 1).Format(time.DateOnly)
	if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, futura); err == nil {
		t.Fatal("Se registró una carga con fecha futura")
	}
	sinFolio := viaje
	sinFolio.FolioComprobante = "RET-OTRO"
	if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, sinFolio); err == nil {
		t.Fatal("Se registró una carga con un folio distinto al timbrado")
	}
	for _, servidor := range []*Servidor{ensayo, s} {
		if err = servidor.registrarEntregaRetiroQR(ctx, operador, f.Token, viaje); err != nil {
			t.Fatal(err)
		}
	}
	stock(4, 4)
	if ficha, e := s.cargarFichaRetiroQR(ctx, f.Token, operador); e != nil || len(ficha.Cargas) != 1 || ficha.Cargas[0].CantidadM3 != 2 || !ficha.PuedeCorregir || !ficha.PuedeEntregar {
		t.Fatalf("La ficha debe listar la carga para corregirla: %+v %v", ficha, e)
	} else {
		if err = transaccion(func(tx *sql.Tx) error {
			_, err := revertirDespachoFlujo(ctx, tx, operador, entradaFlujo{ID: ficha.Cargas[0].Viaje, Nota: "Carga registrada dos veces"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		stock(6, 6)
		corregida, e := s.cargarFichaRetiroQR(ctx, f.Token, operador)
		if e != nil || !corregida.Cargas[0].Corregida || corregida.PuedeCorregir || detalle(folio).Estado != "autorizado" {
			t.Fatalf("La corrección debe reintegrar el stock y marcar la carga: %+v %v", corregida, e)
		}
		viaje.Operacion = "00000000-0000-4000-8000-000000000012"
		if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, viaje); err != nil {
			t.Fatal(err)
		}
		stock(4, 4)
	}
	if f := detalle(folio); f.Estado != "parcial" || f.Materiales[0].Entregado != 2 {
		t.Fatalf("entrega parcial: %+v", f)
	}
	var resumen resumenVentasMOP
	err = transaccion(func(tx *sql.Tx) error {
		var err error
		resumen, err = consultarResumenMunicipal(ctx, tx, mop)
		return err
	})
	if err != nil || resumen.Alertas == nil || resumen.Alertas.AnuladosConGiro != 1 || resumen.Alertas.Antiguos != 0 ||
		len(resumen.Esperando) != 1 || resumen.Esperando[0].Etapa != "parcial" || len(resumen.Disponibles) != 1 || resumen.Disponibles[0].DisponibleM3 != 0 {
		t.Fatalf("El semáforo debe mostrar la anulación con giro y el trámite en espera: %+v %v", resumen, err)
	}
	if err != nil || resumen.EtapasMunicipales["parcial"] != 1 || resumen.Cobros.RealClp != 600 || resumen.AvanceGeneral.EntregadoM3 != 2 || len(resumen.Materiales) != 1 || resumen.Materiales[0].PendienteM3 != 4 {
		t.Fatalf("El resumen debe reflejar la entrega parcial y el cobro de Caja de esta planta: %+v %v", resumen, err)
	}
	viaje.Operacion = "00000000-0000-4000-8000-000000000011"
	viaje.Lineas[0].Cantidad = 4
	if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, viaje); err != nil {
		t.Fatal(err)
	}
	stock(0, 0)
	if f := detalle(folio); f.Estado != "entregado" || f.Materiales[0].Entregado != 6 {
		t.Fatalf("entrega total: %+v", f)
	}
	avisos := func(folio string) map[string]int {
		t.Helper()
		rows, e := db.Query(`SELECT a.tipo,COUNT(*) FROM avisos_tramite_aridos a JOIN ordenes_pago_aridos o ON o.id=a.orden_id WHERE o.folio=? GROUP BY a.tipo`, folio)
		if e != nil {
			t.Fatal(e)
		}
		defer rows.Close()
		conteo := map[string]int{}
		for rows.Next() {
			var tipo string
			var n int
			if e = rows.Scan(&tipo, &n); e != nil {
				t.Fatal(e)
			}
			conteo[tipo] = n
		}
		return conteo
	}
	if a := avisos(folio); a[avisoRegistrado] != 1 || a[avisoGirado] != 1 || a[avisoAutorizado] != 1 || a[avisoEntrega] != 3 || a[avisoAnulado] != 0 {
		t.Fatalf("El vecino debe recibir un aviso por cada paso, sin repetir los reintentos: %v", a)
	}
	if a := avisos(conGiro); a[avisoRegistrado] != 1 || a[avisoGirado] != 1 || a[avisoAnulado] != 1 {
		t.Fatalf("Avisos del trámite anulado con giro: %v", a)
	}
	var enviados []string
	config := correoCompraConfig{smtp: configRegistroSMTP{remitente: "aridos@example.test"}}
	for i := 0; i < 40; i++ {
		procesado, e := s.procesarSiguienteAvisoTramite(ctx, config, func(_ context.Context, para []string, mensaje []byte) error {
			if len(para) != 1 || para[0] != "caja@example.test" {
				t.Fatalf("destinatario del aviso: %v", para)
			}
			enviados = append(enviados, string(mensaje))
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if !procesado {
			break
		}
	}
	if len(enviados) < 9 {
		t.Fatalf("avisos enviados: %d", len(enviados))
	}
	var pendientes int
	if err = db.QueryRow("SELECT COUNT(*) FROM avisos_tramite_aridos WHERE enviado_en IS NULL").Scan(&pendientes); err != nil || pendientes != 0 {
		t.Fatalf("avisos pendientes %d %v", pendientes, err)
	}
	if !strings.Contains(enviados[0], "Ahora te toca") || !strings.Contains(enviados[0], "https://aridos.example.test/seguimiento/") {
		t.Fatalf("El aviso debe decir qué hacer y traer el enlace de seguimiento: %s", enviados[0])
	}
	seguimiento := func(clave string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/seguimiento/x", nil)
		r.SetPathValue("clave", clave)
		w := httptest.NewRecorder()
		s.obtenerSeguimientoTramite(w, r)
		return w
	}
	if w := seguimiento(s.claveSeguimiento(folio)); w.Code != 200 || !strings.Contains(w.Body.String(), `"estado":"entregado"`) ||
		strings.Contains(w.Body.String(), "12345678") || strings.Contains(w.Body.String(), "caja@example.test") || strings.Contains(w.Body.String(), "Ana") {
		t.Fatalf("El seguimiento público debe mostrar el estado sin datos personales: %d %s", w.Code, w.Body)
	}
	if w := seguimiento(folio + "-AAAAAAAAAAAAAAAA"); w.Code != 404 {
		t.Fatalf("Una clave falsa debe rechazarse: %d", w.Code)
	}
	listar := func(p perfil, params string) []tramiteMunicipal {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/tramites-municipales?buscar="+folio+params, nil)
		r = r.WithContext(context.WithValue(r.Context(), clavePerfil, p))
		w := httptest.NewRecorder()
		s.listarTramitesMunicipales(w, r)
		if w.Code != 200 {
			t.Fatalf("consulta: %d %s", w.Code, w.Body)
		}
		var res struct {
			Filas []tramiteMunicipal
			Total int
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || res.Total != len(res.Filas) {
			t.Fatalf("respuesta: %s", w.Body)
		}
		return res.Filas
	}
	if l := listar(clienteSinVinculo, "&ambito=cliente"); len(l) != 0 {
		t.Fatal("trámite visible a un cliente no vinculado")
	}
	insertar("INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) SELECT ?,pe.solicitante_id,? FROM pedidos_aridos pe JOIN cotizaciones_aridos c ON c.pedido_id=pe.id JOIN ordenes_pago_aridos o ON o.cotizacion_id=c.id WHERE o.id=?", clienteSinVinculo.ID, mop.ID, f.orden)
	if l := listar(clienteSinVinculo, "&ambito=cliente"); len(l) != 1 || l[0].AutorizadoPor != "" {
		t.Fatal("seguimiento de titular vinculado incorrecto")
	}
	if l := listar(caja, "&pagados=1&estado=entregado&materialId="+strconv.FormatInt(material, 10)); len(l) != 1 || !strings.Contains(l[0].Cliente, "Ana") {
		t.Fatal("el enlace desde resumen no encuentra el trámite")
	}
	if err = transaccion(func(tx *sql.Tx) error {
		_, err := moverStockFlujo(ctx, tx, mop, entradaFlujo{Planta: planta, Tipo: "produccion", Nota: "Nueva producción QA", Lineas: []lineaFlujo{{Material: material, Cantidad: 6}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	type intento struct {
		folio string
		err   error
	}
	salida := make(chan intento, 2)
	inicio := make(chan struct{})
	for _, op := range []int{4, 5} {
		go func() { <-inicio; f, e := crear(op, "Ana"); salida <- intento{f, e} }()
	}
	close(inicio)
	primero, segundo := <-salida, <-salida
	if (primero.err == nil) == (segundo.err == nil) {
		t.Fatalf("La reserva concurrente debe permitir una sola autorización: %v %v", primero, segundo)
	}
	exitoso := primero.folio
	if exitoso == "" {
		exitoso = segundo.folio
	}
	stock(6, 6)
	if e := documento(atencion, exitoso, "giro", giro); e == nil {
		t.Fatal("El mismo giro se asignó a dos trámites")
	}
	if err = documento(atencion, exitoso, "giro", documentoMunicipal{Giro: "OTRO-" + sufijo}); err != nil {
		t.Fatal(err)
	}
	if err = documento(caja, exitoso, "pago", pago); err == nil {
		t.Fatal("Un comprobante acreditó dos pagos distintos")
	}
	if f := detalle(exitoso); f.Estado != "pendiente_pago" || f.Token != "" {
		t.Fatalf("No se revirtió el intento de pago duplicado: %+v", f)
	}

	// Ronda 3: resumen del día, encuesta de caritas, tiempos por paso y recordatorio.
	consultar := func(p perfil, ruta string, h http.HandlerFunc) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", ruta, nil)
		r = r.WithContext(context.WithValue(r.Context(), clavePerfil, p))
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	var giros resumenDia
	if w := consultar(atencion, "/api/tramites-municipales/resumen-dia?tipo=giros&fecha="+hoy, s.resumenDiaMunicipal); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &giros) != nil {
		t.Fatalf("resumen de giros: %d %s", w.Code, w.Body)
	}
	anulados, sumados := 0, int64(0)
	for _, f := range giros.Filas {
		if f.Anulado {
			anulados++
		} else {
			sumados += f.Monto
		}
	}
	if anulados == 0 || giros.Total != sumados || !strings.Contains(fmt.Sprint(giros.Filas), folio) {
		t.Fatalf("El resumen de giros debe mostrar el anulado sin sumarlo: %+v", giros)
	}
	if w := consultar(atencion, "/api/tramites-municipales/resumen-dia?tipo=pagos", s.resumenDiaMunicipal); w.Code != 403 {
		t.Fatalf("Atención no debe ver los pagos de Caja: %d", w.Code)
	}
	var pagos resumenDia
	if w := consultar(caja, "/api/tramites-municipales/resumen-dia?tipo=pagos&fecha="+hoy, s.resumenDiaMunicipal); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pagos) != nil || pagos.Cantidad == 0 || !strings.Contains(fmt.Sprint(pagos.Filas), folio) {
		t.Fatalf("resumen de pagos: %d %s", w.Code, w.Body)
	}
	opinar := func(clave string, nota int) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/seguimiento/x/encuesta", strings.NewReader(fmt.Sprintf(`{"nota":%d}`, nota)))
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("clave", clave)
		w := httptest.NewRecorder()
		s.responderEncuestaTramite(w, r)
		return w
	}
	if w := opinar(s.claveSeguimiento(exitoso), 3); w.Code != 409 {
		t.Fatalf("Un trámite sin terminar no puede opinar todavía: %d %s", w.Code, w.Body)
	}
	if w := opinar(s.claveSeguimiento(folio), 4); w.Code != 409 {
		t.Fatalf("Solo hay tres caritas: %d", w.Code)
	}
	for _, nota := range []int{1, 3, 3} {
		if w := opinar(s.claveSeguimiento(folio), nota); w.Code != 200 {
			t.Fatalf("encuesta %d: %d %s", nota, w.Code, w.Body)
		}
	}
	if w := seguimiento(s.claveSeguimiento(folio)); !strings.Contains(w.Body.String(), `"puedeOpinar":true`) || !strings.Contains(w.Body.String(), `"encuesta":3`) {
		t.Fatalf("El seguimiento debe recordar la carita elegida: %s", w.Body)
	}
	var tiempos tiemposTramite
	if w := consultar(mop, "/api/tramites-municipales/tiempos", s.tiemposTramites); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &tiempos) != nil {
		t.Fatalf("tiempos: %d %s", w.Code, w.Body)
	}
	if len(tiempos.Etapas) != 2 || !tiempos.ConEncuesta || tiempos.Encuestas["3"] < 1 || tiempos.Etapas[0].Casos == 0 || tiempos.Etapas[0].PromedioDias == nil {
		t.Fatalf("tiempos incompletos: %+v", tiempos)
	}
	if w := consultar(atencion, "/api/tramites-municipales/tiempos", s.tiemposTramites); w.Code != 403 {
		t.Fatalf("Los tiempos son para el MOP y Administración: %d", w.Code)
	}
	if _, err = db.Exec(`UPDATE tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id
		SET t.creado_en=t.creado_en-INTERVAL 8 DAY,t.girado_en=t.girado_en-INTERVAL 8 DAY WHERE o.folio=?`, exitoso); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE movimientos_inventario_aridos mi JOIN retiros_aridos re ON re.id=mi.retiro_id JOIN ordenes_pago_aridos o ON o.id=re.orden_id
		SET mi.registrado_en=mi.registrado_en-INTERVAL 8 DAY WHERE o.folio=?`, exitoso); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.encolarRecordatoriosTramite(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if a := avisos(exitoso); a[avisoRecordatorio] != 1 {
		t.Fatalf("Un trámite detenido 8 días debe recibir un solo recordatorio: %v", a)
	}
	if a := avisos(folio); a[avisoRecordatorio] != 0 {
		t.Fatalf("Un trámite terminado no recibe recordatorio: %v", a)
	}
}

func TestValidarFechaCargaQR(t *testing.T) {
	ahora := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	emitido := sql.NullTime{Time: time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC), Valid: true}
	for _, prueba := range []struct {
		fecha  string
		valida bool
	}{{"2026-12-05", true}, {"2026-12-03", true}, {"2026-12-02", false}, {"2026-12-06", false}} {
		if err := validarFechaCargaQR(prueba.fecha, emitido, ahora); (err == nil) != prueba.valida {
			t.Fatalf("%s: %v", prueba.fecha, err)
		}
	}
	if err := validarFechaCargaQR("2020-01-01", sql.NullTime{}, ahora); err != nil {
		t.Fatal(err)
	}
}
