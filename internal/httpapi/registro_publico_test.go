package httpapi

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRegistroPublicoConfiguracion(t *testing.T) {
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "1")
	t.Setenv("ARIDOS_SMTP_HOST", "smtp.example.test")
	t.Setenv("ARIDOS_SMTP_PUERTO", "")
	t.Setenv("ARIDOS_SMTP_TLS", "")
	t.Setenv("ARIDOS_SMTP_USUARIO", "registro@example.test")
	t.Setenv("ARIDOS_SMTP_CLAVE", "clave de pruebas")
	t.Setenv("ARIDOS_SMTP_REMITENTE", "registro@example.test")
	s := &Servidor{origenPermitido: "https://aridos.example.test"}
	config, _, habilitado := s.configRegistroPublico()
	if !habilitado || config.tlsModo != "starttls" || config.puerto != "587" {
		t.Fatal("configuración STARTTLS predeterminada no disponible")
	}
	t.Setenv("ARIDOS_SMTP_PUERTO", "465")
	config, _, habilitado = s.configRegistroPublico()
	if !habilitado || config.tlsModo != "implicito" {
		t.Fatal("configuración TLS implícito no disponible")
	}
	s.origenPermitido = "http://aridos.example.test"
	if _, _, habilitado = s.configRegistroPublico(); habilitado {
		t.Fatal("registro habilitado sin HTTPS")
	}
	s.origenPermitido = "https://aridos.example.test"
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "")
	if _, _, habilitado = s.configRegistroPublico(); habilitado {
		t.Fatal("registro habilitado sin activación explícita")
	}
}

func TestCupoRegistroPublico(t *testing.T) {
	cupo := cupoRegistroPublico{}
	ahora := time.Now()
	if !cupo.tomar("192.0.2.1:9001", ahora, 1, 2) || cupo.tomar("192.0.2.1:9002", ahora, 1, 2) {
		t.Fatal("el cupo por IP se debe compartir entre puertos")
	}
	if !cupo.tomar("192.0.2.2:9001", ahora, 1, 2) || cupo.tomar("192.0.2.3:9001", ahora, 1, 2) {
		t.Fatal("el cupo global se debe compartir entre conexiones")
	}
	if !cupo.tomar("192.0.2.1:9003", ahora.Add(time.Hour), 1, 2) {
		t.Fatal("el cupo debe renovarse al finalizar la hora")
	}
}

func TestEstadoRegistroPublicoSinSMTP(t *testing.T) {
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "1")
	t.Setenv("ARIDOS_SMTP_HOST", "")
	s := &Servidor{}
	for _, caso := range []struct {
		modo, esperado string
		habilitado     bool
	}{
		{"", "directo", true},
		{"directo", "directo", true},
		{"correo", "correo", false},
		{"no-admitido", "", false},
	} {
		t.Setenv("ARIDOS_REGISTRO_MODO", caso.modo)
		w := httptest.NewRecorder()
		s.estadoRegistroPublico(w, httptest.NewRequest(http.MethodGet, "/api/auth/registro", nil))
		var respuesta struct {
			Habilitado              bool   `json:"habilitado"`
			Modo                    string `json:"modo"`
			CompraDirectaHabilitada *bool  `json:"compraDirectaHabilitada"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &respuesta); err != nil || w.Code != http.StatusOK || respuesta.Habilitado != caso.habilitado || respuesta.Modo != caso.esperado || respuesta.CompraDirectaHabilitada == nil || *respuesta.CompraDirectaHabilitada {
			t.Fatalf("modo %q: estado %d, respuesta %s", caso.modo, w.Code, w.Body.String())
		}
	}
}

func TestRegistroPublicoMySQL(t *testing.T) {
	dsn := os.Getenv("ARIDOS_TEST_DSN")
	if dsn == "" {
		t.Skip("Requiere MySQL aislado con la migración de registro aplicada")
	}
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "1")
	t.Setenv("ARIDOS_SMTP_HOST", "smtp.example.test")
	t.Setenv("ARIDOS_SMTP_PUERTO", "587")
	t.Setenv("ARIDOS_SMTP_TLS", "starttls")
	t.Setenv("ARIDOS_SMTP_USUARIO", "registro@example.test")
	t.Setenv("ARIDOS_SMTP_CLAVE", "clave de pruebas")
	t.Setenv("ARIDOS_SMTP_REMITENTE", "registro@example.test")
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Servidor{db: db, origenPermitido: "https://aridos.example.test", usuarioAdministrador: "admin-registro@example.test", logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	entrada := solicitudRegistroPublico{
		Nombre: "Cliente de registro público QA",
		Correo: fmt.Sprintf("registro-%d@example.test", time.Now().UnixNano()),
	}
	res, err := db.ExecContext(t.Context(), "INSERT INTO solicitantes(nombre,tipo) VALUES(?,'persona')", entrada.Nombre)
	if err != nil {
		t.Fatal(err)
	}
	historico, err := res.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	preparar := func() string {
		t.Helper()
		token, err := s.prepararRegistroPublico(t.Context(), entrada)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	token := preparar()
	if token == "" || preparar() != "" {
		t.Fatal("se debe emitir un solo enlace en la ventana de reenvío")
	}
	const clave = "Clave única de registro QA"
	confirmar := func(esperado int) {
		t.Helper()
		body := fmt.Sprintf(`{"token":%q,"contrasena":%q}`, token, clave)
		r := httptest.NewRequest(http.MethodPost, "/api/auth/registro/confirmar", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.confirmarRegistroPublico(w, r)
		if w.Code != esperado {
			t.Fatalf("confirmación: esperado %d, recibido %d: %s", esperado, w.Code, w.Body.String())
		}
	}
	_, err = db.ExecContext(t.Context(), `
		UPDATE registros_clientes_pendientes
		SET solicitado_en=UTC_TIMESTAMP(3)-INTERVAL 31 MINUTE, expira_en=UTC_TIMESTAMP(3)-INTERVAL 1 MINUTE
		WHERE correo=?`, entrada.Correo)
	if err != nil {
		t.Fatal(err)
	}
	confirmar(http.StatusBadRequest)
	vencido := token
	token = preparar()
	if token == "" || token == vencido {
		t.Fatal("se debe emitir un nuevo enlace después del vencimiento")
	}
	confirmar(http.StatusOK)
	confirmar(http.StatusBadRequest)
	if preparar() != "" {
		t.Fatal("una cuenta existente no puede volver a registrarse")
	}
	var claveHash, rol, nombre string
	var ficha, vinculos int64
	err = db.QueryRowContext(t.Context(), `
		SELECT u.clave_hash, r.rol_codigo, s.id, s.nombre,
		       (SELECT COUNT(*) FROM usuarios_solicitantes WHERE usuario_id=u.id)
		FROM usuarios u
		JOIN usuarios_roles r ON r.usuario_id=u.id
		JOIN usuarios_solicitantes v ON v.usuario_id=u.id
		JOIN solicitantes s ON s.id=v.solicitante_id
		WHERE u.correo=?`, entrada.Correo).Scan(&claveHash, &rol, &ficha, &nombre, &vinculos)
	if err != nil {
		t.Fatal(err)
	}
	if !validarClave(clave, claveHash) || rol != "cliente" || ficha == historico || nombre != entrada.Nombre || vinculos != 1 {
		t.Fatal("la cuenta debe tener su propia ficha con rol cliente y contraseña válida")
	}
}
