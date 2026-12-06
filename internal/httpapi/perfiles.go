package httpapi

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode"
)

const clavePerfil claveContexto = "perfil"

type perfil struct {
	ID    int64
	Roles []string
}

func (p perfil) permite(roles ...string) bool {
	for _, actual := range p.Roles {
		if actual == "administrador" {
			return true
		}
		for _, rol := range roles {
			if actual == rol {
				return true
			}
		}
	}
	return false
}

func perfilActual(r *http.Request) perfil {
	p, _ := r.Context().Value(clavePerfil).(perfil)
	return p
}

func cargarPerfil(ctx context.Context, tx *sql.Tx, id int64) (perfil, error) {
	p := perfil{ID: id, Roles: []string{}}
	rows, err := tx.QueryContext(ctx, "SELECT rol_codigo FROM usuarios_roles WHERE usuario_id=? ORDER BY rol_codigo", id)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var rol string
		if err = rows.Scan(&rol); err != nil {
			return p, err
		}
		p.Roles = append(p.Roles, rol)
	}
	return p, rows.Err()
}

func largoClaveValido(clave string) bool {
	return len(clave) >= 12 && len(clave) <= 256
}

func hashClave(clave string) (string, error) {
	sal := make([]byte, 16)
	if _, err := rand.Read(sal); err != nil {
		return "", err
	}
	hash, err := pbkdf2.Key(sha256.New, clave, sal, 600000, 32)
	if err != nil {
		return "", err
	}
	return "pbkdf2-sha256-600000$" + base64.RawStdEncoding.EncodeToString(append(sal, hash...)), nil
}

func validarClave(clave, guardada string) bool {
	formato, datos, _ := strings.Cut(guardada, "$")
	b, err := base64.RawStdEncoding.DecodeString(datos)
	if formato != "pbkdf2-sha256-600000" || err != nil || len(b) != 48 {
		return false
	}
	hash, err := pbkdf2.Key(sha256.New, clave, b[:16], 600000, 32)
	return err == nil && subtle.ConstantTimeCompare(hash, b[16:]) == 1
}

func correoValido(correo string) bool {
	direccion, err := mail.ParseAddress(correo)
	if err != nil || direccion.Address != correo || len(correo) > 254 {
		return false
	}
	// El dominio debe tener un punto y terminar en letras (por ejemplo gmail.com):
	// así «ana@gmail» o «ana@gmail.» se rechazan antes de que el correo rebote.
	_, dominio, _ := strings.Cut(correo, "@")
	punto := strings.LastIndexByte(dominio, '.')
	if punto <= 0 || len(dominio)-punto-1 < 2 || strings.Contains(dominio, "..") {
		return false
	}
	return !strings.ContainsFunc(dominio[punto+1:], func(c rune) bool { return !unicode.IsLetter(c) })
}

func tokenAleatorio() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b), err
}

func (s *Servidor) ingresarPerfil(w http.ResponseWriter, r *http.Request, entrada credenciales) bool {
	correo := strings.ToLower(strings.TrimSpace(entrada.Usuario))
	if !correoValido(correo) || len(entrada.Contrasena) > 256 {
		return false
	}
	var id int64
	var clave string
	ctx := r.Context()
	err := s.db.QueryRowContext(ctx, "SELECT id,clave_hash FROM usuarios WHERE correo=? AND activo=1", correo).Scan(&id, &clave)
	if err != nil || !validarClave(entrada.Contrasena, clave) {
		return false
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return true
	}
	defer tx.Rollback()
	// Confirma la contraseña y bloquea la cuenta hasta crear la sesión. Así un cambio
	// de permisos o contraseña puede revocar también cualquier sesión concurrente.
	var nombre string
	err = tx.QueryRowContext(ctx, "SELECT nombre FROM usuarios WHERE id=? AND activo=1 AND BINARY clave_hash=? FOR SHARE", id, clave).Scan(&nombre)
	if errors.Is(err, sql.ErrNoRows) {
		return false
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return true
	}
	p, err := cargarPerfil(ctx, tx, id)
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return true
	}
	token, err := tokenAleatorio()
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return true
	}
	token = "db." + token
	hash := sha256.Sum256([]byte(token))
	expira := time.Now().UTC().Add(12 * time.Hour)
	_, err = tx.ExecContext(ctx, "INSERT INTO sesiones_usuarios(token_hash,usuario_id,expira_en) VALUES(?,?,?)", hash[:], id, expira)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return true
	}
	s.cookieSesion(w, token, expira)
	escribirJSON(w, http.StatusOK, map[string]any{"autenticado": true, "usuario": correo, "nombre": nombre, "roles": p.Roles, "expiraEn": expira})
	return true
}

func (s *Servidor) cookieSesion(w http.ResponseWriter, token string, expira time.Time) {
	http.SetCookie(w, &http.Cookie{Name: nombreCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: s.cookieSegura, SameSite: http.SameSiteLaxMode, Expires: expira, MaxAge: int(time.Until(expira).Seconds())})
}

func (s *Servidor) autenticarPerfil(r *http.Request, token string) (*http.Request, error) {
	hash := sha256.Sum256([]byte(token))
	var p perfil
	var correo, nombre string
	var roles []byte
	err := s.db.QueryRowContext(r.Context(), `SELECT u.id,u.correo,u.nombre,
		COALESCE((SELECT JSON_ARRAYAGG(rol_codigo) FROM usuarios_roles WHERE usuario_id=u.id), JSON_ARRAY())
		FROM sesiones_usuarios x JOIN usuarios u ON u.id=x.usuario_id
		WHERE x.token_hash=? AND x.revocada_en IS NULL AND x.expira_en>UTC_TIMESTAMP(3) AND u.activo=1`, hash[:]).Scan(&p.ID, &correo, &nombre, &roles)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(roles, &p.Roles); err != nil {
		return r, err
	}
	slices.Sort(p.Roles)
	ctx := context.WithValue(r.Context(), claveUsuario, correo)
	ctx = context.WithValue(ctx, claveNombre, nombre)
	return r.WithContext(context.WithValue(ctx, clavePerfil, p)), nil
}

func (s *Servidor) soloHistorico(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := perfilActual(r)
		if !p.permite("mop") || (!p.permite() && r.Method != http.MethodGet) {
			escribirError(w, 403, "sin_permiso", "El perfil no tiene acceso a esta operación", nil)
			return
		}
		h(w, r)
	}
}

func verificarSolicitudHistorica(ctx context.Context, tx *sql.Tx, id int64) error {
	var vinculada bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM ordenes_pago_aridos WHERE solicitud_id=?)", id).Scan(&vinculada)
	if err == nil && vinculada {
		return conflicto("Esta compra se gestiona desde el flujo de ventas")
	}
	return err
}

var errSinPermiso = errors.New("sin permiso")
