package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

func crearClienteFlujo(ctx context.Context, tx *sql.Tx, _ perfil, e entradaFlujo) (any, error) {
	e.Nombre = strings.TrimSpace(e.Nombre)
	e.Tipo = strings.TrimSpace(e.Tipo)
	if e.Tipo == "" {
		e.Tipo = "persona"
	}
	if err := validarSolicitante(e.Nombre, e.Tipo); err != nil {
		return nil, conflicto("Indica el nombre y un tipo de cliente válido")
	}
	return insertarID(ctx, tx, "INSERT INTO solicitantes(nombre,tipo) VALUES(?,?)", e.Nombre, e.Tipo)
}

func nombreClienteActivo(ctx context.Context, tx *sql.Tx, id int64) (string, error) {
	var nombre string
	err := tx.QueryRowContext(ctx, "SELECT nombre FROM solicitantes WHERE id=? AND activo=1 FOR SHARE", id).Scan(&nombre)
	if errors.Is(err, sql.ErrNoRows) {
		return "", conflicto("Selecciona una ficha de cliente activa")
	}
	return nombre, err
}

func habilitarPortalFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	nombre, err := nombreClienteActivo(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	return crearUsuarioFlujo(ctx, tx, p, entradaFlujo{Nombre: nombre, Correo: e.Correo, Clave: e.Clave, Rol: "cliente", Cliente: e.ID})
}

func vincularHistorialFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	correo := strings.ToLower(strings.TrimSpace(e.Correo))
	if !correoValido(correo) {
		return nil, conflicto("Indica el correo de la cuenta del cliente")
	}
	if _, err := nombreClienteActivo(ctx, tx, e.ID); err != nil {
		return nil, err
	}
	var usuario int64
	var verificado bool
	// El historial se vincula a cuentas habilitadas por personal o que confirmaron su correo.
	err := tx.QueryRowContext(ctx, `SELECT u.id,
		EXISTS(SELECT 1 FROM usuarios_solicitantes v WHERE v.usuario_id=u.id AND v.vinculado_por<>u.id)
		OR EXISTS(SELECT 1 FROM auditoria_aridos a WHERE a.usuario_id=u.id AND a.entidad='cliente' AND a.accion='registro_publico')
		FROM usuarios u JOIN usuarios_roles ur ON ur.usuario_id=u.id
		WHERE u.correo=? AND u.activo=1 AND ur.rol_codigo='cliente' FOR SHARE`, correo).Scan(&usuario, &verificado)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, conflicto("El correo debe pertenecer a una cuenta activa de cliente en el portal")
	}
	if err != nil {
		return nil, err
	}
	if !verificado {
		return nil, conflicto("Esta cuenta se creó sin verificar el correo. La vinculación del historial requiere una cuenta verificada.")
	}
	if _, err = asignarRolFlujo(ctx, tx, p, entradaFlujo{ID: usuario, Cliente: e.ID, Rol: "cliente"}); err != nil {
		return nil, err
	}
	return e.ID, nil
}
