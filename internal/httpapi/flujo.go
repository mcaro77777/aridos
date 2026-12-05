package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type lineaFlujo struct {
	Material int64   `json:"material"`
	Cantidad float64 `json:"cantidad"`
	Precio   int64   `json:"precio"`
}

type entradaFlujo struct {
	ID         int64        `json:"id"`
	Cliente    int64        `json:"cliente"`
	Planta     int64        `json:"planta"`
	Cuenta     int64        `json:"cuenta"`
	Chofer     int64        `json:"chofer"`
	Vehiculo   int64        `json:"vehiculo"`
	Monto      int64        `json:"monto"`
	Neto       int64        `json:"neto"`
	Comision   int64        `json:"comision"`
	Nombre     string       `json:"nombre"`
	RUT        string       `json:"rut"`
	Correo     string       `json:"correo"`
	Clave      string       `json:"clave"`
	Rol        string       `json:"rol"`
	Codigo     string       `json:"codigo"`
	Tipo       string       `json:"tipo"`
	Referencia string       `json:"referencia"`
	Fecha      string       `json:"fecha"`
	Hasta      string       `json:"hasta"`
	Nota       string       `json:"nota"`
	Lineas     []lineaFlujo `json:"lineas"`
	IDs        []int64      `json:"ids"`
}

type operacionFlujo func(context.Context, *sql.Tx, perfil, entradaFlujo) (any, error)
type accionFlujo struct {
	roles    []string
	ejecutar operacionFlujo
}

func conflicto(mensaje string) error { return &conflictoError{mensaje: mensaje} }

type correoExistenteError struct {
	id             int64
	nombre, correo string
}

func (*correoExistenteError) Error() string {
	return "Ese correo ya tiene una cuenta. Abre sus perfiles para agregar o quitar accesos."
}

func (s *Servidor) errorFlujo(w http.ResponseWriter, err error) {
	var regla *conflictoError
	var existente *correoExistenteError
	switch {
	case errors.Is(err, errSinPermiso):
		escribirError(w, 403, "sin_permiso", "Sin acceso a este registro u operación", nil)
	case errors.As(err, &regla):
		escribirError(w, 409, "regla_flujo", regla.Error(), nil)
	case errors.As(err, &existente):
		escribirError(w, 409, "correo_existente", existente.Error(), map[string]any{
			"id": existente.id, "nombre": existente.nombre, "correo": existente.correo,
		})
	default:
		errorBaseDatos(w, s.logger, err)
	}
}

func (s *Servidor) ejecutarFlujo(w http.ResponseWriter, r *http.Request) {
	acciones := map[string]accionFlujo{
		"usuario":            {nil, crearUsuarioFlujo},
		"rol":                {nil, agregarPerfilFlujo},
		"desactivar":         {nil, desactivarUsuarioFlujo},
		"cliente":            {[]string{"atencion_municipal"}, crearClienteFlujo},
		"habilitar-portal":   {nil, habilitarPortalFlujo},
		"vincular-historial": {nil, vincularHistorialFlujo},
		"planta":             {nil, crearPlantaFlujo},
		"cuenta":             {nil, crearCuentaFlujo},
		"pedido":             {[]string{"cliente", "atencion_municipal"}, crearPedidoFlujo},
		"cotizar":            {[]string{"atencion_municipal"}, cotizarFlujo},
		"aceptar":            {[]string{"cliente", "atencion_municipal"}, aceptarFlujo},
		"rechazar":           {[]string{"cliente", "atencion_municipal"}, rechazarCotizacionFlujo},
		"orden":              {[]string{"atencion_municipal"}, emitirOrdenFlujo},
		"informar-pago":      {[]string{"cliente", "tesoreria"}, informarPagoFlujo},
		"confirmar-pago":     {[]string{"tesoreria"}, s.confirmarPagoFlujo},
		"rechazar-pago":      {[]string{"tesoreria"}, rechazarPagoFlujo},
		"stock":              {[]string{"mop", "administrador"}, moverStockFlujo},
		"autorizar":          {[]string{"tesoreria"}, autorizarRetiroFlujo},
		"coordinar":          {[]string{"operador_chancadora"}, coordinarViajeFlujo},
		"despachar":          {[]string{"operador_chancadora"}, despacharFlujo},
		"revertir-despacho":  {[]string{"operador_chancadora"}, revertirDespachoFlujo},
		"conciliar-flow":     {[]string{"tesoreria"}, conciliarFlow},
		"rendir":             {[]string{"tesoreria"}, rendirFlujo},
		"revisar-rendicion":  {[]string{"mop"}, revisarRendicionFlujo},
	}
	nombreAccion := r.PathValue("accion")
	if s.modoPruebas {
		switch nombreAccion {
		case "informar-pago", "confirmar-pago", "rechazar-pago", "conciliar-flow":
			s.errorFlujo(w, conflicto("El modo de pruebas permite únicamente el pago simulado"))
			return
		}
	}
	accion, ok := acciones[nombreAccion]
	if !ok {
		escribirError(w, 404, "accion_inexistente", "Acción no disponible", nil)
		return
	}
	p := perfilActual(r)
	if !p.permite(accion.roles...) {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	if !s.compraDirecta {
		switch nombreAccion {
		case "pedido", "cotizar", "aceptar", "orden", "informar-pago":
			s.errorFlujo(w, conflicto(mensajeCompraPresencial))
			return
		}
	}
	var entrada entradaFlujo
	if !leerJSON(w, r, &entrada) {
		return
	}
	if p.ID <= 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	resultado, err := accion.ejecutar(ctx, tx, p, entrada)
	if err == nil {
		id := entrada.ID
		if nuevo, ok := resultado.(int64); ok && nuevo > 0 {
			id = nuevo
		}
		err = auditarAccionFlujo(ctx, tx, p.ID, id, "flujo", nombreAccion, nil)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, 200, map[string]any{"resultado": resultado})
}

func auditarAccionFlujo(ctx context.Context, tx *sql.Tx, actor, objetivo int64, entidad, accion string, detalle any) error {
	usuario := sql.NullInt64{Int64: actor, Valid: actor > 0}
	origen := "usuario"
	if !usuario.Valid {
		origen = "sistema"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO auditoria_aridos(usuario_id,origen,entidad,entidad_id,accion,detalle)
		VALUES(?,?,?,?,?,?)`, usuario, origen, entidad, objetivo, accion, detalle)
	return err
}

func insertarID(ctx context.Context, tx *sql.Tx, q string, args ...any) (int64, error) {
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func cambioRequerido(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return conflicto("El registro cambió de estado o el saldo es insuficiente")
	}
	return nil
}

func accesoCliente(ctx context.Context, tx *sql.Tx, p perfil, id int64, personas ...string) error {
	if p.permite(personas...) {
		return nil
	}
	if !p.permite("cliente") {
		return errSinPermiso
	}
	var existe int
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usuarios_solicitantes WHERE usuario_id=? AND solicitante_id=?)", p.ID, id).Scan(&existe)
	if err == nil && existe == 0 {
		return errSinPermiso
	}
	return err
}

func accesoPlanta(ctx context.Context, tx *sql.Tx, p perfil, id int64) error {
	if p.permite() {
		return nil
	}
	var existe int
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM usuarios_plantas up JOIN plantas p ON p.id=up.planta_id WHERE up.usuario_id=? AND up.planta_id=? AND p.activa=1)", p.ID, id).Scan(&existe)
	if err == nil && existe == 0 {
		return errSinPermiso
	}
	return err
}

func crearUsuarioFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	e.Correo = strings.ToLower(strings.TrimSpace(e.Correo))
	if !correoValido(e.Correo) || !largoClaveValido(e.Clave) || validarLargo("Nombre", e.Nombre, 1, 255) != nil {
		return nil, conflicto("Indica un nombre, correo válido y contraseña de al menos 12 caracteres")
	}
	hash, err := hashClave(e.Clave)
	if err != nil {
		return nil, err
	}
	id, err := insertarID(ctx, tx, "INSERT INTO usuarios(correo,nombre,clave_hash) VALUES(?,?,?)", e.Correo, strings.TrimSpace(e.Nombre), hash)
	if err != nil {
		if duplicadoRegistro(err) {
			var existente correoExistenteError
			if consultaErr := tx.QueryRowContext(ctx, "SELECT id,nombre,correo FROM usuarios WHERE correo=?", e.Correo).
				Scan(&existente.id, &existente.nombre, &existente.correo); consultaErr == nil {
				return nil, &existente
			}
		}
		return nil, err
	}
	e.ID = id
	if _, err = asignarRolFlujo(ctx, tx, p, e); err != nil {
		return nil, err
	}
	return id, nil
}

func asignarRolFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if e.Rol == "cliente" && (e.Cliente <= 0 || p.ID == 0) {
		return nil, conflicto("Selecciona el solicitante verificado")
	}
	if e.Rol == "operador_chancadora" && e.Planta <= 0 {
		return nil, conflicto("Selecciona la planta del operador")
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO usuarios_roles VALUES(?,?) ON DUPLICATE KEY UPDATE usuario_id=usuarios_roles.usuario_id", e.ID, e.Rol); err != nil {
		return nil, err
	}
	if e.Rol == "cliente" {
		_, err := tx.ExecContext(ctx, "INSERT INTO usuarios_solicitantes(usuario_id,solicitante_id,vinculado_por) VALUES(?,?,?) ON DUPLICATE KEY UPDATE usuario_id=usuarios_solicitantes.usuario_id", e.ID, e.Cliente, p.ID)
		if err != nil {
			return nil, err
		}
	}
	if e.Rol == "operador_chancadora" {
		_, err := tx.ExecContext(ctx, "INSERT INTO usuarios_plantas VALUES(?,?) ON DUPLICATE KEY UPDATE usuario_id=usuarios_plantas.usuario_id", e.ID, e.Planta)
		if err != nil {
			return nil, err
		}
	}
	return e.ID, nil
}

func desactivarUsuarioFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if p.ID == e.ID {
		return nil, conflicto("No puedes desactivar tu propia cuenta")
	}
	if err := bloquearEdicionUsuario(ctx, tx, p.ID, e.ID); err != nil {
		return nil, err
	}
	return e.ID, cambioRequerido(tx.ExecContext(ctx, "UPDATE usuarios SET activo=0 WHERE id=? AND activo=1", e.ID))
}

func crearPlantaFlujo(ctx context.Context, tx *sql.Tx, _ perfil, e entradaFlujo) (any, error) {
	e.Codigo = strings.TrimSpace(e.Codigo)
	e.Nombre = strings.TrimSpace(e.Nombre)
	if validarLargo("Código", e.Codigo, 1, 32) != nil || validarLargo("Nombre", e.Nombre, 1, 160) != nil {
		return nil, conflicto("Indica código y nombre de la planta")
	}
	return insertarID(ctx, tx, "INSERT INTO plantas(codigo,nombre,ubicacion) VALUES(?,?,?)", e.Codigo, e.Nombre, e.Nota)
}

func crearCuentaFlujo(ctx context.Context, tx *sql.Tx, _ perfil, e entradaFlujo) (any, error) {
	for _, campo := range []string{e.Codigo, e.Nombre, e.Nota, e.Tipo, e.Referencia} {
		if strings.TrimSpace(campo) == "" {
			return nil, conflicto("Completa todos los datos de la cuenta autorizada")
		}
	}
	rut := strings.TrimSpace(e.RUT)
	if rut != "" {
		var valido bool
		rut, valido = normalizarRUTRetiro(rut)
		if !valido {
			return nil, conflicto("Indica un RUT de titular válido")
		}
	}
	return insertarID(ctx, tx, "INSERT INTO cuentas_recaudadoras(codigo,titular,rut_titular,banco,tipo_cuenta,numero_cuenta,activa,admite_flow) VALUES(?,?,NULLIF(?,''),?,?,?,1,?)", e.Codigo, e.Nombre, rut, e.Nota, e.Tipo, e.Referencia, e.Monto == 1)
}

func folioFlujo(prefijo string) (string, error) {
	token, err := tokenAleatorio()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-%s", prefijo, token[:12]), nil
}
