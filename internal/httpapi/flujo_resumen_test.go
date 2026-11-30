package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestResumenExcluyeDineroSimuladoMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con las migraciones de flujo y compra directa")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	var canales string
	if err := db.QueryRowContext(ctx, `SELECT COLUMN_TYPE FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='pagos_aridos' AND COLUMN_NAME='canal'`).Scan(&canales); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(canales, "'simulado'") {
		t.Skip("La base aislada aún no tiene el canal simulado")
	}
	s := &Servidor{db: db, logger: slog.Default()}
	const fecha = "2084-01-23"
	consultar := func(recurso string, manejar http.HandlerFunc) []map[string]any {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/flujo/"+recurso+"?desde="+fecha+"&hasta="+fecha, nil)
		r = r.WithContext(context.WithValue(r.Context(), clavePerfil, perfil{Roles: []string{"mop"}}))
		r.SetPathValue("recurso", recurso)
		w := httptest.NewRecorder()
		manejar(w, r)
		var salida struct{ Filas []map[string]any }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &salida) != nil || len(salida.Filas) == 0 {
			t.Fatalf("%s devolvió %d: %s", recurso, w.Code, w.Body.String())
		}
		return salida.Filas
	}
	antes := consultar("resumen", s.resumenFlujo)[0]
	folio, err := folioFlujo("QA")
	if err != nil {
		t.Fatal(err)
	}
	insertar := func(q string, args ...any) int64 {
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
	actor := insertar("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?, 'Cuenta QA informe', 'prueba')", folio+"@example.test")
	cliente := insertar("INSERT INTO solicitantes(nombre) VALUES('Cliente QA informe')")
	cuenta := insertar(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta)
		VALUES(?,'Pruebas','Banco QA','vista','QA')`, folio)
	for _, pago := range []struct {
		canal string
		monto int64
	}{{"banco", 2100}, {"simulado", 9800}} {
		pedido := insertar("INSERT INTO pedidos_aridos(solicitante_id,origen,creado_por) VALUES(?,'portal',?)", cliente, actor)
		cotizacion := insertar("INSERT INTO cotizaciones_aridos(pedido_id,folio,emitida_por) VALUES(?,?,?)", pedido, folio+"-C-"+pago.canal, actor)
		orden := insertar(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por,emitida_en)
			VALUES(?,?,?,?,'Prueba',?,?)`, folio+"-"+pago.canal, cotizacion, cuenta, pago.monto, actor, fecha)
		insertar(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,pagado_en,confirmado_en,confirmado_por,creado_por)
			VALUES(?,?,?,'confirmado',?,?,?,?,?)`, orden, cuenta, pago.canal, pago.monto, fecha, fecha, actor, actor)
	}
	despues := consultar("resumen", s.resumenFlujo)[0]
	for campo, diferencia := range map[string]int64{"ordenes": 2, "emitido_clp": 2100, "pagado_clp": 2100, "conciliado_clp": 0} {
		anterior, errA := strconv.ParseInt(fmt.Sprint(antes[campo]), 10, 64)
		actual, errD := strconv.ParseInt(fmt.Sprint(despues[campo]), 10, 64)
		if errA != nil || errD != nil || actual-anterior != diferencia {
			t.Errorf("%s: de %v a %v, se esperaba un cambio de %d", campo, antes[campo], despues[campo], diferencia)
		}
	}
	for _, fila := range consultar("ordenes", s.listarFlujo) {
		if fila["folio"] == folio+"-simulado" && fila["marca_pago"] == "Pago simulado" {
			return
		}
	}
	t.Fatal("el pago simulado debe seguir identificado en el listado de compras")
}
