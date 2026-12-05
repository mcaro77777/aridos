package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestResumenVentasMOPMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_VENTAS_MOP")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Skip("Requiere MySQL aislado con el esquema de venta directa")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	s := &Servidor{db: db, logger: slog.Default()}
	simulado := &Servidor{db: db, modoPruebas: true, logger: slog.Default()}
	consultar := func(servidor *Servidor) resumenVentasMOP {
		t.Helper()
		w := httptest.NewRecorder()
		servidor.resumenVentasMOP(w, httptest.NewRequest(http.MethodGet, "/api/mop/resumen", nil))
		var datos resumenVentasMOP
		if err := json.Unmarshal(w.Body.Bytes(), &datos); err != nil || w.Code != http.StatusOK || datos.Materiales == nil {
			t.Fatalf("resumen HTTP inesperado: %d %s (%v)", w.Code, w.Body.String(), err)
		}
		return datos
	}
	antes, antesSimulado := consultar(s), consultar(simulado)

	semilla := func(consulta string, args ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(ctx, consulta, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	prefijo, err := folioFlujo("RMOP")
	if err != nil {
		t.Fatal(err)
	}
	nombreMaterial := "Árido QA " + prefijo
	usuario := semilla("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", prefijo+"@example.test", "MOP QA", "qa")
	cliente := semilla("INSERT INTO solicitantes(nombre) VALUES(?)", "Cliente QA "+prefijo)
	cuenta := semilla(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta)
		VALUES(?,'QA','Ficticio','corriente','0')`, prefijo)
	planta := semilla("INSERT INTO plantas(codigo,nombre) VALUES(?,'Planta resumen QA')", prefijo)
	material := semilla("INSERT INTO materiales(codigo,nombre,unidad_medida) VALUES(?,?,'m3')", prefijo, nombreMaterial)
	otro := semilla("INSERT INTO materiales(codigo,nombre,unidad_medida) VALUES(?,?,'m3')", "O"+prefijo, "Otro "+nombreMaterial)
	semilla("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3,reservado_m3) VALUES(?,?,500,2.125)", planta, material)
	inactiva := semilla("INSERT INTO plantas(codigo,nombre,activa) VALUES(?,'Planta inactiva',0)", "I"+prefijo)
	semilla("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,800)", inactiva, material)

	for i, dato := range []struct {
		venta, pago, retiro string
		compra, entrega     float64
		monto               int64
		qr, prueba, ajena   bool
	}{
		{venta: "emitida", compra: 100},
		{venta: "emitida", pago: "en_revision", monto: 10000, compra: 90},
		{venta: "emitida", pago: "confirmado", monto: 10000, compra: 10.250, qr: true, prueba: true},
		{venta: "emitida", pago: "confirmado", monto: 10000, compra: 4},
		{venta: "emitida", pago: "confirmado", monto: 10000, compra: 8, entrega: 4, retiro: "autorizado", qr: true},
		{venta: "cerrada", pago: "confirmado", monto: 10000, compra: 2, entrega: 2, retiro: "cerrado", qr: true},
		{venta: "emitida", pago: "rechazado", monto: 10000, compra: 30},
		{venta: "anulada", pago: "confirmado", monto: 10000, compra: 30},
		{venta: "emitida", pago: "confirmado", monto: 10000, compra: 30, entrega: 1, retiro: "revocado", qr: true},
		{venta: "emitida", pago: "confirmado", monto: 1000, compra: 30, entrega: 1, retiro: "autorizado", qr: true},
		{venta: "emitida", pago: "confirmado", monto: 10000, compra: 30, ajena: true},
	} {
		folio := fmt.Sprintf("%s-%d", prefijo, i)
		huella := sha256.Sum256([]byte(folio))
		pedido := semilla("INSERT INTO pedidos_aridos(solicitante_id,origen,creado_por) VALUES(?,'portal',?)", cliente, usuario)
		cotizacion := semilla(`INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por)
			VALUES(?,?,'aceptada',?)`, pedido, "C"+folio, usuario)
		semilla(`INSERT INTO cotizaciones_aridos_materiales(cotizacion_id,material_id,cantidad_m3,precio_unitario_clp)
			VALUES(?,?,?,1000)`, cotizacion, material, dato.compra)
		if dato.prueba {
			semilla(`INSERT INTO cotizaciones_aridos_materiales(cotizacion_id,material_id,cantidad_m3,precio_unitario_clp)
				VALUES(?,?,3.125,1000)`, cotizacion, otro)
		}
		orden := semilla(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por,estado)
			VALUES(?,?,?,10000,'QA',?,?)`, folio, cotizacion, cuenta, usuario, dato.venta)
		if !dato.ajena {
			semilla(`INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,orden_id,rut) VALUES(?,?,?,?,?)`,
				usuario, fmt.Sprintf("%036d", i), huella[:], orden, "12345678-5")
		}
		if dato.pago != "" {
			canal := "banco"
			if dato.prueba {
				canal = "simulado"
			}
			semilla(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,pagado_en,confirmado_en,confirmado_por,creado_por)
				VALUES(?,?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),?,?)`, orden, cuenta, canal, dato.pago, dato.monto, usuario, usuario)
		}
		if dato.qr {
			token := base64.RawURLEncoding.EncodeToString(huella[:])
			if dato.retiro == "" {
				semilla("INSERT INTO control_retiros_aridos(orden_id,token,rut,simulado) VALUES(?,?,?,?)", orden, token, "12345678-5", dato.prueba)
				continue
			}
			retiro := semilla("INSERT INTO retiros_aridos(orden_id,autorizado_por,estado) VALUES(?,?,?)", orden, usuario, dato.retiro)
			semilla(`INSERT INTO reservas_aridos(retiro_id,planta_id,material_id,cantidad_m3,entregado_m3) VALUES(?,?,?,?,?)`,
				retiro, planta, material, dato.compra, dato.entrega)
			semilla(`INSERT INTO control_retiros_aridos(orden_id,token,rut,simulado,planta_id,retiro_id,comprobante_folio,emitido_por,emitido_en)
				VALUES(?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`, orden, token, "12345678-5", dato.prueba, planta, retiro, "RET-"+folio, usuario)
		}
	}

	verificar := func(antes, despues resumenVentasMOP, pendientes, validacion, autorizadas, retiradas int64, comprado, entregado float64, porcentaje int64) {
		t.Helper()
		if despues.Iniciadas-antes.Iniciadas != pendientes+validacion || despues.PendientesPago-antes.PendientesPago != pendientes ||
			despues.PendientesValidacion-antes.PendientesValidacion != validacion || despues.Autorizadas-antes.Autorizadas != autorizadas ||
			despues.Retiradas-antes.Retiradas != retiradas {
			t.Fatalf("conteo de estados inesperado: antes %+v, después %+v", antes, despues)
		}
		if math.Abs(despues.AvanceGeneral.CompradoM3-antes.AvanceGeneral.CompradoM3-comprado-3.125) > 0.00001 ||
			math.Abs(despues.AvanceGeneral.EntregadoM3-antes.AvanceGeneral.EntregadoM3-entregado) > 0.00001 {
			t.Fatalf("volumen general pagado esperado %g y %g: antes %+v, después %+v", comprado, entregado, antes.AvanceGeneral, despues.AvanceGeneral)
		}
		for _, dato := range despues.Materiales {
			if dato.Material == nombreMaterial {
				if dato.MaterialID != material || dato.CompradoM3 != comprado || dato.EntregadoM3 != entregado || dato.PendienteM3 != comprado-entregado || dato.Porcentaje != porcentaje {
					t.Fatalf("volumen del material inesperado: %+v", dato)
				}
				return
			}
		}
		t.Fatalf("faltó el árido del resumen %q", nombreMaterial)
	}
	despues := consultar(s)
	verificar(antes, despues, 2, 2, 1, 1, 24.25, 6, 25)
	verificar(antesSimulado, consultar(simulado), 0, 1, 0, 0, 10.25, 0, 0)
	if despues.Cobros.RealClp-antes.Cobros.RealClp != 30000 || despues.Cobros.SimuladoClp-antes.Cobros.SimuladoClp != 10000 {
		t.Fatalf("cobros: antes %+v, después %+v", antes.Cobros, despues.Cobros)
	}
	if despues.Stock.FisicoM3-antes.Stock.FisicoM3 != 500 || despues.Stock.ReservadoM3-antes.Stock.ReservadoM3 != 2.125 ||
		despues.Stock.DisponibleM3-antes.Stock.DisponibleM3 != 497.875 {
		t.Fatalf("stock de plantas activas: antes %+v, después %+v", antes.Stock, despues.Stock)
	}

	pagina := func(grupo string, parametros url.Values) paginaVentasMOP {
		t.Helper()
		parametros.Set("folio", prefijo)
		parametros.Set("etapa", grupo)
		w := httptest.NewRecorder()
		s.listarVentasMOP(w, httptest.NewRequest(http.MethodGet, "/api/mop/ventas?"+parametros.Encode(), nil))
		var datos paginaVentasMOP
		if err := json.Unmarshal(w.Body.Bytes(), &datos); err != nil || w.Code != http.StatusOK {
			t.Fatalf("detalle %v: HTTP %d, %s (%v)", parametros, w.Code, w.Body.String(), err)
		}
		return datos
	}
	for etapa, cantidad := range map[string]int64{
		"todas": 6, "iniciadas": 4, "pendientesPago": 2, "pendientesValidacion": 2, "autorizadas": 1, "retiradas": 1, "pagadas": 4,
	} {
		p := pagina(etapa, url.Values{"offset": {"0"}, "limite": {"1"}})
		if p.Total != cantidad || len(p.Filas) != 1 {
			t.Fatalf("detalle paginado de %s: %+v, total esperado %d", etapa, p, cantidad)
		}
	}
	p := pagina("pagadas", url.Values{"materialId": {strconv.FormatInt(otro, 10)}, "simulado": {"1"}})
	if p.Total != 1 || len(p.Filas) != 1 || p.Filas[0].CompradoM3 != 3.125 || p.Filas[0].EntregadoM3 != 0 ||
		p.Filas[0].Token == nil || p.Filas[0].Folio != prefijo+"-2" {
		t.Fatalf("detalle del otro árido de la misma compra: %+v", p)
	}
	p = pagina("pagadas", url.Values{"materialId": {strconv.FormatInt(material, 10)}, "simulado": {"0"}})
	var compra, entrega float64
	var monto int64
	for _, venta := range p.Filas {
		compra, entrega, monto = compra+venta.CompradoM3, entrega+venta.EntregadoM3, monto+venta.MontoClp
	}
	if p.Total != 3 || compra != 14 || entrega != 6 || monto != 30000 {
		t.Fatalf("detalle de pagos reales esperado 3 compras, 14 m³, 6 m³ entregados y $30.000: %+v", p)
	}
}
