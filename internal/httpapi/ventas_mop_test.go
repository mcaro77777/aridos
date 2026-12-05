package httpapi

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestLeerFiltrosVentasMOP(t *testing.T) {
	filtros, invalido := leerFiltrosVentasMOP(url.Values{
		"offset": {"50"}, "limite": {"25"}, "fecha": {"2026-11-30"}, "fechaRetiro": {"2026-12-02"}, "monto": {"$1.250.000"},
		"orden": {"fechaRetiro"}, "direccion": {"asc"}, "etapa": {"pagadas"}, "simulado": {"0"}, "materialId": {"25"},
	})
	if invalido != "" || filtros.offset != 50 || filtros.limite != 25 || filtros.monto == nil || *filtros.monto != 1_250_000 ||
		filtros.orden != "fechaRetiro" || filtros.direccion != "ASC" || filtros.fecha != "2026-11-30" || filtros.fechaRetiro != "2026-12-02" || !filtros.ampliada ||
		filtros.etapa != "pagadas" || filtros.materialID != 25 || filtros.simulado == nil || *filtros.simulado {
		t.Fatalf("filtros incorrectos: %+v (%q)", filtros, invalido)
	}
	for _, caso := range []struct{ nombre, valor string }{
		{"offset", "-1"}, {"limite", "101"}, {"fecha", "2026-11-31"}, {"fechaRetiro", "2026-02-30"}, {"monto", "cien"},
		{"orden", "otra-columna"}, {"direccion", "cualquiera"}, {"folio", strings.Repeat("a", 255)},
		{"avance", "101"}, {"avance", "-1"}, {"avance", "50.5"}, {"estadoEntrega", "esto no es un estado"},
		{"etapa", "grupo desconocido"}, {"materialId", "0"}, {"materialId", "otro"}, {"simulado", "2"},
	} {
		if _, invalido := leerFiltrosVentasMOP(url.Values{caso.nombre: {caso.valor}}); invalido != caso.nombre {
			t.Errorf("campo inválido %q, recibido %q", caso.nombre, invalido)
		}
	}
}

func TestListadoVentasMOPMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_VENTAS_MOP")
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Skip("Requiere MySQL aislado con la migración de venta presencial")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	semilla := func(sentencia string, args ...any) int64 {
		t.Helper()
		resultado, err := db.ExecContext(ctx, sentencia, args...)
		if err != nil {
			t.Fatal(err)
		}
		id, err := resultado.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	prefijo, err := folioFlujo("VMOP")
	if err != nil {
		t.Fatal(err)
	}
	correoPortal := strings.ToLower(prefijo) + "@example.test"
	usuario := semilla("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", correoPortal, "Cuenta de prueba", "qa")
	cuenta := semilla(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta)
		VALUES(?,'Pruebas','Ficticio','corriente','0')`, prefijo)
	planta := semilla("INSERT INTO plantas(codigo,nombre) VALUES(?,'Planta de retiro QA')", prefijo)
	const dia = "2026-11-30 23:50:00"
	const fechaRetiro = "2026-12-02"
	huella := sha256.Sum256([]byte(prefijo))
	token := base64.RawURLEncoding.EncodeToString(huella[:])
	folio := func(numero int) string { return fmt.Sprintf("%s-%d", prefijo, numero) }
	for numero := 1; numero <= 3; numero++ {
		cliente := semilla("INSERT INTO solicitantes(nombre) VALUES(?)", fmt.Sprintf("Compradora de ensayo %d", numero))
		origen, contacto := "portal", ""
		if numero == 3 {
			origen, contacto = "ventanilla", "ana.presencial@example.test"
		}
		pedido := semilla("INSERT INTO pedidos_aridos(solicitante_id,origen,contacto,creado_por) VALUES(?,?,?,?)", cliente, origen, contacto, usuario)
		cotizacion := semilla(`INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por)
			VALUES(?,?,'aceptada',?)`, pedido, "C"+folio(numero), usuario)
		orden := semilla(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por,emitida_en)
			VALUES(?,?,?,?,'QA',?,?)`, folio(numero), cotizacion, cuenta, 10_000*numero, usuario, dia)
		semilla(`INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,orden_id,rut) VALUES(?,?,?,?,?)`,
			usuario, fmt.Sprintf("%036d", numero), huella[:], orden, "12345678-5")
		if numero == 3 {
			semilla(`INSERT INTO ventas_presenciales_aridos(orden_id,nombre,apellido,celular,correo,medio)
				VALUES(?,'Ana','Ríos','+56 9 1234 5678','ana.presencial@example.test','transferencia')`, orden)
		}
		if numero == 2 {
			semilla(`INSERT INTO control_retiros_aridos(orden_id,token,rut,simulado,creado_en) VALUES(?,?,?,0,?)`, orden, token, "12345678-5", dia)
		}
		if numero == 1 {
			retiro := semilla("INSERT INTO retiros_aridos(orden_id,autorizado_por) VALUES(?,?)", orden, usuario)
			semilla(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,pagado_en,confirmado_en,confirmado_por,creado_por)
				VALUES(?,?,'banco','confirmado',10000,?,?,?,?)`, orden, cuenta, dia, dia, usuario, usuario)
			digest := sha256.Sum256([]byte(folio(numero)))
			semilla(`INSERT INTO control_retiros_aridos(orden_id,token,rut,simulado,creado_en,planta_id,retiro_id,comprobante_folio,emitido_por,emitido_en,fecha_retiro)
				VALUES(?,?,?,0,?,?,?,?,?,?,?)`, orden, base64.RawURLEncoding.EncodeToString(digest[:]), "12345678-5", dia, planta, retiro,
				"RET-"+folio(numero), usuario, dia, fechaRetiro)
		}
	}
	s := &Servidor{db: db, logger: slog.Default()}
	listar := func(filtros url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/mop/ventas?"+filtros.Encode(), nil)
		w := httptest.NewRecorder()
		s.listarVentasMOP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("listado de %q falló: %d %s", filtros.Encode(), w.Code, w.Body.String())
		}
		return w
	}
	consultar := func(filtros url.Values) paginaVentasMOP {
		t.Helper()
		w := listar(filtros)
		var pagina paginaVentasMOP
		if err := json.Unmarshal(w.Body.Bytes(), &pagina); err != nil {
			t.Fatalf("listado inválido: %v", err)
		}
		return pagina
	}
	primera := consultar(url.Values{"folio": {prefijo}, "limite": {"2"}, "offset": {"0"}})
	if primera.Total != 3 || len(primera.Filas) != 2 || primera.Filas[0].Folio != folio(3) || primera.Filas[1].Folio != folio(2) {
		t.Fatalf("orden estable y total de primera página: %+v", primera)
	}
	if fila := primera.Filas[0]; fila.RUT == nil || *fila.RUT != "12345678-5" || fila.Celular == nil || *fila.Celular != "+56 9 1234 5678" ||
		fila.Correo == nil || *fila.Correo != "ana.presencial@example.test" || !fila.Presencial {
		t.Fatalf("faltan datos de la venta presencial: %+v", fila)
	}
	segunda := consultar(url.Values{"folio": {prefijo}, "limite": {"2"}, "offset": {"2"}})
	if segunda.Total != 3 || len(segunda.Filas) != 1 || segunda.Filas[0].Folio != folio(1) || segunda.Filas[0].Celular != nil ||
		segunda.Filas[0].Correo == nil || *segunda.Filas[0].Correo != correoPortal {
		t.Fatalf("página final o datos de cuenta desigual: %+v", segunda)
	}
	fuera := consultar(url.Values{"folio": {prefijo}, "offset": {"9"}})
	if fuera.Total != 3 || len(fuera.Filas) != 0 {
		t.Fatalf("una página vacía debe incluir el total filtrado: %+v", fuera)
	}
	varios := consultar(url.Values{
		"folio": {prefijo}, "cliente": {"rios"}, "rut": {"12.345.678-5"}, "celular": {"912345678"},
		"correo": {"presencial@"}, "estado": {"pendiente"}, "planta": {"por asignar"},
		"monto": {"$30.000"}, "fecha": {"2026-11-30"}, "orden": {"correo"}, "direccion": {"asc"},
	})
	if varios.Total != 1 || len(varios.Filas) != 1 || varios.Filas[0].Folio != folio(3) {
		t.Fatalf("los filtros deben combinarse antes de contar: %+v", varios)
	}
	ordenados := consultar(url.Values{"folio": {prefijo}, "orden": {"monto"}, "direccion": {"asc"}, "limite": {"1"}})
	if ordenados.Total != 3 || len(ordenados.Filas) != 1 || ordenados.Filas[0].Folio != folio(1) {
		t.Fatalf("orden ascendente de montos antes de paginar: %+v", ordenados)
	}
	for _, direccion := range []string{"asc", "desc"} {
		citas := consultar(url.Values{"folio": {prefijo}, "orden": {"fechaRetiro"}, "direccion": {direccion}})
		if citas.Total != 3 || len(citas.Filas) != 3 || citas.Filas[0].Folio != folio(1) || citas.Filas[0].FechaRetiro == nil ||
			*citas.Filas[0].FechaRetiro != fechaRetiro || citas.Filas[1].FechaRetiro != nil || citas.Filas[2].FechaRetiro != nil {
			t.Fatalf("los retiros sin fecha deben quedar al final en orden %s: %+v", direccion, citas)
		}
	}
	citas := consultar(url.Values{"folio": {prefijo}, "fechaRetiro": {fechaRetiro}, "estado": {"autorizado"}})
	if citas.Total != 1 || len(citas.Filas) != 1 || citas.Filas[0].Folio != folio(1) || citas.Filas[0].Estado != "autorizado" {
		t.Fatalf("el filtro de fecha de retiro y estado autorizado debe excluir otras ventas: %+v", citas)
	}
	qr := consultar(url.Values{"folio": {"https://aridos.example.test/retiro/" + token}, "limite": {"5"}})
	if qr.Total != 1 || len(qr.Filas) != 1 || qr.Filas[0].Folio != folio(2) || qr.Filas[0].Token != nil {
		t.Fatalf("el QR debe encontrar la venta sin entregar un token de retiro para una orden impaga: %+v", qr)
	}
	legado := listar(url.Values{"buscar": {folio(3)}}).Body.String()
	for _, reservado := range []string{`"rut":`, `"celular":`, `"correo":`, `"total":`, "ana.presencial@example.test"} {
		if strings.Contains(legado, reservado) {
			t.Fatalf("el listado legado no debe exponer contactos: %s", legado)
		}
	}
}
