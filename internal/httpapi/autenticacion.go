package httpapi

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strings"
	"time"

	"aridos/internal/seguridad"
)

type claveContexto string

const claveUsuario claveContexto = "usuario"
const claveNombre claveContexto = "nombre"

type credenciales struct {
	Usuario    string `json:"usuario"`
	Contrasena string `json:"contrasena"`
}

func (s *Servidor) iniciarSesion(w http.ResponseWriter, r *http.Request) {
	var entrada credenciales
	if !leerJSON(w, r, &entrada) {
		return
	}
	usuarioValido := seguridad.CredencialesIguales(strings.TrimSpace(entrada.Usuario), s.usuarioAdministrador)
	claveValida := seguridad.CredencialesIguales(entrada.Contrasena, s.claveAdministrador)
	if !usuarioValido || !claveValida {
		if s.ingresarPerfil(w, r, entrada) {
			return
		}
		time.Sleep(150 * time.Millisecond)
		escribirError(w, http.StatusUnauthorized, "credenciales_invalidas", "Usuario o contrasena incorrectos", nil)
		return
	}
	token, expira, err := s.sesiones.Crear(s.usuarioAdministrador)
	if err != nil {
		s.logger.Error("crear sesion", "error", err)
		escribirError(w, http.StatusInternalServerError, "error_interno", "No fue posible iniciar sesion", nil)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: nombreCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: s.cookieSegura, SameSite: http.SameSiteLaxMode,
		Expires: expira, MaxAge: int(time.Until(expira).Seconds()),
	})
	escribirJSON(w, http.StatusOK, map[string]any{"autenticado": true, "usuario": s.usuarioAdministrador, "roles": []string{"administrador"}, "expiraEn": expira})
}

func (s *Servidor) cerrarSesion(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(nombreCookie); err == nil && strings.HasPrefix(cookie.Value, "db.") {
		hash := sha256.Sum256([]byte(cookie.Value))
		if _, err := s.db.ExecContext(r.Context(), "UPDATE sesiones_usuarios SET revocada_en=UTC_TIMESTAMP(3) WHERE token_hash=?", hash[:]); err != nil {
			errorBaseDatos(w, s.logger, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name: nombreCookie, Value: "", Path: "/", HttpOnly: true,
		Secure: s.cookieSegura, SameSite: http.SameSiteLaxMode,
		Expires: time.Unix(1, 0), MaxAge: -1,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Servidor) sesionActual(w http.ResponseWriter, r *http.Request) {
	usuario, _ := r.Context().Value(claveUsuario).(string)
	nombre, _ := r.Context().Value(claveNombre).(string)
	escribirJSON(w, http.StatusOK, map[string]any{"autenticado": true, "usuario": usuario, "nombre": nombre, "roles": perfilActual(r).Roles})
}

func (s *Servidor) autenticar(siguiente http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(nombreCookie)
		if err != nil {
			escribirError(w, http.StatusUnauthorized, "sesion_requerida", "Debe iniciar sesion", nil)
			return
		}
		if strings.HasPrefix(cookie.Value, "db.") {
			req, err := s.autenticarPerfil(r, cookie.Value)
			if err != nil {
				escribirError(w, 401, "sesion_invalida", "La sesión no es válida o venció", nil)
				return
			}
			siguiente.ServeHTTP(w, req)
			return
		}
		usuario, err := s.sesiones.Validar(cookie.Value)
		if err != nil || !seguridad.CredencialesIguales(usuario, s.usuarioAdministrador) {
			escribirError(w, http.StatusUnauthorized, "sesion_invalida", "La sesion no es valida o vencio", nil)
			return
		}
		p, err := s.perfilAdministradorConfigurado(r.Context())
		if err != nil {
			s.logger.Error("no se encontró la identidad del administrador", "error", err)
			escribirError(w, http.StatusServiceUnavailable, "identidad_no_disponible", "No fue posible registrar la identidad del administrador. Intenta nuevamente.", nil)
			return
		}
		ctx := context.WithValue(r.Context(), claveUsuario, usuario)
		ctx = context.WithValue(ctx, claveNombre, usuario)
		ctx = context.WithValue(ctx, clavePerfil, p)
		siguiente.ServeHTTP(w, r.WithContext(ctx))
	})
}
