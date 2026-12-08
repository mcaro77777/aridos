package httpapi

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

type consultaFlujo struct {
	roles   []string
	sql     string
	alcance string
	periodo string
	tiempo  string
}

const accesoPortalSolicitanteSQL = `EXISTS(SELECT 1 FROM usuarios_solicitantes us JOIN usuarios u ON u.id=us.usuario_id
	JOIN usuarios_roles ur ON ur.usuario_id=u.id AND ur.rol_codigo='cliente'
	WHERE us.solicitante_id=s.id AND u.activo=1)`

const ordenConPagoSimuladoSQL = `EXISTS(SELECT 1 FROM pagos_aridos pa
	WHERE pa.orden_id=o.id AND pa.canal='simulado')`

const marcaPagoSimuladoSQL = `CASE WHEN ` + ordenConPagoSimuladoSQL + ` THEN 'Pago simulado' END AS marca_pago`

const columnasPagosFlujo = `SELECT pa.id,o.folio,pa.canal,pa.medio,pa.estado,pa.monto_clp,pa.pagado_en,
	CASE WHEN pa.canal='flow' AND pa.estado='pendiente' THEN NULL ELSE pa.observaciones END AS observaciones`

const tablasPagosFlujo = ` FROM pagos_aridos pa JOIN ordenes_pago_aridos o ON o.id=pa.orden_id
	JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id`

const movimientosInventarioSQL = `WITH historial AS (
	SELECT x.*,
		x.cambio_fisico_m3-x.cambio_reservado_m3 AS cambio_disponible_m3,
		SUM(x.cambio_fisico_m3-x.cambio_reservado_m3) OVER (
			PARTITION BY x.planta_id,x.material_id ORDER BY x.id ROWS UNBOUNDED PRECEDING
		) AS saldo_disponible_m3
	FROM movimientos_inventario_aridos x
)
SELECT x.id,x.planta_id,p.nombre AS planta,x.material_id,m.nombre AS material,
	x.tipo,x.cambio_fisico_m3,x.cambio_reservado_m3,x.cambio_disponible_m3,x.saldo_disponible_m3,
	x.motivo,x.fecha_operativa,x.registrado_por,u.nombre AS responsable,x.registrado_en,
	x.retiro_id,o.folio AS folio_orden,s.codigo_referencia,c.nombre AS cliente,x.viaje_id,` + marcaPagoSimuladoSQL + `
FROM historial x
JOIN plantas p ON p.id=x.planta_id
JOIN materiales m ON m.id=x.material_id
JOIN usuarios u ON u.id=x.registrado_por
LEFT JOIN retiros_aridos r ON r.id=x.retiro_id
LEFT JOIN ordenes_pago_aridos o ON o.id=r.orden_id
LEFT JOIN solicitudes s ON s.id=o.solicitud_id
LEFT JOIN solicitantes c ON c.id=s.solicitante_id`

const limiteMovimientosInventario = 50

var consultasFlujo = map[string]consultaFlujo{
	"usuarios": {nil, `SELECT u.id,u.nombre,u.correo,
		COALESCE((SELECT GROUP_CONCAT(r.nombre ORDER BY r.nombre SEPARATOR ' | ')
			FROM usuarios_roles ur JOIN roles r ON r.codigo=ur.rol_codigo WHERE ur.usuario_id=u.id),'') AS perfiles,
		COALESCE((SELECT GROUP_CONCAT(p.nombre ORDER BY p.nombre SEPARATOR ' | ')
			FROM usuarios_plantas up JOIN plantas p ON p.id=up.planta_id WHERE up.usuario_id=u.id),'') AS plantas,
		u.activo FROM usuarios u WHERE BINARY u.clave_hash<>'` + marcaAdministradorConfigurado + `'`, "", "", ""},
	"auditoria": {nil, `SELECT a.ocurrido_en,COALESCE(u.nombre,IF(a.origen='flow','Flow','Sistema')) AS responsable,
		a.entidad,NULLIF(a.entidad_id,0) AS referencia,a.accion,a.origen
		FROM auditoria_aridos a LEFT JOIN usuarios u ON u.id=a.usuario_id`, "", "", "a.ocurrido_en"},
	"roles": {nil, "SELECT codigo,nombre FROM roles", "", "", ""},
	"clientes": {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, `SELECT s.id,s.nombre,s.tipo,s.activo,` + accesoPortalSolicitanteSQL + ` AS acceso_portal
		FROM solicitantes s WHERE (s.activo=1 OR ?=1)`, "s.id", "", ""},
	"historico-cliente": {[]string{"cliente"}, `SELECT r.codigo_referencia AS numero_referencia,r.tipo_referencia,r.nombre_solicitante,r.fecha_compra,
		r.cantidad_total_comprada AS total_comprado,r.cantidad_total_entregada AS total_entregado,r.cantidad_total_pendiente AS total_pendiente,r.estado_cumplimiento
		FROM vista_resumen_solicitudes r WHERE NOT EXISTS(SELECT 1 FROM ordenes_pago_aridos o WHERE o.solicitud_id=r.solicitud_id)`, "r.solicitante_id", "", "r.fecha_compra"},
	"materiales":    {[]string{"cliente", "atencion_municipal", "operador_chancadora", "tesoreria", "mop"}, "SELECT id,nombre,precio_unitario_actual_clp AS precio FROM materiales WHERE activo=1 AND unidad_medida='m3'", "", "", ""},
	"plantas":       {[]string{"operador_chancadora", "atencion_municipal", "tesoreria", "mop"}, "SELECT p.id,p.nombre,p.codigo,p.ubicacion FROM plantas p WHERE p.activa=1", "", "p.id", ""},
	"cuentas":       {[]string{"atencion_municipal", "tesoreria"}, "SELECT id,titular,banco,activa,admite_flow FROM cuentas_recaudadoras WHERE codigo<>'" + codigoCuentaCompraPrueba + "'", "", "", ""},
	"pedidos":       {[]string{"cliente", "atencion_municipal"}, "SELECT p.id,s.nombre AS cliente,p.estado,p.origen,p.contacto,p.observaciones,p.creado_en FROM pedidos_aridos p JOIN solicitantes s ON s.id=p.solicitante_id", "s.id", "", "p.creado_en"},
	"pedido-lineas": {[]string{"cliente", "atencion_municipal"}, "SELECT l.pedido_id,l.material_id,m.nombre AS material,l.cantidad_m3 FROM pedidos_aridos_materiales l JOIN pedidos_aridos p ON p.id=l.pedido_id JOIN materiales m ON m.id=l.material_id WHERE p.id=?", "p.solicitante_id", "", ""},
	"cotizaciones": {[]string{"cliente", "atencion_municipal"}, `SELECT c.id,c.folio,c.pedido_id,s.nombre AS cliente,c.estado,
		COALESCE((SELECT SUM(ROUND(l.cantidad_m3*l.precio_unitario_clp,0)) FROM cotizaciones_aridos_materiales l WHERE l.cotizacion_id=c.id),0) AS monto_clp,
		c.vence_en,c.observaciones FROM cotizaciones_aridos c JOIN pedidos_aridos p ON p.id=c.pedido_id
		JOIN solicitantes s ON s.id=p.solicitante_id WHERE c.estado<>'borrador'`, "s.id", "", "c.emitida_en"},
	"cotizacion-lineas": {[]string{"cliente", "atencion_municipal"}, "SELECT l.material_id,m.nombre AS material,l.cantidad_m3,l.precio_unitario_clp AS precio,ROUND(l.cantidad_m3*l.precio_unitario_clp) AS total_clp FROM cotizaciones_aridos_materiales l JOIN cotizaciones_aridos c ON c.id=l.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN materiales m ON m.id=l.material_id WHERE c.id=? AND c.estado<>'borrador'", "p.solicitante_id", "", ""},
	"ordenes":           {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, "SELECT o.id,o.folio,s.nombre AS cliente,o.estado," + marcaPagoSimuladoSQL + ",o.monto_clp,b.pagado_clp,b.saldo_clp,o.emitida_en,o.instrucciones_pago,sl.numero_memo,sl.numero_cea FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN solicitantes s ON s.id=p.solicitante_id JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id LEFT JOIN solicitudes sl ON sl.id=o.solicitud_id", "s.id", "", "o.emitida_en"},
	"orden-materiales":  {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, "SELECT m.nombre AS material,cm.cantidad_m3 AS comprado_m3,COALESCE(v.cantidad_entregada,0) AS entregado_m3,cm.cantidad_m3-COALESCE(v.cantidad_entregada,0) AS pendiente_m3 FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=c.id JOIN materiales m ON m.id=cm.material_id LEFT JOIN vista_saldos_solicitud_material v ON v.solicitud_id=o.solicitud_id AND v.material_id=cm.material_id WHERE o.id=?", "p.solicitante_id", "", ""},
	"pagos":             {[]string{"cliente", "tesoreria", "mop"}, columnasPagosFlujo + tablasPagosFlujo, "p.solicitante_id", "", "pa.pagado_en"},
	"inventario": {[]string{"operador_chancadora", "atencion_municipal", "tesoreria", "mop"}, `SELECT i.planta_id,i.planta,i.material_id,i.material,
		a.cambio_fisico_m3 AS saldo_inicial_m3,i.fisico_m3,i.reservado_m3,i.disponible_m3
		FROM vista_inventario_aridos i LEFT JOIN movimientos_inventario_aridos a
			ON a.planta_id=i.planta_id AND a.material_id=i.material_id AND a.inicial_unico=1`, "", "i.planta_id", ""},
	"movimientos": {[]string{"operador_chancadora", "atencion_municipal", "tesoreria", "mop"}, movimientosInventarioSQL, "", "x.planta_id", "x.fecha_operativa"},
	"disponibilidad": {[]string{"cliente"}, `SELECT p.nombre AS planta,m.nombre AS material,i.fisico_m3-i.reservado_m3 AS disponible_m3
		FROM inventario_aridos i JOIN plantas p ON p.id=i.planta_id JOIN materiales m ON m.id=i.material_id
		WHERE p.activa=1 AND m.activo=1 AND m.unidad_medida='m3'`, "", "", ""},
	"retiros":     {[]string{"operador_chancadora", "tesoreria", "mop"}, "SELECT r.id,o.folio,r.estado," + marcaPagoSimuladoSQL + ",a.planta_id,m.nombre AS material,a.cantidad_m3-a.entregado_m3-a.liberado_m3 AS pendiente_m3 FROM retiros_aridos r JOIN ordenes_pago_aridos o ON o.id=r.orden_id JOIN reservas_aridos a ON a.retiro_id=r.id JOIN materiales m ON m.id=a.material_id", "", "a.planta_id", ""},
	"viajes":      {[]string{"cliente", "operador_chancadora", "tesoreria", "mop"}, "SELECT v.id,o.folio,v.retiro_id,v.planta_id,p.nombre AS planta,v.estado," + marcaPagoSimuladoSQL + ",v.programado_para,e.fecha_entrega FROM viajes_aridos v JOIN plantas p ON p.id=v.planta_id JOIN retiros_aridos r ON r.id=v.retiro_id JOIN ordenes_pago_aridos o ON o.id=r.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos pe ON pe.id=c.pedido_id LEFT JOIN entregas e ON e.id=v.entrega_id", "pe.solicitante_id", "v.planta_id", "e.fecha_entrega"},
	"choferes":    {[]string{"operador_chancadora", "mop"}, "SELECT id,nombre FROM choferes WHERE activo=1", "", "", ""},
	"vehiculos":   {[]string{"operador_chancadora", "mop"}, "SELECT id,patente FROM vehiculos WHERE activo=1", "", "", ""},
	"abonos":      {[]string{"tesoreria", "mop"}, "SELECT abono_id AS id,origen,referencia_bancaria,folio_liquidacion,monto_neto_clp,bruto_clp,comision_clp,ajuste_clp,diferencia_clp,estado,fecha_abono FROM vista_conciliacion_aridos", "", "", "fecha_abono"},
	"rendiciones": {[]string{"tesoreria", "mop"}, "SELECT r.id,r.folio,r.periodo_desde,r.periodo_hasta,r.estado,r.observaciones,COALESCE((SELECT SUM(a.monto_neto_clp) FROM rendiciones_aridos_abonos ra JOIN abonos_aridos a ON a.id=ra.abono_id WHERE ra.rendicion_id=r.id),0) AS neto_clp FROM rendiciones_aridos r", "", "", "r.periodo_desde"},
}

func (s *Servidor) listarFlujo(w http.ResponseWriter, r *http.Request) {
	recurso := r.PathValue("recurso")
	c, ok := consultasFlujo[recurso]
	if !ok {
		escribirError(w, 404, "recurso_inexistente", "Consulta no disponible", nil)
		return
	}
	p := perfilActual(r)
	if !p.permite(c.roles...) {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	filtros := r.URL.Query()
	ambitoTesoreria := recurso == "pagos" && filtros.Get("ambito") == "tesoreria"
	if ambitoTesoreria {
		if !p.permite("tesoreria") {
			s.errorFlujo(w, errSinPermiso)
			return
		}
		c.sql = tablasPagosFlujo + " JOIN solicitantes s ON s.id=p.solicitante_id"
		c.tiempo = "COALESCE(pa.pagado_en,pa.creado_en)"
	}
	esInventario := recurso == "inventario" || recurso == "movimientos"
	ambitoChancadora := (esInventario || recurso == "plantas") && filtros.Get("ambito") == "chancadora"
	if ambitoChancadora && !p.permite("operador_chancadora") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	esCSV := filtros.Get("formato") == "csv"
	q := c.sql
	args := []any{}
	if recurso == "clientes" {
		args = append(args, p.permite("mop") && filtros.Get("incluir_inactivos") == "1")
	}
	if strings.HasSuffix(recurso, "-lineas") || recurso == "orden-materiales" {
		id, ok := idRuta(w, r)
		if !ok {
			return
		}
		args = append(args, id)
	}
	agregar := func(cond string, value ...any) {
		sep := " WHERE "
		if strings.Contains(c.sql, " WHERE ") && recurso != "rendiciones" || len(args) > 0 {
			sep = " AND "
		}
		q += sep + cond
		args = append(args, value...)
	}
	var rolesInternos []string
	if recurso == "plantas" && filtros.Get("ambito") == "gestion-stock" {
		if !p.permite("mop") {
			s.errorFlujo(w, errSinPermiso)
			return
		}
		if !p.permite() {
			agregar("p.id IN (SELECT planta_id FROM usuarios_plantas WHERE usuario_id=?)", p.ID)
		}
	}
	for _, rol := range c.roles {
		if rol != "cliente" {
			rolesInternos = append(rolesInternos, rol)
		}
	}
	if c.alcance != "" && !p.permite(rolesInternos...) {
		agregar(c.alcance+" IN (SELECT solicitante_id FROM usuarios_solicitantes WHERE usuario_id=?)", p.ID)
	}
	if c.periodo != "" && p.permite("operador_chancadora") && !p.permite() &&
		(ambitoChancadora || !p.permite("atencion_municipal", "tesoreria", "mop")) {
		agregar(c.periodo+" IN (SELECT planta_id FROM usuarios_plantas WHERE usuario_id=?)", p.ID)
	}
	if esInventario {
		material := "i.material_id"
		if recurso == "movimientos" {
			material = "x.material_id"
			if filtros.Get("alcance") == "operativo" {
				// El saldo del movimiento sigue incluyendo las ventas y los despachos previos.
				agregar("x.tipo IN (?,?,?,?)", "inicial", "produccion", "ingreso", "ajuste")
			}
		}
		for _, filtro := range []struct{ clave, columna string }{{"planta_id", c.periodo}, {"material_id", material}, {"antes_id", "x.id"}} {
			valor := filtros.Get(filtro.clave)
			if valor == "" || (filtro.clave == "antes_id" && (recurso != "movimientos" || esCSV)) {
				continue
			}
			id, err := strconv.ParseInt(valor, 10, 64)
			if err != nil || id <= 0 {
				escribirError(w, http.StatusBadRequest, "filtro_invalido", "El filtro de inventario no es válido", nil)
				return
			}
			operador := "="
			if filtro.clave == "antes_id" {
				operador = "<"
			}
			agregar(filtro.columna+operador+"?", id)
		}
	}
	if filtros.Get("pendientes") == "1" {
		switch recurso {
		case "pedidos":
			agregar("p.estado IN (?,?)", "recibido", "en_revision")
		case "pagos":
			agregar("pa.estado=?", "en_revision")
		}
	}
	if ambitoTesoreria && !aplicarFiltrosPagosTesoreria(w, filtros, agregar) {
		return
	}
	if c.tiempo != "" {
		if desde := filtros.Get("desde"); fechaValida(desde) {
			agregar(c.tiempo+">=?", desde)
		}
		if hasta := filtros.Get("hasta"); fechaValida(hasta) {
			agregar(c.tiempo+"<DATE_ADD(?,INTERVAL 1 DAY)", hasta)
		}
	}
	switch recurso {
	case "clientes":
		if buscar := strings.TrimSpace(filtros.Get("buscar")); buscar != "" && utf8.RuneCountInString(buscar) <= 100 {
			agregar("s.nombre LIKE CONCAT('%',?,'%')", buscar)
		}
		q += " ORDER BY s.nombre LIMIT 200"
	case "inventario":
		q += " ORDER BY i.planta,i.material,i.planta_id,i.material_id"
	case "disponibilidad":
		q += " ORDER BY p.nombre,m.nombre,p.id,m.id"
	case "movimientos":
		q += " ORDER BY x.id DESC"
		if !esCSV {
			q += " LIMIT ?"
			args = append(args, limiteMovimientosInventario+1)
		}
	default:
		if c.tiempo != "" {
			q += " ORDER BY " + c.tiempo + " DESC"
			if ambitoTesoreria {
				q += ",pa.id DESC"
			}
		}
		if !esCSV {
			q += " LIMIT 500"
		}
	}
	var rows *sql.Rows
	var err error
	if ambitoTesoreria {
		rows, err = s.consultarPagosTesoreria(r.Context(), q, args)
	} else {
		rows, err = s.db.QueryContext(r.Context(), q, args...)
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	columnas, err := rows.Columns()
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	datos, err := leerFilasFlujo(rows, columnas)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if ambitoTesoreria {
		for _, fila := range datos {
			fila["comprobante_disponible"] = fmt.Sprint(fila["comprobante_disponible"]) == "1"
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	if esCSV {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename="+recurso+".csv")
		_, _ = w.Write([]byte("\xef\xbb\xbf"))
		salida := csv.NewWriter(w)
		_ = salida.Write(columnas)
		for _, fila := range datos {
			linea := make([]string, len(columnas))
			for i, k := range columnas {
				if fila[k] != nil {
					linea[i] = fmt.Sprint(fila[k])
					if v, ok := fila[k].(string); ok && strings.ContainsAny(string(firstRune(strings.TrimSpace(v))), "=+-@") {
						linea[i] = "'" + v
					}
				}
			}
			_ = salida.Write(linea)
		}
		salida.Flush()
		return
	}
	respuesta := map[string]any{"columnas": columnas, "filas": datos}
	if recurso == "movimientos" {
		var siguiente any
		if len(datos) > limiteMovimientosInventario {
			datos = datos[:limiteMovimientosInventario]
			siguiente = datos[len(datos)-1]["id"]
		}
		respuesta["filas"] = datos
		respuesta["siguiente_antes_id"] = siguiente
	}
	escribirJSON(w, 200, respuesta)
}

func firstRune(s string) rune { r, _ := utf8.DecodeRuneInString(s); return r }

func leerFilasFlujo(rows *sql.Rows, columnas []string) ([]map[string]any, error) {
	datos := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(columnas))
		ptrs := make([]any, len(columnas))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		fila := make(map[string]any, len(columnas))
		for i, k := range columnas {
			if v, ok := vals[i].([]byte); ok {
				vals[i] = string(v)
			}
			fila[k] = vals[i]
		}
		datos = append(datos, fila)
	}
	return datos, rows.Err()
}
