package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
)

const marcaAdministradorConfigurado = "administrador-configurado"

func identificadorAdministradorConfigurado(usuario string) string {
	// El separador impide usar este identificador en un registro o inicio por correo.
	return fmt.Sprintf("%s:%x", marcaAdministradorConfigurado, sha256.Sum256([]byte(usuario)))
}

func (s *Servidor) perfilAdministradorConfigurado(ctx context.Context) (perfil, error) {
	identificador := identificadorAdministradorConfigurado(s.usuarioAdministrador)
	p := perfil{Roles: []string{"administrador"}}
	err := s.db.QueryRowContext(ctx, `SELECT u.id FROM usuarios u
		JOIN usuarios_roles ur ON ur.usuario_id=u.id AND ur.rol_codigo='administrador'
		WHERE u.correo=? AND BINARY u.clave_hash=? AND u.activo=1`, identificador, marcaAdministradorConfigurado).Scan(&p.ID)
	if !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	// La clave del entorno se valida antes de llegar aquí. La fila solo identifica al autor.
	if _, err = tx.ExecContext(ctx, `INSERT INTO usuarios(correo,nombre,clave_hash)
		VALUES(?,?,?) ON DUPLICATE KEY UPDATE id=usuarios.id`, identificador, s.usuarioAdministrador, marcaAdministradorConfigurado); err != nil {
		return p, err
	}
	var marca string
	var activo bool
	if err = tx.QueryRowContext(ctx, `SELECT id,clave_hash,activo FROM usuarios WHERE correo=? FOR UPDATE`, identificador).Scan(&p.ID, &marca, &activo); err != nil {
		return p, err
	}
	if marca != marcaAdministradorConfigurado || !activo {
		return p, errors.New("la identidad del administrador configurado no está disponible")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO usuarios_roles(usuario_id,rol_codigo) VALUES(?,'administrador')
		ON DUPLICATE KEY UPDATE usuario_id=usuarios_roles.usuario_id`, p.ID); err != nil {
		return p, err
	}
	return p, tx.Commit()
}
