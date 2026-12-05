package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-sql-driver/mysql"
)

const duracionRegistroPublico = 30 * time.Minute
const esperaReenvioRegistroPublico = 5 * time.Minute
const altaDirecta = "directo"
const altaPorCorreo = "correo"

type solicitudRegistroPublico struct {
	Nombre     string `json:"nombre"`
	Correo     string `json:"correo"`
	Contrasena string `json:"contrasena,omitempty"`
}

type confirmacionRegistroPublico struct {
	Token      string `json:"token"`
	Contrasena string `json:"contrasena"`
}

type cupoRegistroPublico struct {
	mu      sync.Mutex
	ventana time.Time
	total   int
	ips     map[string]int
}

var cupoSolicitudesRegistro = cupoRegistroPublico{}
var cupoConfirmacionesRegistro = cupoRegistroPublico{}
var enviosRegistro = make(chan struct{}, 8)
var ultimoExpurgoRegistro atomic.Int64

// Se limita por conexión y en total por proceso para no confiar en cabeceras
// de dirección que pueden provenir del cliente. El límite de reenvío por
// correo se mantiene además en MySQL entre reinicios y réplicas.
func (c *cupoRegistroPublico) tomar(direccion string, ahora time.Time, porIP, global int) bool {
	host, _, err := net.SplitHostPort(direccion)
	if err != nil {
		host = direccion
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ventana.IsZero() || ahora.Sub(c.ventana) >= time.Hour {
		c.ventana = ahora
		c.total = 0
		c.ips = make(map[string]int)
	}
	if c.total >= global || c.ips[host] >= porIP {
		return false
	}
	c.ips[host]++
	c.total++
	return true
}

func (s *Servidor) configRegistroPublico() (configRegistroSMTP, string, bool) {
	if s.modoPruebas {
		return configRegistroSMTP{}, "", false
	}
	config, ok := cargarRegistroSMTP()
	if !ok {
		return config, "", false
	}
	base, err := url.Parse(s.origenPermitido)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" ||
		base.User != nil || base.Path != "" || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return config, "", false
	}
	return config, base.String(), true
}

func modoRegistroPublico() string {
	if os.Getenv("ARIDOS_REGISTRO_PUBLICO") != "1" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ARIDOS_REGISTRO_MODO"))) {
	case "", altaDirecta:
		return altaDirecta
	case altaPorCorreo:
		return altaPorCorreo
	default:
		return ""
	}
}

func (s *Servidor) modoRegistroPublico() string {
	if s.modoPruebas && os.Getenv("ARIDOS_REGISTRO_PUBLICO") == "1" {
		return altaDirecta
	}
	return modoRegistroPublico()
}

func (s *Servidor) estadoRegistroPublico(w http.ResponseWriter, _ *http.Request) {
	modo := s.modoRegistroPublico()
	habilitado := modo != ""
	if modo == altaPorCorreo {
		_, _, habilitado = s.configRegistroPublico()
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, struct {
		CompraDirectaHabilitada bool   `json:"compraDirectaHabilitada"`
		Habilitado              bool   `json:"habilitado"`
		Modo                    string `json:"modo,omitempty"`
	}{CompraDirectaHabilitada: s.compraDirecta, Habilitado: habilitado, Modo: modo})
}

func (s *Servidor) solicitarRegistroPublico(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	modo := s.modoRegistroPublico()
	var config configRegistroSMTP
	var origen string
	habilitado := modo != ""
	if modo == altaPorCorreo {
		config, origen, habilitado = s.configRegistroPublico()
	}
	if !habilitado {
		escribirError(w, http.StatusServiceUnavailable, "registro_no_disponible", "El registro en línea no está disponible. Puedes solicitar áridos en ventanilla.", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var entrada solicitudRegistroPublico
	if !leerJSON(w, r, &entrada) {
		return
	}
	entrada.Nombre = strings.TrimSpace(entrada.Nombre)
	entrada.Correo = strings.ToLower(strings.TrimSpace(entrada.Correo))
	if validarLargo("Nombre", entrada.Nombre, 2, 255) != nil ||
		strings.ContainsAny(entrada.Nombre, "\x00\r\n") ||
		strings.ContainsAny(entrada.Correo, "\x00\r\n") || !correoValido(entrada.Correo) {
		escribirError(w, http.StatusBadRequest, "registro_invalido", "Ingresa un nombre y un correo válido.", nil)
		return
	}
	if !cupoSolicitudesRegistro.tomar(r.RemoteAddr, time.Now(), 120, 600) {
		escribirError(w, http.StatusTooManyRequests, "registro_limitado", "Espera un momento antes de volver a intentar el registro.", nil)
		return
	}
	if modo == altaDirecta {
		s.registrarClienteDirecto(w, r, entrada)
		return
	}
	select {
	case enviosRegistro <- struct{}{}:
	default:
		escribirError(w, http.StatusServiceUnavailable, "registro_ocupado", "Inténtalo de nuevo en unos segundos.", nil)
		return
	}
	envioEnCurso := false
	defer func() {
		if !envioEnCurso {
			<-enviosRegistro
		}
	}()

	token, err := s.prepararRegistroPublico(r.Context(), entrada)
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	s.expurgarRegistrosVencidos(r.Context(), time.Now())
	if token != "" {
		enlace := origen + "/registro?token=" + url.QueryEscape(token)
		// El servidor SMTP puede tardar más en responder que la API. La respuesta
		// al navegador es la misma si el correo ya tiene una cuenta.
		envioEnCurso = true
		go func() {
			defer func() { <-enviosRegistro }()
			if err := config.enviar(context.Background(), entrada.Correo, enlace); err != nil {
				s.logger.Error("no se pudo entregar el correo de registro", "etapa", err.Error())
			}
		}()
	}
	escribirJSON(w, http.StatusAccepted, map[string]bool{"solicitado": true})
}

func (s *Servidor) expurgarRegistrosVencidos(ctx context.Context, ahora time.Time) {
	ultimo := ultimoExpurgoRegistro.Load()
	if ahora.Unix()-ultimo < 60 || !ultimoExpurgoRegistro.CompareAndSwap(ultimo, ahora.Unix()) {
		return
	}
	// Mantiene acotada la eliminación por solicitud e ignora los enlaces vigentes.
	ctx, cancelar := context.WithTimeout(ctx, time.Second)
	defer cancelar()
	if _, err := s.db.ExecContext(ctx, `
		DELETE FROM registros_clientes_pendientes WHERE expira_en<=UTC_TIMESTAMP(3)
		ORDER BY expira_en LIMIT 200`); err != nil {
		s.logger.Warn("no se pudieron eliminar los registros de clientes vencidos")
	}
}

func (s *Servidor) prepararRegistroPublico(ctx context.Context, entrada solicitudRegistroPublico) (string, error) {
	if strings.EqualFold(s.usuarioAdministrador, entrada.Correo) {
		return "", nil
	}
	token, err := tokenAleatorio()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(token))
	ahora := time.Now().UTC().Truncate(time.Millisecond)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	// La fila por correo serializa reenvíos simultáneos sin exponer un token
	// distinto cuando todavía se puede usar el último.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO registros_clientes_pendientes(correo,nombre,token_hash,solicitado_en,expira_en)
		SELECT ?,?,?,?,?
		WHERE NOT EXISTS(SELECT 1 FROM usuarios WHERE correo=?)
		ON DUPLICATE KEY UPDATE correo=registros_clientes_pendientes.correo`,
		entrada.Correo, entrada.Nombre, hash[:], ahora, ahora.Add(duracionRegistroPublico), entrada.Correo)
	if err != nil {
		return "", err
	}

	var actual []byte
	var solicitado time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT token_hash,solicitado_en FROM registros_clientes_pendientes
		WHERE correo=? FOR UPDATE`, entrada.Correo).Scan(&actual, &solicitado)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	var existe bool
	err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usuarios WHERE correo=?)", entrada.Correo).Scan(&existe)
	if err != nil || existe {
		return "", err
	}

	if !bytes.Equal(actual, hash[:]) {
		if ahora.Sub(solicitado) < esperaReenvioRegistroPublico {
			return "", nil
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE registros_clientes_pendientes
			SET nombre=?,token_hash=?,solicitado_en=?,expira_en=? WHERE correo=?`,
			entrada.Nombre, hash[:], ahora, ahora.Add(duracionRegistroPublico), entrada.Correo)
		if err != nil {
			return "", err
		}
	}
	if err = tx.Commit(); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Servidor) confirmarRegistroPublico(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if modoRegistroPublico() == "" {
		escribirError(w, http.StatusServiceUnavailable, "registro_no_disponible", "El registro en línea no está disponible.", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var entrada confirmacionRegistroPublico
	if !leerJSON(w, r, &entrada) {
		return
	}
	if !contrasenaRegistroValida(entrada.Contrasena) {
		escribirError(w, http.StatusBadRequest, "clave_invalida", "Elige una contraseña de al menos 12 caracteres.", nil)
		return
	}
	// 32 bytes de entropía, codificados como un segmento de URL.
	if len(entrada.Token) != base64.RawURLEncoding.EncodedLen(32) {
		responderEnlaceRegistroInvalido(w)
		return
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(entrada.Token); err != nil {
		responderEnlaceRegistroInvalido(w)
		return
	}
	if !cupoConfirmacionesRegistro.tomar(r.RemoteAddr, time.Now(), 180, 900) {
		escribirError(w, http.StatusTooManyRequests, "registro_limitado", "Espera un momento antes de volver a activar tu cuenta.", nil)
		return
	}

	hash := sha256.Sum256([]byte(entrada.Token))
	var existe bool
	err := s.db.QueryRowContext(r.Context(), `
		SELECT EXISTS(SELECT 1 FROM registros_clientes_pendientes WHERE token_hash=? AND expira_en>UTC_TIMESTAMP(3))`, hash[:]).Scan(&existe)
	if err == nil && !existe {
		responderEnlaceRegistroInvalido(w)
		return
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	clave, err := hashClave(entrada.Contrasena)
	if err == nil {
		err = s.activarRegistroPublico(r.Context(), hash[:], clave)
	}
	if errors.Is(err, sql.ErrNoRows) {
		responderEnlaceRegistroInvalido(w)
		return
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]bool{"activado": true})
}

func responderEnlaceRegistroInvalido(w http.ResponseWriter) {
	escribirError(w, http.StatusBadRequest, "enlace_invalido", "El enlace venció o ya se usó. Vuelve al registro o inicia sesión si ya activaste tu cuenta.", nil)
}

func (s *Servidor) activarRegistroPublico(ctx context.Context, tokenHash []byte, claveHash string) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var correo, nombre string
	err = tx.QueryRowContext(ctx, `
		SELECT correo,nombre FROM registros_clientes_pendientes
		WHERE token_hash=? AND expira_en>UTC_TIMESTAMP(3) FOR UPDATE`, tokenHash).Scan(&correo, &nombre)
	if err != nil {
		return err
	}
	if strings.EqualFold(s.usuarioAdministrador, correo) {
		return sql.ErrNoRows
	}

	err = crearCuentaClientePublica(ctx, tx, correo, nombre, claveHash, "registro_publico")
	if duplicadoRegistro(err) {
		// Si el correo fue dado de alta antes de la confirmación, este enlace
		// no le otorga ningún derecho sobre la cuenta preexistente.
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM registros_clientes_pendientes WHERE token_hash=?", tokenHash); err != nil {
		return err
	}
	return tx.Commit()
}

func crearCuentaClientePublica(ctx context.Context, tx *sql.Tx, correo, nombre, claveHash, accion string) error {
	usuario, err := insertarID(ctx, tx, "INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", correo, nombre, claveHash)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO usuarios_roles(usuario_id,rol_codigo) VALUES(?,'cliente')", usuario); err != nil {
		return err
	}
	solicitante, err := crearFichaClienteParaUsuario(ctx, tx, usuario, nombre)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO auditoria_aridos(usuario_id,origen,entidad,entidad_id,accion)
		VALUES(?,'usuario','cliente',?,?)`, usuario, solicitante, accion)
	return err
}

func crearFichaClienteParaUsuario(ctx context.Context, tx *sql.Tx, usuario int64, nombre string) (int64, error) {
	solicitante, err := insertarID(ctx, tx, "INSERT INTO solicitantes(nombre,tipo) VALUES(?,'persona')", nombre)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?)`,
		usuario, solicitante, usuario)
	return solicitante, err
}

func duplicadoRegistro(err error) bool {
	var duplicado *mysql.MySQLError
	return errors.As(err, &duplicado) && duplicado.Number == 1062
}

func contrasenaRegistroValida(clave string) bool {
	return len(clave) >= 12 && len(clave) <= 256 && strings.TrimSpace(clave) != ""
}
