package httpapi

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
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

var consultasFlujo = map[string]consultaFlujo{
	"usuarios": {nil, `SELECT u.id,u.nombre,u.correo,
		COALESCE((SELECT GROUP_CONCAT(r.nombre ORDER BY r.nombre SEPARATOR ' | ')
			FROM usuarios_roles ur JOIN roles r ON r.codigo=ur.rol_codigo WHERE ur.usuario_id=u.id),'') AS perfiles,
		COALESCE((SELECT GROUP_CONCAT(p.nombre ORDER BY p.nombre SEPARATOR ' | ')
			FROM usuarios_plantas up JOIN plantas p ON p.id=up.planta_id WHERE up.usuario_id=u.id),'') AS plantas,
		u.activo FROM usuarios u`, "", "", ""},
	"roles": {nil, "SELECT codigo,nombre FROM roles", "", "", ""},
	"clientes": {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, `SELECT s.id,s.nombre,s.tipo,s.activo,` + accesoPortalSolicitanteSQL + ` AS acceso_portal
		FROM solicitantes s WHERE (s.activo=1 OR ?=1)`, "s.id", "", ""},
	"historico-cliente": {[]string{"cliente"}, `SELECT r.codigo_referencia AS numero_referencia,r.tipo_referencia,r.nombre_solicitante,r.fecha_compra,
		r.cantidad_total_comprada AS total_comprado,r.cantidad_total_entregada AS total_entregado,r.cantidad_total_pendiente AS total_pendiente,r.estado_cumplimiento
		FROM vista_resumen_solicitudes r WHERE NOT EXISTS(SELECT 1 FROM ordenes_pago_aridos o WHERE o.solicitud_id=r.solicitud_id)`, "r.solicitante_id", "", "r.fecha_compra"},
	"materiales":    {[]string{"cliente", "atencion_municipal", "operador_chancadora", "tesoreria", "mop"}, "SELECT id,nombre,precio_unitario_actual_clp AS precio FROM materiales WHERE activo=1 AND unidad_medida='m3'", "", "", ""},
	"plantas":       {[]string{"operador_chancadora", "atencion_municipal", "tesoreria", "mop"}, "SELECT p.id,p.nombre,p.codigo,p.ubicacion FROM plantas p WHERE p.activa=1", "", "p.id", ""},
	"cuentas":       {[]string{"atencion_municipal", "tesoreria"}, "SELECT id,titular,banco,activa,admite_flow FROM cuentas_recaudadoras", "", "", ""},
	"pedidos":       {[]string{"cliente", "atencion_municipal"}, "SELECT p.id,s.nombre AS cliente,p.estado,p.origen,p.contacto,p.observaciones,p.creado_en FROM pedidos_aridos p JOIN solicitantes s ON s.id=p.solicitante_id", "s.id", "", "p.creado_en"},
	"pedido-lineas": {[]string{"cliente", "atencion_municipal"}, "SELECT l.pedido_id,l.material_id,m.nombre AS material,l.cantidad_m3 FROM pedidos_aridos_materiales l JOIN pedidos_aridos p ON p.id=l.pedido_id JOIN materiales m ON m.id=l.material_id WHERE p.id=?", "p.solicitante_id", "", ""},
	"cotizaciones": {[]string{"cliente", "atencion_municipal"}, `SELECT c.id,c.folio,c.pedido_id,s.nombre AS cliente,c.estado,
		COALESCE((SELECT SUM(ROUND(l.cantidad_m3*l.precio_unitario_clp,0)) FROM cotizaciones_aridos_materiales l WHERE l.cotizacion_id=c.id),0) AS monto_clp,
		c.vence_en,c.observaciones FROM cotizaciones_aridos c JOIN pedidos_aridos p ON p.id=c.pedido_id
		JOIN solicitantes s ON s.id=p.solicitante_id WHERE c.estado<>'borrador'`, "s.id", "", "c.emitida_en"},
	"cotizacion-lineas": {[]string{"cliente", "atencion_municipal"}, "SELECT l.material_id,m.nombre AS material,l.cantidad_m3,l.precio_unitario_clp AS precio,ROUND(l.cantidad_m3*l.precio_unitario_clp) AS total_clp FROM cotizaciones_aridos_materiales l JOIN cotizaciones_aridos c ON c.id=l.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN materiales m ON m.id=l.material_id WHERE c.id=? AND c.estado<>'borrador'", "p.solicitante_id", "", ""},
	"ordenes":           {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, "SELECT o.id,o.folio,s.nombre AS cliente,o.estado,o.monto_clp,b.pagado_clp,b.saldo_clp,o.emitida_en,o.instrucciones_pago,sl.numero_memo,sl.numero_cea FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN solicitantes s ON s.id=p.solicitante_id JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id LEFT JOIN solicitudes sl ON sl.id=o.solicitud_id", "s.id", "", "o.emitida_en"},
	"orden-materiales":  {[]string{"cliente", "atencion_municipal", "tesoreria", "mop"}, "SELECT m.nombre AS material,cm.cantidad_m3 AS comprado_m3,COALESCE(v.cantidad_entregada,0) AS entregado_m3,cm.cantidad_m3-COALESCE(v.cantidad_entregada,0) AS pendiente_m3 FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=c.id JOIN materiales m ON m.id=cm.material_id LEFT JOIN vista_saldos_solicitud_material v ON v.solicitud_id=o.solicitud_id AND v.material_id=cm.material_id WHERE o.id=?", "p.solicitante_id", "", ""},
	"pagos":             {[]string{"cliente", "tesoreria", "mop"}, "SELECT pa.id,o.folio,pa.canal,pa.medio,pa.estado,pa.monto_clp,pa.pagado_en,CASE WHEN pa.canal='flow' AND pa.estado='pendiente' THEN NULL ELSE pa.observaciones END AS observaciones FROM pagos_aridos pa JOIN ordenes_pago_aridos o ON o.id=pa.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id", "p.solicitante_id", "", "pa.pagado_en"},
	"inventario":        {[]string{"operador_chancadora", "atencion_municipal", "tesoreria", "mop"}, "SELECT planta_id,planta,material_id,material,fisico_m3,reservado_m3,disponible_m3 FROM vista_inventario_aridos", "", "planta_id", ""},
	"movimientos":       {[]string{"operador_chancadora", "mop"}, "SELECT x.id,p.nombre AS planta,m.nombre AS material,x.tipo,x.cambio_fisico_m3,x.cambio_reservado_m3,x.motivo,x.fecha_operativa FROM movimientos_inventario_aridos x JOIN plantas p ON p.id=x.planta_id JOIN materiales m ON m.id=x.material_id", "", "x.planta_id", "x.fecha_operativa"},
	"retiros":           {[]string{"operador_chancadora", "tesoreria", "mop"}, "SELECT r.id,o.folio,r.estado,a.planta_id,m.nombre AS material,a.cantidad_m3-a.entregado_m3-a.liberado_m3 AS pendiente_m3 FROM retiros_aridos r JOIN ordenes_pago_aridos o ON o.id=r.orden_id JOIN reservas_aridos a ON a.retiro_id=r.id JOIN materiales m ON m.id=a.material_id", "", "a.planta_id", ""},
	"viajes":            {[]string{"cliente", "operador_chancadora", "tesoreria", "mop"}, "SELECT v.id,o.folio,v.retiro_id,v.planta_id,p.nombre AS planta,v.estado,v.programado_para,e.fecha_entrega FROM viajes_aridos v JOIN plantas p ON p.id=v.planta_id JOIN retiros_aridos r ON r.id=v.retiro_id JOIN ordenes_pago_aridos o ON o.id=r.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos pe ON pe.id=c.pedido_id LEFT JOIN entregas e ON e.id=v.entrega_id", "pe.solicitante_id", "v.planta_id", "e.fecha_entrega"},
	"choferes":          {[]string{"operador_chancadora"}, "SELECT id,nombre FROM choferes WHERE activo=1", "", "", ""},
	"vehiculos":         {[]string{"operador_chancadora"}, "SELECT id,patente FROM vehiculos WHERE activo=1", "", "", ""},
	"abonos":            {[]string{"tesoreria", "mop"}, "SELECT abono_id AS id,origen,referencia_bancaria,folio_liquidacion,monto_neto_clp,bruto_clp,comision_clp,ajuste_clp,diferencia_clp,estado,fecha_abono FROM vista_conciliacion_aridos", "", "", "fecha_abono"},
	"rendiciones":       {[]string{"tesoreria", "mop"}, "SELECT r.id,r.folio,r.periodo_desde,r.periodo_hasta,r.estado,r.observaciones,COALESCE((SELECT SUM(a.monto_neto_clp) FROM rendiciones_aridos_abonos ra JOIN abonos_aridos a ON a.id=ra.abono_id WHERE ra.rendicion_id=r.id),0) AS neto_clp FROM rendiciones_aridos r", "", "", "r.periodo_desde"},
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
	q := c.sql
	args := []any{}
	if recurso == "clientes" {
		args = append(args, p.permite("mop") && r.URL.Query().Get("incluir_inactivos") == "1")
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
	for _, rol := range c.roles {
		if rol != "cliente" {
			rolesInternos = append(rolesInternos, rol)
		}
	}
	if c.alcance != "" && !p.permite(rolesInternos...) {
		agregar(c.alcance+" IN (SELECT solicitante_id FROM usuarios_solicitantes WHERE usuario_id=?)", p.ID)
	}
	if c.periodo != "" && !p.permite("atencion_municipal", "tesoreria", "mop") && p.permite("operador_chancadora") {
		agregar(c.periodo+" IN (SELECT planta_id FROM usuarios_plantas WHERE usuario_id=?)", p.ID)
	}
	if r.URL.Query().Get("pendientes") == "1" {
		switch recurso {
		case "pedidos":
			agregar("p.estado IN (?,?)", "recibido", "en_revision")
		case "pagos":
			agregar("pa.estado=?", "en_revision")
		}
	}
	if c.tiempo != "" {
		if desde := r.URL.Query().Get("desde"); fechaValida(desde) {
			agregar(c.tiempo+">=?", desde)
		}
		if hasta := r.URL.Query().Get("hasta"); fechaValida(hasta) {
			agregar(c.tiempo+"<DATE_ADD(?,INTERVAL 1 DAY)", hasta)
		}
	}
	if recurso == "clientes" {
		if buscar := strings.TrimSpace(r.URL.Query().Get("buscar")); buscar != "" && utf8.RuneCountInString(buscar) <= 100 {
			agregar("s.nombre LIKE CONCAT('%',?,'%')", buscar)
		}
		q += " ORDER BY s.nombre LIMIT 200"
	} else if c.tiempo != "" {
		q += " ORDER BY " + c.tiempo + " DESC"
	}
	if r.URL.Query().Get("formato") != "csv" && recurso != "clientes" {
		q += " LIMIT 500"
	}
	rows, err := s.db.QueryContext(r.Context(), q, args...)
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
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("formato") == "csv" {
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
	escribirJSON(w, 200, map[string]any{"columnas": columnas, "filas": datos})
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
