package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-sql-driver/mysql"
)

func TestCorreosCompraAdministradosMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN_COPIAS")
	if dsn == "" {
		t.Skip("Requiere MySQL desechable con las migraciones de venta presencial y correos en copia")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil || cfg.DBName != "gestion_aridos_pruebas" {
		t.Fatal("La prueba de correos solo se ejecuta en gestion_aridos_pruebas")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	s := &Servidor{db: db, origenPermitido: "https://aridos.example.test"}
	folio, err := folioFlujo("CORREO-QA")
	if err != nil {
		t.Fatal(err)
	}
	sembrar := func(consulta string, args ...any) int64 {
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
	sembrar("UPDATE configuracion_correo_compra_aridos SET correos=NULL WHERE id=1")
	t.Setenv("ARIDOS_CORREOS_COPIA", "anterior@example.test")
	admin := sembrar("INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,'Funcionario de prueba','fixture')", strings.ToLower(folio)+"-mop@example.test")
	const ruta = "/api/administracion/correos-copia"
	llamar := func(metodo, rol, cuerpo string, manejador http.HandlerFunc) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
		r = r.WithContext(context.WithValue(r.Context(), clavePerfil, perfil{ID: admin, Roles: []string{rol}}))
		w := httptest.NewRecorder()
		manejador(w, r)
		return w
	}
	verificarConfig := func(w *httptest.ResponseRecorder, origen string, correos []string) {
		t.Helper()
		var config configuracionCopiasCompra
		err := json.Unmarshal(w.Body.Bytes(), &config)
		if w.Code != http.StatusOK || err != nil || !config.Disponible || config.Origen != origen ||
			config.Correos == nil || !slices.Equal(config.Correos, correos) {
			t.Fatalf("Configuración inesperada: %d, %s, %v", w.Code, w.Body.String(), err)
		}
	}
	if w := llamar(http.MethodGet, "mop", "", s.listarCorreosCopia); w.Code != http.StatusForbidden {
		t.Fatalf("Solo Administración puede consultar las copias: %d", w.Code)
	}
	verificarConfig(llamar(http.MethodGet, "administrador", "", s.listarCorreosCopia), "entorno", []string{"anterior@example.test"})
	const correoCliente = "comprador@example.test"
	const correoCopia = "operaciones@example.test"
	const cambio = `{"correos":["comprador@example.test"," OPERACIONES@example.test ","operaciones@example.test"],"anteriores":["anterior@example.test"]}`
	if w := llamar(http.MethodPut, "mop", cambio, s.actualizarCorreosCopia); w.Code != http.StatusForbidden {
		t.Fatalf("Solo Administración puede guardar copias: %d", w.Code)
	}
	verificarConfig(llamar(http.MethodPut, "administrador", cambio, s.actualizarCorreosCopia), "administracion", []string{correoCliente, correoCopia})
	if w := llamar(http.MethodPut, "administrador", cambio, s.actualizarCorreosCopia); w.Code != http.StatusConflict {
		t.Fatalf("Debía rechazar una edición desactualizada: %d", w.Code)
	}
	if w := llamar(http.MethodPut, "administrador", `{"correos":["MOP <a@example.test>"],"anteriores":[]}`, s.actualizarCorreosCopia); w.Code != http.StatusBadRequest {
		t.Fatalf("Debía rechazar un correo con formato inválido: %d", w.Code)
	}
	var cambios int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM auditoria_aridos
		WHERE entidad='correo_compra' AND accion='actualizar-correos-copia' AND usuario_id=?`, admin).Scan(&cambios); err != nil || cambios != 1 {
		t.Fatalf("Cambio de copias sin autor o duplicado: %d (%v)", cambios, err)
	}
	cliente := sembrar("INSERT INTO solicitantes(nombre) VALUES('Comprador sin cuenta')")
	cuenta := sembrar(`INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa)
		VALUES(?,'Ficticio','QA','corriente','1',1)`, folio)
	for i, caso := range []struct {
		medio, canal string
		simulado     bool
		copias       []string
	}{
		{"transferencia", "banco", false, []string{correoCopia}},
		{"tarjeta", "simulado", true, []string{correoCopia}},
		{"tarjeta", "simulado", true, []string{}},
	} {
		if i == 2 {
			cambio := `{"correos":[],"anteriores":["comprador@example.test","operaciones@example.test"]}`
			verificarConfig(llamar(http.MethodPut, "administrador", cambio, s.actualizarCorreosCopia), "administracion", []string{})
		}
		t.Run(fmt.Sprintf("%s_%d", caso.medio, i), func(t *testing.T) {
			identificador := fmt.Sprintf("%s-%d", folio, i)
			pedido := sembrar("INSERT INTO pedidos_aridos(solicitante_id,origen,creado_por) VALUES(?,'ventanilla',?)", cliente, admin)
			cotizacion := sembrar(`INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_por,emitida_en)
				VALUES(?,?,'aceptada',?,UTC_TIMESTAMP(3))`, pedido, identificador, admin)
			orden := sembrar(`INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por)
				VALUES(?,?,?,28000,'Prueba',?)`, identificador, cotizacion, cuenta, admin)
			sembrar(`INSERT INTO compras_directas_aridos(usuario_id,operacion,huella,orden_id,rut)
				VALUES(?,?,UNHEX(REPEAT('00',32)),?,'11111111-1')`, admin, fmt.Sprintf("a9c7754c-2598-485c-8d0e-%012d", i), orden)
			sembrar(`INSERT INTO ventas_presenciales_aridos(orden_id,nombre,apellido,celular,correo,medio)
				VALUES(?,'Cliente','Sintético','+56912345678',?,?)`, orden, correoCliente, caso.medio)
			sembrar(`INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,monto_clp,estado,pagado_en,
				confirmado_en,confirmado_por,creado_por) VALUES(?,?,?,28000,'confirmado',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),?,?)`,
				orden, cuenta, caso.canal, admin, admin)
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			token, err := registrarRetiroDigital(ctx, tx, orden, "11111111-1", caso.simulado)
			if err == nil {
				err = s.encolarCorreoCompra(ctx, tx, orden)
			}
			if err == nil {
				err = tx.Commit()
			}
			if err != nil {
				t.Fatal(err)
			}
			sembrar("UPDATE correos_compra_aridos SET siguiente_intento_en='1000-01-01' WHERE orden_id=?", orden)
			var destinos []string
			var mensaje []byte
			enviar := func(_ context.Context, correos []string, cuerpo []byte) error {
				destinos, mensaje = correos, cuerpo
				return nil
			}
			c := correoCompraConfig{simulado: caso.simulado, smtp: configRegistroSMTP{remitente: "remitente@example.test"}}
			procesado, err := s.procesarSiguienteCorreoCompra(ctx, c, enviar)
			if err != nil || !procesado || !slices.Equal(destinos, append([]string{correoCliente}, caso.copias...)) {
				t.Fatalf("Destinatarios incorrectos para pago %s: %v (%v)", caso.canal, destinos, err)
			}
			correo, err := mail.ReadMessage(bytes.NewReader(mensaje))
			texto := bytes.ReplaceAll(mensaje, []byte("=\r\n"), nil)
			if err != nil || correo.Header.Get("To") != correoCliente || correo.Header.Get("Cc") != strings.Join(caso.copias, ", ") ||
				!bytes.Contains(mensaje, []byte("Content-Type: image/png")) || !bytes.Contains(mensaje, []byte("Content-Type: application/pdf")) ||
				!bytes.Contains(texto, []byte(token)) || !bytes.Contains(texto, []byte("para el personal del MOP")) {
				t.Fatalf("Comprobante por correo inválido para %s: %v", caso.canal, err)
			}
			var enviado bool
			if err := db.QueryRowContext(ctx, "SELECT enviado_en IS NOT NULL FROM correos_compra_aridos WHERE orden_id=?", orden).Scan(&enviado); err != nil || !enviado {
				t.Fatalf("El comprobante debe quedar marcado como enviado: %v", err)
			}
		})
	}
}
