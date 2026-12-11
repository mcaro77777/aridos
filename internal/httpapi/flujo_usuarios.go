package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
)

type asignacionPerfiles struct {
	Perfiles []string `json:"perfiles"`
	Plantas  []int64  `json:"plantas"`
}

type perfilesUsuario struct {
	asignacionPerfiles
	VinculadoCliente bool `json:"vinculado_cliente"`
	PuedeEditar      bool `json:"puede_editar"`
}

type entradaPerfilesUsuario struct {
	asignacionPerfiles
	ConfirmarCambioCliente bool `json:"confirmar_cambio_cliente"`
}

type consultaAsignacionUsuario interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func leerAsignacionUsuario(ctx context.Context, db consultaAsignacionUsuario, id int64) (perfilesUsuario, error) {
	actual := perfilesUsuario{PuedeEditar: true}
	var roles, plantas []byte
	err := db.QueryRowContext(ctx, `SELECT
		COALESCE((SELECT JSON_ARRAYAGG(rol_codigo) FROM usuarios_roles WHERE usuario_id=u.id), JSON_ARRAY()),
		COALESCE((SELECT JSON_ARRAYAGG(planta_id) FROM usuarios_plantas WHERE usuario_id=u.id), JSON_ARRAY()),
		EXISTS(SELECT 1 FROM usuarios_solicitantes WHERE usuario_id=u.id)
		FROM usuarios u WHERE u.id=? AND BINARY u.clave_hash<>?`, id, marcaAdministradorConfigurado).Scan(&roles, &plantas, &actual.VinculadoCliente)
	if err != nil {
		return actual, err
	}
	if err := json.Unmarshal(roles, &actual.Perfiles); err != nil {
		return actual, err
	}
	if err := json.Unmarshal(plantas, &actual.Plantas); err != nil {
		return actual, err
	}
	slices.Sort(actual.Perfiles)
	slices.Sort(actual.Plantas)
	return actual, nil
}

func (s *Servidor) obtenerPerfilesUsuario(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	actual, err := leerAsignacionUsuario(r.Context(), s.db, id)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, actual)
}

func (s *Servidor) actualizarPerfilesUsuario(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	var entrada entradaPerfilesUsuario
	if !leerJSON(w, r, &entrada) {
		return
	}
	slices.Sort(entrada.Perfiles)
	slices.Sort(entrada.Plantas)
	if err := validarAsignacion(entrada.asignacionPerfiles); err != nil {
		escribirError(w, http.StatusBadRequest, "perfiles_invalidos", err.Error(), nil)
		return
	}
	if entrada.Plantas == nil {
		entrada.Plantas = []int64{}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	actual, err := guardarAsignacionUsuario(ctx, tx, p.ID, id, entrada)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		var invalido *validacionError
		if errors.As(err, &invalido) {
			escribirError(w, http.StatusBadRequest, "perfiles_invalidos", invalido.Error(), nil)
			return
		}
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, actual)
}

func (s *Servidor) cambiarClaveUsuario(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	var entrada struct {
		Clave string `json:"clave"`
	}
	if !leerJSON(w, r, &entrada) {
		return
	}
	if !largoClaveValido(entrada.Clave) {
		escribirError(w, http.StatusBadRequest, "clave_invalida", "La contraseña debe tener entre 12 y 256 caracteres", nil)
		return
	}
	hash, err := hashClave(entrada.Clave)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	if err := guardarClaveUsuario(ctx, tx, p.ID, id, hash); err != nil {
		s.errorFlujo(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func guardarClaveUsuario(ctx context.Context, tx *sql.Tx, actor, id int64, hash string) error {
	if err := bloquearEdicionUsuario(ctx, tx, actor, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE usuarios SET clave_hash=? WHERE id=?", hash, id); err != nil {
		return err
	}
	if err := revocarSesionesUsuario(ctx, tx, id); err != nil {
		return err
	}
	return auditarAccionFlujo(ctx, tx, actor, id, "usuario", "cambiar_clave", nil)
}

func validarAsignacion(e asignacionPerfiles) error {
	if len(e.Perfiles) == 0 {
		return errors.New("Selecciona al menos un perfil")
	}
	for i, rol := range e.Perfiles {
		if rol == "" || (i > 0 && rol == e.Perfiles[i-1]) {
			return errors.New("Cada perfil seleccionado debe ser válido y aparecer una sola vez")
		}
	}
	operador := slices.Contains(e.Perfiles, "operador_chancadora")
	if operador && len(e.Plantas) == 0 {
		return errors.New("Selecciona al menos una planta para el perfil Entregas (operador de chancadora)")
	}
	if len(e.Plantas) > 0 && !operador && !slices.Contains(e.Perfiles, "mop") {
		return errors.New("Solo puedes asignar plantas a los perfiles Ventas (MOP) y Entregas (operador de chancadora)")
	}
	for i, planta := range e.Plantas {
		if planta <= 0 || (i > 0 && planta == e.Plantas[i-1]) {
			return errors.New("Cada planta seleccionada debe ser válida y aparecer una sola vez")
		}
	}
	return nil
}

func guardarAsignacionUsuario(ctx context.Context, tx *sql.Tx, actor, id int64, entrada entradaPerfilesUsuario) (perfilesUsuario, error) {
	if err := bloquearEdicionUsuario(ctx, tx, actor, id); err != nil {
		return perfilesUsuario{}, err
	}
	actual, err := leerAsignacionUsuario(ctx, tx, id)
	if err != nil {
		return actual, err
	}
	if actor == id && !slices.Contains(entrada.Perfiles, "administrador") {
		return actual, conflicto("Conserva el perfil Administrador del sistema en tu propia cuenta")
	}
	for _, rol := range entrada.Perfiles {
		var codigo string
		err := tx.QueryRowContext(ctx, "SELECT codigo FROM roles WHERE codigo=? FOR SHARE", rol).Scan(&codigo)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && codigo != rol) {
			return actual, &validacionError{mensaje: "Selecciona un perfil disponible"}
		}
		if err != nil {
			return actual, err
		}
		if !entrada.ConfirmarCambioCliente && requiereConfirmacionPerfil(actual.Perfiles, rol) {
			return actual, conflicto("Confirma que verificaste a quién pertenece esta cuenta antes de darle acceso al personal")
		}
	}
	for _, planta := range entrada.Plantas {
		if err := comprobarPlantaActiva(ctx, tx, planta); err != nil {
			return actual, err
		}
	}
	crearFicha := slices.Contains(entrada.Perfiles, "cliente") && !actual.VinculadoCliente
	if !crearFicha && slices.Equal(actual.Perfiles, entrada.Perfiles) && slices.Equal(actual.Plantas, entrada.Plantas) {
		return actual, nil
	}
	if crearFicha {
		var nombre string
		if err := tx.QueryRowContext(ctx, "SELECT nombre FROM usuarios WHERE id=?", id).Scan(&nombre); err != nil {
			return actual, err
		}
		if _, err := crearFichaClienteParaUsuario(ctx, tx, id, nombre); err != nil {
			return actual, err
		}
		actual.VinculadoCliente = true
	}
	if err := reemplazarAsignacionUsuario(ctx, tx, id, entrada.asignacionPerfiles); err != nil {
		return actual, err
	}
	detalle, err := json.Marshal(struct {
		Antes       asignacionPerfiles `json:"antes"`
		Despues     asignacionPerfiles `json:"despues"`
		FichaCreada bool               `json:"ficha_creada,omitempty"`
	}{Antes: actual.asignacionPerfiles, Despues: entrada.asignacionPerfiles, FichaCreada: crearFicha})
	if err != nil {
		return actual, err
	}
	err = auditarAccionFlujo(ctx, tx, actor, id, "usuario", "actualizar_perfiles", string(detalle))
	actual.asignacionPerfiles = entrada.asignacionPerfiles
	return actual, err
}

func requiereConfirmacionPerfil(actuales []string, nuevo string) bool {
	return nuevo != "cliente" && slices.Contains(actuales, "cliente") && !slices.Contains(actuales, nuevo)
}

func reemplazarAsignacionUsuario(ctx context.Context, tx *sql.Tx, id int64, e asignacionPerfiles) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM usuarios_roles WHERE usuario_id=?", id); err != nil {
		return err
	}
	for _, rol := range e.Perfiles {
		if _, err := tx.ExecContext(ctx, "INSERT INTO usuarios_roles(usuario_id,rol_codigo) VALUES(?,?)", id, rol); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM usuarios_plantas WHERE usuario_id=?", id); err != nil {
		return err
	}
	for _, planta := range e.Plantas {
		if _, err := tx.ExecContext(ctx, "INSERT INTO usuarios_plantas(usuario_id,planta_id) VALUES(?,?)", id, planta); err != nil {
			return err
		}
	}
	return revocarSesionesUsuario(ctx, tx, id)
}

func bloquearEdicionUsuario(ctx context.Context, tx *sql.Tx, actor, objetivo int64) error {
	ids := []int64{objetivo}
	if actor != 0 && actor != objetivo {
		ids = append(ids, actor)
		slices.Sort(ids)
	}
	for _, id := range ids {
		var activo bool
		var marca string
		err := tx.QueryRowContext(ctx, "SELECT activo,clave_hash FROM usuarios WHERE id=? FOR UPDATE", id).Scan(&activo, &marca)
		if id == actor && (errors.Is(err, sql.ErrNoRows) || (err == nil && !activo)) {
			return errSinPermiso
		}
		if err != nil {
			return err
		}
		if id == objetivo && marca == marcaAdministradorConfigurado {
			return conflicto("El acceso del administrador configurado se administra desde las variables del servicio")
		}
	}
	if actor == 0 {
		return nil
	}
	var esAdministrador bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usuarios_roles WHERE usuario_id=? AND rol_codigo='administrador')", actor).Scan(&esAdministrador)
	if err == nil && !esAdministrador {
		return errSinPermiso
	}
	return err
}

func comprobarPlantaActiva(ctx context.Context, tx *sql.Tx, id int64) error {
	var activa bool
	err := tx.QueryRowContext(ctx, "SELECT activa FROM plantas WHERE id=? FOR SHARE", id).Scan(&activa)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !activa) {
		return conflicto("Selecciona plantas activas")
	}
	return err
}

func revocarSesionesUsuario(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE sesiones_usuarios SET revocada_en=UTC_TIMESTAMP(3) WHERE usuario_id=? AND revocada_en IS NULL", id)
	return err
}

func agregarPerfilFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if err := bloquearEdicionUsuario(ctx, tx, p.ID, e.ID); err != nil {
		return nil, err
	}
	actual, err := leerAsignacionUsuario(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	if requiereConfirmacionPerfil(actual.Perfiles, e.Rol) ||
		(e.Rol == "cliente" && len(actual.Perfiles) > 0 && !slices.Contains(actual.Perfiles, "cliente")) {
		return nil, conflicto("Usa Cambiar perfiles para asignar el nuevo perfil a esta cuenta")
	}
	if e.Rol == "operador_chancadora" && e.Planta > 0 {
		if err := comprobarPlantaActiva(ctx, tx, e.Planta); err != nil {
			return nil, err
		}
	}
	resultado, err := asignarRolFlujo(ctx, tx, p, e)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(actual.Perfiles, e.Rol) || (e.Rol == "operador_chancadora" && !slices.Contains(actual.Plantas, e.Planta)) {
		err = revocarSesionesUsuario(ctx, tx, e.ID)
	}
	return resultado, err
}
