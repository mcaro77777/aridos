package httpapi

import (
	"database/sql"
	"net/http"
	"strings"
)

var altasDirectasEnCurso = make(chan struct{}, 8)

func (s *Servidor) registrarClienteDirecto(w http.ResponseWriter, r *http.Request, entrada solicitudRegistroPublico) {
	if !contrasenaRegistroValida(entrada.Contrasena) {
		escribirError(w, http.StatusBadRequest, "clave_invalida", "Elige una contraseña de al menos 12 caracteres.", nil)
		return
	}
	if strings.EqualFold(s.usuarioAdministrador, entrada.Correo) {
		responderCorreoEnUso(w)
		return
	}
	select {
	case altasDirectasEnCurso <- struct{}{}:
		defer func() { <-altasDirectasEnCurso }()
	default:
		escribirError(w, http.StatusServiceUnavailable, "registro_ocupado", "Inténtalo de nuevo en unos segundos.", nil)
		return
	}
	claveHash, err := hashClave(entrada.Contrasena)
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	defer tx.Rollback()
	err = crearCuentaClientePublica(ctx, tx, entrada.Correo, entrada.Nombre, claveHash, "registro_directo")
	if duplicadoRegistro(err) {
		responderCorreoEnUso(w)
		return
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		errorBaseDatos(w, s.logger, err)
		return
	}
	escribirJSON(w, http.StatusCreated, map[string]bool{"activado": true})
}

func responderCorreoEnUso(w http.ResponseWriter) {
	escribirError(w, http.StatusConflict, "registro_duplicado", "Ya existe una cuenta con ese correo. Ingresa desde el portal.", nil)
}
