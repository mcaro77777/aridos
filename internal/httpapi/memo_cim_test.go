package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"aridos/internal/seguridad"

	"github.com/go-sql-driver/mysql"
)

func TestPlazoRapaNui(t *testing.T) {
	// El memo de ejemplo se emitió el 01-12-2026 y vence el 15-12-2026: 15 días contando el de emisión.
	vence, hasta, err := plazoRapaNui("2026-12-01", diasVigenciaMemo)
	if err != nil || vence != "2026-12-15" {
		t.Fatalf("vigencia del memo: %s %v", vence, err)
	}
	// Rapa Nui está en UTC-5 en diciembre: el 16-12 a las 00:00 locales son las 05:00 UTC.
	if want := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC); !hasta.Equal(want) {
		t.Fatalf("fin de la vigencia: %s, se esperaba %s", hasta, want)
	}
	if vence, _, _ = plazoRapaNui("2026-12-07", diasPlazoRetiro); vence != "2026-12-27" {
		t.Fatalf("plazo de retiro: %s", vence)
	}
	if numeroMemoTexto(8, 2026) != "8/2026" || numeroMemoTexto(0, 2026) != "" {
		t.Fatal("número de memo")
	}
}

func TestMemoCIMMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_MUNICIPAL")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con migracion_memo_cim_aridos.sql")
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
	mop, atencion, operador := perfilQA("mop"), perfilQA("atencion_municipal"), perfilQA("operador_chancadora")
	planta := insertar("INSERT INTO plantas(codigo,nombre) VALUES(?,?)", "memo-"+sufijo, "Chancadora QA")
	insertar("INSERT INTO usuarios_plantas VALUES(?,?),(?,?)", mop.ID, planta, operador.ID, planta)
	arena := insertar("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',85000)", "a-"+sufijo, "Arena "+sufijo)
	gravilla := insertar("INSERT INTO materiales(codigo,nombre,unidad_medida,precio_unitario_actual_clp) VALUES(?,?,'m3',74000)", "g-"+sufijo, "Gravilla "+sufijo)
	insertar("INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3) VALUES(?,?,40),(?,?,40)", planta, arena, planta, gravilla)
	stock := func(material int64, fisico, reservado float64) {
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
	// El memo del ejemplo: 6 m³ de arena a $85.000 y 6 m³ de gravilla a $74.000, total $954.000.
	crear := func(op int, rut string) (string, error) {
		e := solicitudMunicipal{Operacion: fmt.Sprintf("00000000-0000-4000-9000-%012d", op), Planta: planta, RUT: rut,
			Nombre: "Hopu Manu Nicolás", Apellido: "Rapu Tuki", Correo: "vecino@example.test", Total: 954000,
			Lineas: []lineaSolicitudMunicipal{{Material: arena, Cantidad: 6}, {Material: gravilla, Cantidad: 6}}}
		if err := normalizarSolicitudMunicipal(&e); err != nil {
			return "", err
		}
		var folio string
		err := transaccion(func(tx *sql.Tx) error {
			f, err := registrarSolicitudMunicipal(ctx, tx, mop, e, modalidadMemoCIM)
			folio = f
			return err
		})
		return folio, err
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
	cim := func(folio string, e entradaCIM) error {
		return transaccion(func(tx *sql.Tx) error { return registrarCIM(ctx, tx, mop, folio, e) })
	}
	esperarConflicto := func(err error, texto string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), texto) {
			t.Fatalf("se esperaba un rechazo con %q y llegó %v", texto, err)
		}
	}
	hoy, _ := diaRapaNui(time.Now())
	diaHoy, _ := time.Parse(time.DateOnly, hoy)
	dia := func(n int) string { return diaHoy.AddDate(0, 0, n).Format(time.DateOnly) }
	const rut = "17.059.670-6"
	if _, err = db.Exec("INSERT INTO correlativos_memo_aridos(anio,ultimo) VALUES(?,7) ON DUPLICATE KEY UPDATE ultimo=GREATEST(ultimo,7)", diaHoy.Year()); err != nil {
		t.Fatal(err)
	}

	// 1. El MOP emite el memo: número correlativo, vigencia de 15 días y reserva.
	folio, err := crear(1, rut)
	if err != nil {
		t.Fatal(err)
	}
	f := detalle(folio)
	if f.Estado != "memo_emitido" || f.Modalidad != modalidadMemoCIM || f.NumeroMemo < 8 || f.Memo != numeroMemoTexto(f.NumeroMemo, int64(diaHoy.Year())) ||
		f.MemoVenceEn != dia(14) || f.Total != 954000 || f.Token != "" {
		t.Fatalf("memo emitido: %+v", f)
	}
	stock(arena, 40, 6)
	stock(gravilla, 40, 6)
	if repetido, e := crear(1, rut); e != nil || repetido != folio {
		t.Fatalf("reintento del mismo memo: %s %v", repetido, e)
	}
	// Condición IV: no se emite otro memo con uno vigente sin CIM.
	_, err = crear(2, rut)
	esperarConflicto(err, "vigente y sin CIM")
	otro, err := crear(3, "12.345.678-5")
	if err != nil {
		t.Fatal(err)
	}
	if detalle(otro).NumeroMemo != f.NumeroMemo+1 {
		t.Fatal("El número de memo no es correlativo")
	}
	// La lista de clientes del formulario trae cada RUT una vez, con sus datos del último trámite.
	{
		w := httptest.NewRecorder()
		s.clientesTramiteMunicipal(w, httptest.NewRequest("GET", "/api/tramites-municipales/clientes", nil))
		var clientes []clienteTramite
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &clientes) != nil {
			t.Fatalf("clientes: %d %s", w.Code, w.Body.String())
		}
		vistos := 0
		for _, c := range clientes {
			if c.RUT == "17059670-6" {
				vistos++
				if c.Nombre != "Hopu Manu Nicolás" || c.Apellido != "Rapu Tuki" || c.Correo != "vecino@example.test" {
					t.Fatalf("datos del cliente: %+v", c)
				}
			}
		}
		if vistos != 1 {
			t.Fatalf("el RUT debe aparecer una vez y aparece %d", vistos)
		}
	}
	// Los pasos de giro y Caja no aplican a los memos.
	err = transaccion(func(tx *sql.Tx) error {
		return s.registrarDocumentoMunicipal(ctx, tx, atencion, folio, "giro", documentoMunicipal{Giro: "G-" + sufijo})
	})
	esperarConflicto(err, "memo y CIM")

	// 2. El MOP registra el CIM con la fecha de retiro.
	folioCIM := "95" + sufijo[len(sufijo)-6:]
	bueno := entradaCIM{CIM: folioCIM, FechaPago: hoy, Monto: 954000, RUT: rut, FechaRetiro: dia(2), Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan  Pakarati"}
	for _, caso := range []struct {
		cambiar func(*entradaCIM)
		texto   string
	}{
		{func(e *entradaCIM) { e.RUT = "12.345.678-5" }, "no es el del memo"},
		{func(e *entradaCIM) { e.Monto = 1020000 }, "exactamente $954.000"},
		{func(e *entradaCIM) { e.Timbrado = false }, "timbre de agua"},
		{func(e *entradaCIM) { e.FechaPago = dia(1) }, "posterior a hoy"},
		{func(e *entradaCIM) { e.FechaPago = dia(-1) }, "anterior a la emisión"},
		{func(e *entradaCIM) { e.FechaRetiro = dia(-1) }, "fecha de retiro"},
		{func(e *entradaCIM) { e.FechaRetiro = dia(21) }, "plazo de 21 días"},
		{func(e *entradaCIM) { e.CIM = "" }, "folio del CIM no es válido"},
		{func(e *entradaCIM) { e.Patente = "B1" }, "patente del camión"},
		{func(e *entradaCIM) { e.Conductor = " " }, "conductor"},
	} {
		e := bueno
		caso.cambiar(&e)
		esperarConflicto(cim(folio, e), caso.texto)
	}
	if f = detalle(folio); f.Estado != "memo_emitido" {
		t.Fatalf("Un CIM rechazado cambió el memo: %+v", f)
	}
	for i := 0; i < 2; i++ {
		if err = cim(folio, bueno); err != nil {
			t.Fatal(err)
		}
	}
	f = detalle(folio)
	if f.Estado != "autorizado" || f.CIM != folioCIM || !f.CIMTimbrado || f.FechaRetiro != dia(2) || f.RetiroVenceEn != dia(20) ||
		f.Token == "" || f.FolioRetiro == "" || f.Comprobante != "CIM "+folioCIM || f.FechaPago != hoy ||
		f.PatenteRetiro != "BBBB12" || f.ConductorRetiro != "JUAN PAKARATI" {
		t.Fatalf("CIM registrado: %+v", f)
	}
	stock(arena, 40, 12)
	esperarConflicto(cim(folio, entradaCIM{CIM: "OTRO-1", FechaPago: hoy, Monto: 954000, RUT: rut, FechaRetiro: dia(2), Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan  Pakarati"}), "ya tiene registrado el CIM")
	// El mismo CIM no sirve para otro memo.
	esperarConflicto(cim(otro, entradaCIM{CIM: folioCIM, FechaPago: hoy, Monto: 954000, RUT: "12.345.678-5", FechaRetiro: dia(1), Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan  Pakarati"}), "ya está registrado en otro memo")
	// Condición IV: con material por retirar tampoco se emite otro memo.
	_, err = crear(4, rut)
	esperarConflicto(err, "todavía no retira 12 m³")
	// Búsqueda por folio CIM y por número de memo.
	for _, buscar := range []string{folioCIM, f.Memo, strconv.FormatInt(f.NumeroMemo, 10)} {
		var filas []tramiteMunicipal
		_ = transaccion(func(tx *sql.Tx) error {
			var e error
			filas, e = leerFilasMunicipales(ctx, tx, "(t.cim=? OR CONCAT(t.numero_memo,'/',t.anio_memo)=? OR CAST(t.numero_memo AS CHAR)=?)", []any{buscar, buscar, buscar}, 0)
			return e
		})
		if len(filas) != 1 || filas[0].Folio != folio {
			t.Fatalf("búsqueda %q: %+v", buscar, filas)
		}
	}

	// 3. La chancadora entrega con el CIM timbrado, la patente y el conductor que indica el cliente.
	carga := entradaEntregaRetiroQR{RUT: rut, IdentidadVerificada: true, FolioComprobante: folioCIM, Operacion: "00000000-0000-4000-9000-0000000000a1",
		Fecha: hoy, Conductor: "Juan  Pakarati", Patente: "bb-bb 12", Lineas: []lineaFlujo{{Material: arena, Cantidad: 6}}}
	sinPatente := carga
	sinPatente.Patente = "B1"
	esperarConflicto(s.registrarEntregaRetiroQR(ctx, operador, f.Token, sinPatente), "patente")
	otroFolio := carga
	otroFolio.FolioComprobante = "123"
	esperarConflicto(s.registrarEntregaRetiroQR(ctx, operador, f.Token, otroFolio), "no coinciden")
	for i := 0; i < 2; i++ {
		if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, carga); err != nil {
			t.Fatal(err)
		}
	}
	var conductor, patente string
	if err = db.QueryRow(`SELECT c.nombre,v.patente FROM viajes_aridos vi JOIN entregas e ON e.id=vi.entrega_id
		JOIN choferes c ON c.id=e.chofer_id JOIN vehiculos v ON v.id=e.vehiculo_id
		JOIN retiros_aridos re ON re.id=vi.retiro_id JOIN ordenes_pago_aridos o ON o.id=re.orden_id WHERE o.folio=?`, folio).Scan(&conductor, &patente); err != nil {
		t.Fatal(err)
	}
	if conductor != "Juan Pakarati" || patente != "BBBB12" {
		t.Fatalf("conductor y patente: %q %q", conductor, patente)
	}
	stock(arena, 34, 6)
	if detalle(folio).Estado != "parcial" {
		t.Fatal("Falta la entrega parcial")
	}
	// El plazo de 21 días vencido se ve en el estado y el MOP puede dar una nueva fecha.
	if _, err = db.Exec("UPDATE tramites_municipales_aridos SET retiro_vence_hasta=UTC_TIMESTAMP(3)-INTERVAL 1 HOUR WHERE cim=?", folioCIM); err != nil {
		t.Fatal(err)
	}
	if detalle(folio).Estado != "retiro_vencido" {
		t.Fatal("Falta el retiro vencido")
	}
	err = transaccion(func(tx *sql.Tx) error {
		return reprogramarRetiro(ctx, tx, mop, folio, entradaFechaRetiro{FechaRetiro: dia(3), Motivo: "Falla en la chancadora", Patente: "AB1234", Conductor: "Rosa Tuki"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if f = detalle(folio); f.Estado != "parcial" || f.FechaRetiro != dia(3) || f.RetiroVenceEn != dia(20) ||
		f.PatenteRetiro != "AB1234" || f.ConductorRetiro != "ROSA TUKI" {
		t.Fatalf("retiro reprogramado: %+v", f)
	}
	// Con la misma fecha solo cambia el camión y el plazo queda igual.
	if _, err = db.Exec("UPDATE tramites_municipales_aridos SET retiro_vence_en=? WHERE cim=?", dia(10), folioCIM); err != nil {
		t.Fatal(err)
	}
	err = transaccion(func(tx *sql.Tx) error {
		return reprogramarRetiro(ctx, tx, mop, folio, entradaFechaRetiro{FechaRetiro: dia(3), Motivo: "Cambio de camión", Patente: "CD5678", Conductor: "Ana Pate"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if f = detalle(folio); f.FechaRetiro != dia(3) || f.RetiroVenceEn != dia(10) || f.PatenteRetiro != "CD5678" || f.ConductorRetiro != "ANA PATE" {
		t.Fatalf("cambio de camión: %+v", f)
	}
	resto := carga
	resto.Operacion = "00000000-0000-4000-9000-0000000000a2"
	resto.Lineas = []lineaFlujo{{Material: gravilla, Cantidad: 6}}
	if err = s.registrarEntregaRetiroQR(ctx, operador, f.Token, resto); err != nil {
		t.Fatal(err)
	}
	if detalle(folio).Estado != "entregado" {
		t.Fatal("Falta el retiro completo")
	}
	stock(gravilla, 34, 6) // los 6 m³ de gravilla del otro memo siguen reservados
	// Con todo retirado ya puede pedir otro memo.
	siguiente, err := crear(5, rut)
	if err != nil {
		t.Fatal(err)
	}

	// 4. Un memo que vence sin CIM libera su material. Si el CIM se pagó a tiempo, vuelve a reservarse.
	if _, err = db.Exec("UPDATE tramites_municipales_aridos SET memo_vence_hasta=UTC_TIMESTAMP(3)-INTERVAL 1 HOUR WHERE orden_id=(SELECT id FROM ordenes_pago_aridos WHERE folio=?)", siguiente); err != nil {
		t.Fatal(err)
	}
	if detalle(siguiente).Estado != "memo_vencido" {
		t.Fatal("Falta el memo vencido")
	}
	stock(arena, 34, 12)
	if n, e := s.liberarMemosVencidos(ctx); e != nil || n < 1 {
		t.Fatalf("liberar memos vencidos: %d %v", n, e)
	}
	if n, e := s.liberarMemosVencidos(ctx); e != nil || n != 0 {
		t.Fatalf("la liberación se repitió: %d %v", n, e)
	}
	stock(arena, 34, 6)
	if f = detalle(siguiente); f.Estado != "memo_vencido" {
		t.Fatalf("memo vencido y liberado: %+v", f)
	}
	// Un memo vencido no bloquea pedir otro.
	if _, err = crear(6, rut); err != nil {
		t.Fatal(err)
	}
	stock(arena, 34, 12)
	// El pago se hizo dentro de la vigencia (hoy): el CIM se registra y el material vuelve a reservarse.
	if err = cim(siguiente, entradaCIM{CIM: "C-" + sufijo, FechaPago: hoy, Monto: 954000, RUT: rut, FechaRetiro: hoy, Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan  Pakarati"}); err != nil {
		t.Fatal(err)
	}
	if f = detalle(siguiente); f.Estado != "autorizado" {
		t.Fatalf("memo reactivado: %+v", f)
	}
	stock(arena, 34, 18)
	// Si el pago fue después del vencimiento, el CIM se rechaza.
	tarde, err := crear(7, "11.111.111-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE tramites_municipales_aridos SET memo_vence_en=?,memo_vence_hasta=UTC_TIMESTAMP(3)-INTERVAL 1 DAY WHERE orden_id=(SELECT id FROM ordenes_pago_aridos WHERE folio=?)", dia(-1), tarde); err != nil {
		t.Fatal(err)
	}
	esperarConflicto(cim(tarde, entradaCIM{CIM: "T-" + sufijo, FechaPago: hoy, Monto: 954000, RUT: "11.111.111-1", FechaRetiro: hoy, Timbrado: true, Patente: "bb-bb 12", Conductor: "Juan  Pakarati"}), "después del vencimiento")
	// Anular un memo sin CIM libera la reserva.
	if err = transaccion(func(tx *sql.Tx) error {
		return s.registrarDocumentoMunicipal(ctx, tx, mop, otro, "anular", documentoMunicipal{Motivo: "Desistimiento"})
	}); err != nil {
		t.Fatal(err)
	}
	if detalle(otro).Estado != "anulado" {
		t.Fatal("Falta la anulación del memo")
	}
}
