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
	antes := consultar("resumen", s.resumenFlujo)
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
	crearCompra := func(sufijo string, monto int64, emitidaEn string) int64 {
		pedido := insertar("INSERT INTO pedidos_aridos(solicitante_id,origen,creado_por) VALUES(?,'portal',?)", cliente, actor)
		cotizacion := insertar("INSERT INTO cotizaciones_aridos(pedido_id,folio,emitida_por) VALUES(?,?,?)", pedido, folio+"-C-"+sufijo, actor)
		return insertar(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por,emitida_en)
			VALUES(?,?,?,?,'Prueba',?,?)`, folio+"-"+sufijo, cotizacion, cuenta, monto, actor, emitidaEn)
	}
	confirmarPago := func(orden int64, canal string, monto int64, pagadoEn string) int64 {
		return insertar(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,pagado_en,confirmado_en,confirmado_por,creado_por)
			VALUES(?,?,?,'confirmado',?,?,?,?,?)`, orden, cuenta, canal, monto, pagadoEn, pagadoEn, actor, actor)
	}
	confirmarPago(crearCompra("banco", 2100, fecha), "banco", 2100, fecha)
	confirmarPago(crearCompra("simulado", 9800, fecha), "simulado", 9800, fecha)
	crearCompra("sin-pago", 7000, fecha)
	confirmarPago(crearCompra("incompleta", 3200, fecha), "banco", 1200, fecha)
	const fechaAnterior = "2084-01-22"
	dividida := crearCompra("pago-dividido", 4300, fechaAnterior)
	confirmarPago(dividida, "banco", 1000, fechaAnterior)
	confirmarPago(dividida, "banco", 1500, fecha)
	confirmarPago(dividida, "banco", 1800, fecha)
	pagoDevuelto := confirmarPago(crearCompra("con-devolucion", 5000, fecha), "banco", 5000, fecha)
	insertar(`INSERT INTO devoluciones_aridos(pago_id,monto_clp,estado,motivo,registrada_por,confirmada_en)
		VALUES(?,800,'confirmada','Prueba de devolución',?,?)`, pagoDevuelto, actor, fecha)

	despues := consultar("resumen", s.resumenFlujo)
	for i, campos := range []map[string]int64{
		{"ordenes": 5, "emitido_clp": 17300, "pagado_clp": 11600, "conciliado_clp": 0, "compras_pagadas": 2, "compras_simuladas": 1},
		{"ordenes": 1, "pagado_clp": 1000, "compras_pagadas": 0, "compras_simuladas": 0},
	} {
		for campo, diferencia := range campos {
			anterior, errA := strconv.ParseInt(fmt.Sprint(antes[i][campo]), 10, 64)
			actual, errD := strconv.ParseInt(fmt.Sprint(despues[i][campo]), 10, 64)
			if errA != nil || errD != nil || actual-anterior != diferencia {
				t.Errorf("%s/%s: de %v a %v, se esperaba un cambio de %d", despues[i]["periodo"], campo, antes[i][campo], despues[i][campo], diferencia)
			}
		}
	}
	for _, fila := range consultar("ordenes", s.listarFlujo) {
		if fila["folio"] == folio+"-simulado" && fila["marca_pago"] == "Pago simulado" {
			return
		}
	}
	t.Fatal("el pago simulado debe seguir identificado en el listado de compras")
}
