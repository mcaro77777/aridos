package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestCompraDirectaFlowMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_FLOW")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Skip("Requiere MySQL aislado con la migración de compra directa")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	t.Setenv("APP_ENV", "development")
	t.Setenv("FLOW_AMBIENTE", "sandbox")
	t.Setenv("FLOW_API_KEY", "simulacion-local")
	t.Setenv("FLOW_SECRET_KEY", "simulacion-local")
	t.Setenv("ARIDOS_SMTP_HOST", "smtp.example.test")
	t.Setenv("ARIDOS_SMTP_USUARIO", "remitente@example.test")
	t.Setenv("ARIDOS_SMTP_CLAVE", "simulacion-local")
	t.Setenv("ARIDOS_SMTP_REMITENTE", "remitente@example.test")
	t.Setenv("ARIDOS_CORREOS_COPIA", "")
	ctx := t.Context()
	s := &Servidor{db: db, compraDirecta: true, origenPermitido: "https://aridos.example.test"}
	semilla, err := folioFlujo("QA")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARIDOS_CUENTA_FLOW", semilla)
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
	correo := strings.ToLower(semilla) + "@example.test"
	p := perfil{ID: crear("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", correo, "Comprador ficticio", "qa"), Roles: []string{"cliente"}}
	cliente := crear("INSERT INTO solicitantes(nombre) VALUES(?)", "Comprador ficticio")
	crear("INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?)", p.ID, cliente, p.ID)
	planta := crear("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", semilla, "Planta de prueba")
	material := crear("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',10000)", strings.ToLower(semilla), "Arena de prueba")
	crear("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,?)", planta, material, "20.000")
	crear(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa,admite_flow)
		VALUES(?,'Pruebas','Ficticio','corriente','0',1,1)`, semilla)
	if !s.compraDirectaActiva(ctx) {
		t.Fatal("la configuración ficticia de Flow debe quedar lista")
	}
	compra := func(operacion string) resultadoCompraDirecta {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		resultado, err := s.registrarCompraDirecta(ctx, tx, p, entradaCompraDirecta{
			RUT: "11111111-1", Operacion: operacion, Total: 20000, Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2}},
		})
		if err != nil || resultado.OrdenID <= 0 || resultado.Token != "" || resultado.Estado != "pendiente" {
			t.Fatalf("compra sin pago inválida: %+v (%v)", resultado, err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return resultado
	}
	const primeraOperacion = "a69c2401-bc77-4882-b07d-c96e977bb1a6"
	crear("UPDATE inventario_aridos SET reservado_m3='19.000' WHERE planta_id=? AND material_id=?", planta, material)
	txSinStock, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.registrarCompraDirecta(ctx, txSinStock, p, entradaCompraDirecta{
		RUT: "11111111-1", Operacion: primeraOperacion, Total: 20000, Lineas: []lineaCompraDirecta{{Material: material, Cantidad: 2}},
	})
	if errRollback := txSinStock.Rollback(); errRollback != nil {
		t.Fatal(errRollback)
	}
	var stockInsuficiente *conflictoError
	if !errors.As(err, &stockInsuficiente) || !strings.Contains(err.Error(), "stock libre") {
		t.Fatalf("esperaba rechazar la compra sin stock libre: %v", err)
	}
	crear("UPDATE inventario_aridos SET reservado_m3=0 WHERE planta_id=? AND material_id=?", planta, material)
	orden := compra(primeraOperacion)
	if repetida := compra(primeraOperacion); repetida != orden {
		t.Fatal("repetir la operación debe recuperar la compra existente")
	}
	for _, termino := range []string{orden.Folio, "11.111.111-1", correo} {
		filas, err := s.ventasMOP(ctx, termino, true)
		if err != nil {
			t.Fatal(err)
		}
		var encontrado bool
		for _, fila := range filas {
			if fila.Folio == orden.Folio && !fila.Presencial && fila.Estado == "pendiente" && fila.Token == nil {
				encontrado = true
			}
		}
		if !encontrado {
			t.Fatalf("la compra del portal pendiente debe quedar visible en MOP al buscar %q: %+v", termino, filas)
		}
	}
	llamadas := atomic.Int32{}
	referencia := make(chan string, 1)
	liberar := make(chan struct{})
	defer func() { close(liberar) }()
	proveedor := func(_ context.Context, metodo, ruta string, v url.Values) (datosFlow, error) {
		if llamadas.Add(1) != 1 {
			return datosFlow{}, errors.New("segundo intento inesperado")
		}
		if metodo != "POST" || ruta != "payment/create" || v.Get("currency") != "CLP" || v.Get("amount") != "20000" || v.Get("email") != correo {
			return datosFlow{}, errors.New("solicitud de pago inválida")
		}
		referencia <- v.Get("commerceOrder")
		<-liberar
		return datosFlow{URL: "https://sandbox.flow.cl/checkout", Token: "token-de-prueba", FlowOrder: orden.OrdenID + 10_000}, nil
	}
	type resultadoLlamada struct {
		compra resultadoCompraDirecta
		err    error
	}
	hecho := make(chan resultadoLlamada, 1)
	go func() {
		compra, err := s.iniciarPagoCompraDirecta(ctx, p, orden.OrdenID, proveedor, false)
		hecho <- resultadoLlamada{compra, err}
	}()
	var folioPago string
	select {
	case folioPago = <-referencia:
	case res := <-hecho:
		t.Fatalf("no comenzó el pago: %+v (%v)", res.compra, res.err)
	}
	pendiente, err := s.iniciarPagoCompraDirecta(ctx, p, orden.OrdenID, proveedor, false)
	if err != nil || pendiente.PagoID <= 0 || pendiente.URLPago != "" || llamadas.Load() != 1 {
		t.Fatalf("un segundo intento no debe llamar al proveedor: %+v (%v)", pendiente, err)
	}
	// Permite continuar la llamada remota después de verificar el reintento concurrente.
	liberar <- struct{}{}
	res := <-hecho
	if res.err != nil || !strings.Contains(res.compra.URLPago, "?token=token-de-prueba") || res.compra.Token != "" {
		t.Fatalf("esperaba un enlace de pago sin QR: %+v (%v)", res.compra, res.err)
	}
	if _, err = leerResultadoCompraFlow(ctx, db, perfil{ID: p.ID + 1}, orden.OrdenID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("otra cuenta no debe ver la compra: %v", err)
	}
	notificar := func(d datosFlow) {
		t.Helper()
		tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = s.aplicarEstadoFlow(ctx, tx, d); err == nil {
			err = tx.Commit()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	confirmacion := datosFlow{FlowOrder: orden.OrdenID + 10_000, CommerceOrder: folioPago, Status: 2, Currency: "CLP", Amount: json.Number("20000")}
	confirmacion.PaymentData.Date = "2026-08-22 15:04:05"
	confirmacion.PaymentData.Media = "tarjeta"
	confirmacion.PaymentData.Currency = "CLP"
	confirmacion.PaymentData.Amount = json.Number("20000.01")
	notificar(confirmacion)
	observada, err := leerResultadoCompraFlow(ctx, db, p, orden.OrdenID)
	if err != nil || observada.Estado != "en_revision" || observada.Token != "" {
		t.Fatalf("un monto diferente debe quedar en revisión: %+v (%v)", observada, err)
	}
	confirmacion.PaymentData.Amount = json.Number("20000.00")
	notificar(confirmacion)
	notificar(confirmacion)
	pagada, err := leerResultadoCompraFlow(ctx, db, p, orden.OrdenID)
	if err != nil || pagada.Estado != "confirmado" || !tokenValidoRetiroQR(pagada.Token) || pagada.URLPago != "" || pagada.Simulado {
		t.Fatalf("el pago verificado debe habilitar el QR: %+v (%v)", pagada, err)
	}
	var correos int
	if err = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM correos_compra_aridos WHERE orden_id=?", orden.OrdenID).Scan(&correos); err != nil || correos != 1 {
		t.Fatalf("la confirmación repetida debe encolar un solo correo: %d (%v)", correos, err)
	}

	otra := compra("4fa41149-6817-4300-95c2-c2aa532f0ac1")
	var folioSinRespuesta string
	sinRespuesta := func(_ context.Context, _, _ string, v url.Values) (datosFlow, error) {
		folioSinRespuesta = v.Get("commerceOrder")
		llamadas.Add(1)
		return datosFlow{}, errors.New("interrupción de prueba")
	}
	for range 2 {
		pendiente, err = s.iniciarPagoCompraDirecta(ctx, p, otra.OrdenID, sinRespuesta, true)
		if err != nil || pendiente.Estado != "pendiente" || pendiente.URLPago != "" || llamadas.Load() != 2 {
			t.Fatalf("una respuesta perdida debe preservar el intento original: %+v (%v)", pendiente, err)
		}
	}
	confirmacion.FlowOrder = otra.OrdenID + 10_000
	confirmacion.CommerceOrder = folioSinRespuesta
	notificar(confirmacion)
	pagada, err = leerResultadoCompraFlow(ctx, db, p, otra.OrdenID)
	if err != nil || pagada.Estado != "confirmado" || !tokenValidoRetiroQR(pagada.Token) {
		t.Fatalf("el aviso del proveedor debe recuperar una compra con respuesta perdida: %+v (%v)", pagada, err)
	}
}
