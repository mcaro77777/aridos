package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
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
	s := &Servidor{db: db, compraDirecta: true, origenPermitido: "https://aridos.example.test"}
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
	const rutaAtencion = "/api/atencion/compras"
	consultaAtencion := func(ruta, id, rol string, h http.HandlerFunc) *httptest.ResponseRecorder {
		peticion := httptest.NewRequest(http.MethodGet, ruta, nil)
		peticion = peticion.WithContext(context.WithValue(peticion.Context(), clavePerfil, perfil{ID: mop, Roles: []string{rol}}))
		peticion.SetPathValue("id", id)
		respuesta := httptest.NewRecorder()
		h(respuesta, peticion)
		return respuesta
	}
	pendienteAtencion := consultaAtencion(rutaAtencion+"?buscar=11.111.111-1", "", "administrador", s.listarComprasAtencion)
	var listadoPendiente struct{ Filas []compraAtencion }
	if err := json.Unmarshal(pendienteAtencion.Body.Bytes(), &listadoPendiente); pendienteAtencion.Code != http.StatusOK || err != nil ||
		len(listadoPendiente.Filas) == 0 || listadoPendiente.Filas[0].OrdenID != orden || listadoPendiente.Filas[0].Estado != "pendiente" {
		t.Fatalf("La compra directa pendiente debe encontrarse por RUT: %s (%v)", pendienteAtencion.Body.String(), err)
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
	pago := semilla(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,monto_clp,folio_cobro,orden_flow,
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
	compartido := &Servidor{db: db, compraDirecta: true, pagoSimulado: true}
	if err := compartido.emitirComprobanteRetiroQR(ctx, actor, token, entradaRetiroQR{
		Planta: planta, RUT: "11111111-1", IdentidadVerificada: true, FechaRetiro: time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly),
	}); err != nil {
		t.Fatalf("La tarjeta simulada no debe interrumpir un retiro con pago real: %v", err)
	}
	filas, err = s.comprasDelPortal(ctx, comprador, 1, true)
	if err != nil || len(filas) != 2 || filas[0].Estado != "autorizado" || filas[0].Token == nil || *filas[0].Token != token ||
		filas[0].Simulado || filas[0].Comprobante == nil || filas[0].PuedePagar || filas[0].PendienteM3 == nil || *filas[0].PendienteM3 != 4 {
		t.Fatalf("El comprobante MOP de Flow no quedó visible en Mis compras: %+v (%v)", filas, err)
	}

	t.Run("consulta municipal sin exposición de datos ni acciones de retiro", func(t *testing.T) {
		id := strconv.FormatInt(orden, 10)
		if noAutorizada := consultaAtencion(rutaAtencion+"/"+id, id, "cliente", s.obtenerCompraAtencion); noAutorizada.Code != http.StatusForbidden {
			t.Fatalf("El cliente no debe poder usar el acceso municipal: %d", noAutorizada.Code)
		}
		for _, valor := range []string{folio, *filas[0].Comprobante, "Comprador de prueba", strings.ToLower(folio) + "-comprador@example.test", "11.111.111-1", "%"} {
			respuesta := consultaAtencion(rutaAtencion+"?buscar="+url.QueryEscape(valor), "", "atencion_municipal", s.listarComprasAtencion)
			var listado struct {
				Filas      []compraAtencion
				Disponible bool
			}
			if err := json.Unmarshal(respuesta.Body.Bytes(), &listado); err != nil || respuesta.Code != http.StatusOK || !listado.Disponible {
				t.Fatalf("Listado municipal inválido: %s (%v)", respuesta.Body.String(), err)
			}
			encontrada := false
			for _, fila := range listado.Filas {
				if fila.OrdenID == orden {
					encontrada = true
				}
			}
			if encontrada != (valor != "%") {
				t.Fatalf("Búsqueda municipal no esperada para %q: %+v", valor, listado.Filas)
			}
		}
		semilla(`UPDATE reservas_aridos SET entregado_m3=1 WHERE retiro_id=(SELECT id FROM retiros_aridos WHERE orden_id=?)`, orden)
		respuesta := consultaAtencion(rutaAtencion+"/"+id, id, "atencion_municipal", s.obtenerCompraAtencion)
		var detalle struct {
			compraAtencion
			Materiales []materialCompraAtencion
		}
		if err := json.Unmarshal(respuesta.Body.Bytes(), &detalle); err != nil || respuesta.Code != http.StatusOK || detalle.Estado != "parcial" ||
			detalle.PendienteM3 == nil || *detalle.PendienteM3 != 3 || len(detalle.Materiales) != 1 || detalle.Materiales[0].EntregadoM3 != 1 ||
			detalle.Materiales[0].PendienteM3 != 3 || strings.Contains(respuesta.Body.String(), token) || strings.Contains(respuesta.Body.String(), "11111111-1") ||
			strings.Contains(respuesta.Body.String(), "@example.test") || respuesta.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Detalle municipal inválido: %s (%v)", respuesta.Body.String(), err)
		}
	})

	t.Run("tesorería busca pagos y descarga el PDF vigente", func(t *testing.T) {
		const ruta = "/api/flujo/pagos?ambito=tesoreria"
		pendiente := semilla(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,creado_por,creado_en,observaciones)
			VALUES(?,?,'banco','en_revision',28000,?,'2084-01-23 12:00:00',?)`, orden, cuenta, comprador, folio+"-BANCO-%")
		listar := func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("recurso", "pagos")
			s.listarFlujo(w, r)
		}
		if w := consultaAtencion(ruta, "", "cliente", listar); w.Code != http.StatusForbidden {
			t.Fatalf("El ámbito de Tesorería devolvió %d al cliente", w.Code)
		}
		for _, caso := range []struct {
			filtros string
			pago    int64
			pdf     bool
		}{
			{"&buscar=" + folio + "&estado=confirmado&tipo=real", pago, true},
			{"&buscar=" + folio + "&tipo=simulado", 0, false},
			{"&buscar=" + url.QueryEscape(folio+"-BANCO-%") + "&pendientes=1&desde=2084-01-23&hasta=2084-01-23", pendiente, false},
			{"&buscar=" + url.QueryEscape(folio+"-BANCO-_") + "&pendientes=1", 0, false},
		} {
			w := consultaAtencion(ruta+caso.filtros, "", "tesoreria", listar)
			var salida struct {
				Filas []struct {
					ID                    int64
					Cliente               string
					ComprobanteDisponible bool `json:"comprobante_disponible"`
				}
			}
			err := json.Unmarshal(w.Body.Bytes(), &salida)
			if w.Code != http.StatusOK || err != nil ||
				(caso.pago == 0 && len(salida.Filas) != 0) || (caso.pago != 0 &&
				(len(salida.Filas) != 1 || salida.Filas[0].ID != caso.pago || salida.Filas[0].Cliente != "Comprador de prueba" ||
					salida.Filas[0].ComprobanteDisponible != caso.pdf)) {
				t.Fatalf("Consulta de Tesorería inválida para %s: %d %s (%v)", caso.filtros, w.Code, w.Body.String(), err)
			}
		}
		id := strconv.FormatInt(pago, 10)
		rutaPDF := "/api/tesoreria/pagos/" + id + "/comprobante"
		if w := consultaAtencion(rutaPDF, id, "atencion_municipal", s.comprobantePagoTesoreria); w.Code != http.StatusForbidden {
			t.Fatalf("La descarga de Tesorería devolvió %d a Atención municipal", w.Code)
		}
		if w := consultaAtencion(rutaPDF, id, "tesoreria", s.comprobantePagoTesoreria); w.Code != http.StatusOK ||
			w.Header().Get("Content-Type") != "application/pdf" || !strings.HasPrefix(w.Body.String(), "%PDF") {
			t.Fatalf("PDF de Tesorería inválido: %d %s", w.Code, w.Header().Get("Content-Type"))
		}
		if w := consultaAtencion(rutaPDF, strconv.FormatInt(pendiente, 10), "tesoreria", s.comprobantePagoTesoreria); w.Code != http.StatusNotFound {
			t.Fatalf("Un pago sin PDF devolvió %d", w.Code)
		}
	})
}
