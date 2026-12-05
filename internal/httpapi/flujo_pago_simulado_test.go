package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestCanalPresencialSinCompraDirecta(t *testing.T) {
	for _, s := range []*Servidor{{}, {pagoSimulado: true}, {modoPruebas: true}} {
		req := httptest.NewRequest(http.MethodGet, "/api/flujo/configuracion-pago", nil)
		w := httptest.NewRecorder()
		s.configuracionPago(w, req)
		var config estadoPagoPortal
		if err := json.Unmarshal(w.Body.Bytes(), &config); err != nil || w.Code != http.StatusOK ||
			config.CompraDirectaHabilitada || config.PagoHabilitado || config.PagoSimulado {
			t.Fatalf("se expusieron medios de pago con el canal cerrado: %s", w.Body.String())
		}
		for _, prueba := range []struct {
			accion http.HandlerFunc
			estado int
		}{{s.comprarDirecto, http.StatusConflict}, {s.crearVentaPresencial, http.StatusConflict},
			{s.iniciarFlow, http.StatusConflict}, {s.simularPago, http.StatusNotFound}} {
			w = httptest.NewRecorder()
			prueba.accion(w, httptest.NewRequest(http.MethodPost, "/", nil))
			if w.Code != prueba.estado {
				t.Fatalf("operación con el canal cerrado: HTTP %d, se esperaba %d", w.Code, prueba.estado)
			}
		}
	}
}

func TestPagoSimuladoMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con la migración de retiro QR")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Skip("La simulación se prueba en gestion_aridos_pruebas")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	s := &Servidor{db: db, compraDirecta: true, modoPruebas: true, origenPermitido: "https://aridos.example.test"}
	folio, err := folioFlujo("QA")
	if err != nil {
		t.Fatal(err)
	}
	crear := func(consulta string, valores ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(ctx, consulta, valores...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	propietario := crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", strings.ToLower(folio)+"@example.test", "Comprador ficticio", "test")
	cliente := crear("INSERT INTO solicitantes(nombre) VALUES(?)", "Comprador ficticio")
	crear("INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?)", propietario, cliente, propietario)
	pedido := crear("INSERT INTO pedidos_aridos(solicitante_id,origen,estado,creado_por) VALUES(?,'portal','cotizado',?)", cliente, propietario)
	cotizacion := crear("INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por) VALUES(?,?,'aceptada',?)", pedido, folio, propietario)
	cuenta := crear("INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa) VALUES(?,'Pruebas','Ficticio','corriente','0',1)", folio)
	orden := crear("INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por) VALUES(?,?,?,24000,'Prueba',?)", folio, cotizacion, cuenta, propietario)
	p := perfil{ID: propietario, Roles: []string{"cliente"}}

	intentar := func(actor perfil, rut string) (resultadoPagoSimulado, error) {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return resultadoPagoSimulado{}, err
		}
		defer tx.Rollback()
		res, err := s.confirmarPagoSimulado(ctx, tx, actor, entradaPagoSimulado{ID: orden, RUT: rut})
		if err == nil {
			err = tx.Commit()
		}
		return res, err
	}
	if _, err := intentar(perfil{ID: propietario + 1, Roles: []string{"cliente"}}, "11.111.111-1"); !errors.Is(err, errSinPermiso) {
		t.Fatalf("esperaba impedir acceso a orden ajena: %v", err)
	}
	var conflicto *conflictoError
	if _, err := intentar(p, "11.111.111-2"); !errors.As(err, &conflicto) {
		t.Fatalf("esperaba rechazar RUT inválido: %v", err)
	}
	resultados := make(chan resultadoPagoSimulado, 2)
	errorPago := make(chan error, 2)
	for range 2 {
		go func() {
			res, err := intentar(p, "11.111.111-1")
			resultados <- res
			errorPago <- err
		}()
	}
	for range 2 {
		if err := <-errorPago; err != nil {
			t.Fatal(err)
		}
	}
	primero, segundo := <-resultados, <-resultados
	if primero != segundo || primero.OrdenID != orden || primero.PagoID <= 0 || !primero.Simulado || !tokenValidoRetiroQR(primero.Token) {
		t.Fatal("los dos intentos deben devolver el mismo pago simulado y el mismo QR")
	}
	if _, err := intentar(p, "22.222.222-2"); !errors.As(err, &conflicto) {
		t.Fatalf("esperaba proteger el RUT declarado del primer pago: %v", err)
	}
	var pagos, correos, abonos, saldo int64
	err = db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM pagos_aridos WHERE orden_id=?),
		(SELECT COUNT(*) FROM correos_compra_aridos WHERE orden_id=?),
		(SELECT COUNT(*) FROM abonos_aridos a JOIN abonos_aridos_pagos ap ON ap.abono_id=a.id WHERE ap.pago_id=?),
		saldo_clp FROM vista_saldo_cobro_aridos WHERE orden_id=?`, orden, orden, primero.PagoID, orden).
		Scan(&pagos, &correos, &abonos, &saldo)
	if err != nil || pagos != 1 || correos != 1 || abonos != 0 || saldo != 0 {
		t.Fatalf("estado inesperado: pagos=%d correos=%d abonos=%d saldo=%d err=%v", pagos, correos, abonos, saldo, err)
	}

	planta := crear("INSERT INTO plantas(codigo,nombre,activa) VALUES(?,?,1)", folio, "Planta ficticia")
	material := crear(`INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp,activo)
		VALUES(?,?,'m3',9301,1)`, strings.ToLower(folio), "Arena de prueba")
	crear("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,?)", planta, material, "20.000")
	compra := entradaCompraDirecta{
		RUT: "11111111-1", Operacion: "a9c7754c-2598-485c-8d0e-981d10ddafc8", Total: 23253,
		Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2.5}},
	}
	comprar := func(e entradaCompraDirecta) (resultadoCompraDirecta, error) {
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return resultadoCompraDirecta{}, err
		}
		defer tx.Rollback()
		res, err := s.registrarCompraDirecta(ctx, tx, p, e)
		if err == nil {
			err = tx.Commit()
		}
		return res, err
	}
	incorrecta := compra
	incorrecta.Total--
	if _, err := comprar(incorrecta); !errors.As(err, &conflicto) {
		t.Fatalf("esperaba recalcular y rechazar un total desactualizado: %v", err)
	}
	completa, err := comprar(compra)
	if err != nil || completa.Total != compra.Total || completa.Folio == "" || completa.OrdenID <= 0 || !tokenValidoRetiroQR(completa.Token) {
		t.Fatalf("compra directa incompleta: %v", err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE materiales SET precio_unitario_actual_clp=9500 WHERE id=?", material); err != nil {
		t.Fatal(err)
	}
	repetida, err := comprar(compra)
	if err != nil || repetida != completa {
		t.Fatalf("un reintento debe devolver la compra original incluso si cambió el precio: %v", err)
	}
	if _, err := comprar(incorrecta); !errors.As(err, &conflicto) {
		t.Fatalf("la misma operación debe impedir un cambio de datos: %v", err)
	}
	var precioGuardado int64
	err = db.QueryRowContext(ctx, `SELECT cm.precio_unitario_clp FROM cotizaciones_aridos_materiales cm
		JOIN ordenes_pago_aridos o ON o.cotizacion_id=cm.cotizacion_id WHERE o.id=? AND cm.material_id=?`,
		completa.OrdenID, material).Scan(&precioGuardado)
	if err != nil || precioGuardado != 9301 {
		t.Fatalf("esperaba precio histórico 9301, obtenido %d: %v", precioGuardado, err)
	}

	// Prioriza las dos notificaciones de este caso en una base reutilizada.
	if _, err := db.ExecContext(ctx, `UPDATE correos_compra_aridos
		SET siguiente_intento_en=IF(orden_id=?,'1000-01-01','1000-01-02') WHERE orden_id IN (?,?)`,
		completa.OrdenID, completa.OrdenID, orden); err != nil {
		t.Fatal(err)
	}
	config := correoCompraConfig{
		simulado:      true,
		smtp:          configRegistroSMTP{remitente: "pruebas@example.test"},
		destinatarios: []string{"primera@example.test", "segunda@example.test"},
	}
	var enviosDeCompra int
	enviar := func(_ context.Context, destinatarios []string, mensaje []byte) error {
		if !slices.Equal(destinatarios, config.destinatarios) {
			return errors.New("los destinatarios deben limitarse a las dos direcciones de pruebas")
		}
		contenido := string(mensaje)
		if !strings.Contains(contenido, "Content-Type: image/png") {
			return errors.New("el correo de la compra debe incluir el QR como imagen PNG")
		}
		if strings.Contains(contenido, completa.Folio) {
			enviosDeCompra++
		}
		return nil
	}
	for range 2 {
		procesado, err := s.procesarSiguienteCorreoCompra(ctx, config, enviar)
		if err != nil || !procesado {
			t.Fatalf("esperaba procesar una notificación de compra: %v", err)
		}
	}
	var enviado bool
	var intentos int
	err = db.QueryRowContext(ctx, "SELECT enviado_en IS NOT NULL,intentos FROM correos_compra_aridos WHERE orden_id=?", completa.OrdenID).
		Scan(&enviado, &intentos)
	if err != nil || !enviado || intentos != 1 || enviosDeCompra != 1 {
		t.Fatalf("envío de la compra inesperado: enviado=%t, intentos=%d, envíos=%d, err=%v", enviado, intentos, enviosDeCompra, err)
	}
}
