package httpapi

import (
	"context"
	"database/sql"
	"sort"
	"strings"
)

func movimientoFlujo(ctx context.Context, tx *sql.Tx, p perfil, planta, material int64, retiro, viaje any, tipo, motivo, fecha string, fisico, reservado float64) error {
	folio, err := folioFlujo("INV")
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO movimientos_inventario_aridos(
		operacion,planta_id,material_id,retiro_id,viaje_id,tipo,cambio_fisico_m3,cambio_reservado_m3,
		motivo,fecha_operativa,registrado_por,registrado_en) VALUES(?,?,?,?,?,?,?,?,?,COALESCE(NULLIF(?,''),UTC_DATE()),?,UTC_TIMESTAMP(3))`,
		folio, planta, material, retiro, viaje, tipo, m3(fisico), m3(reservado), motivo, fecha, p.ID)
	return err
}

func moverStockFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if err := accesoPlanta(ctx, tx, p, e.Planta); err != nil {
		return nil, err
	}
	if len(e.Lineas) != 1 || e.Lineas[0].Material <= 0 || validarLargo("Motivo", e.Nota, 1, 255) != nil {
		return nil, conflicto("Indica un material, cantidad y motivo")
	}
	l := e.Lineas[0]
	valido := cantidadValida(l.Cantidad)
	switch e.Tipo {
	case "inicial":
		valido = valido || l.Cantidad == 0
	case "produccion", "ingreso":
	case "ajuste":
		valido = valido || cantidadValida(-l.Cantidad)
	default:
		valido = false
	}
	if !valido {
		return nil, conflicto("La cantidad no es válida para el movimiento")
	}
	if e.Tipo == "inicial" {
		err := cambioRequerido(tx.ExecContext(ctx, `INSERT INTO inventario_aridos(planta_id,material_id,fisico_m3)
			SELECT p.id,m.id,? FROM plantas p JOIN materiales m ON m.id=?
			WHERE p.id=? AND p.activa=1 AND m.activo=1 AND m.unidad_medida='m3'`,
			m3(l.Cantidad), l.Material, e.Planta))
		if duplicadoRegistro(err) {
			return nil, conflicto("El saldo inicial ya está registrado para esta planta y material. Usa Registrar producción o Ajustar stock.")
		}
		if _, sinCambios := err.(*conflictoError); sinCambios {
			return nil, conflicto("Selecciona una planta y un material activos. El material debe medirse en m³.")
		}
		if err != nil {
			return nil, err
		}
	} else {
		cantidad := m3(l.Cantidad)
		err := cambioRequerido(tx.ExecContext(ctx, `UPDATE inventario_aridos i
			JOIN plantas p ON p.id=i.planta_id AND p.activa=1
			JOIN materiales m ON m.id=i.material_id AND m.activo=1 AND m.unidad_medida='m3'
			SET i.fisico_m3=i.fisico_m3+?
			WHERE i.planta_id=? AND i.material_id=? AND i.fisico_m3+?>=i.reservado_m3`,
			cantidad, e.Planta, l.Material, cantidad))
		if _, sinCambios := err.(*conflictoError); sinCambios {
			if l.Cantidad < 0 {
				return nil, conflicto("Solo puedes quitar el stock disponible de un material activo con saldo inicial registrado.")
			}
			return nil, conflicto("Registra el saldo inicial y verifica que la planta y el material estén activos.")
		}
		if err != nil {
			return nil, err
		}
	}
	return e.Planta, movimientoFlujo(ctx, tx, p, e.Planta, l.Material, nil, nil, e.Tipo, strings.TrimSpace(e.Nota), "", l.Cantidad, 0)
}

func autorizarRetiroFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	o, err := leerOrden(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	if o.cuentaMunicipal {
		return nil, conflicto("Este trámite requiere visación del MOP después del pago municipal")
	}
	digital, err := hayRetiroDigitalFlujo(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	if digital {
		return nil, conflicto("Esta compra requiere validación de identidad y comprobante en el MOP")
	}
	return autorizarOrdenRetiroFlujo(ctx, tx, p, e, o)
}

func hayRetiroDigitalFlujo(ctx context.Context, tx *sql.Tx, orden int64) (bool, error) {
	const pagoSimulado = `EXISTS(SELECT 1 FROM pagos_aridos WHERE orden_id=? AND canal='simulado' AND estado='confirmado')`
	var digital bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM control_retiros_aridos WHERE orden_id=?) OR `+pagoSimulado, orden, orden).Scan(&digital)
	if tablaMySQLNoExiste(err) {
		err = tx.QueryRowContext(ctx, `SELECT `+pagoSimulado, orden).Scan(&digital)
	}
	return digital, err
}

func autorizarOrdenRetiroFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo, o ordenFlujo) (int64, error) {
	saldo, err := saldoFlujo(ctx, tx, e.ID)
	if err != nil {
		return 0, err
	}
	if saldo != 0 || o.estado != "emitida" || o.solicitud.Valid {
		return 0, conflicto("La orden debe estar vigente, pagada por el monto exacto y sin retiro previo")
	}
	var planta int64
	if err = tx.QueryRowContext(ctx, "SELECT id FROM plantas WHERE id=? AND activa=1", e.Planta).Scan(&planta); err != nil {
		return 0, err
	}
	if (e.Tipo != "cim" && e.Tipo != "centro_costo") || validarLargo("Referencia", e.Nombre, 1, 64) != nil {
		return 0, conflicto("Indica el tipo y el código de referencia CIM o centro de costo")
	}
	solicitud, err := insertarID(ctx, tx, "INSERT INTO solicitudes(tipo_referencia,codigo_referencia,anio,solicitante_id,fecha_compra,numero_memo,numero_cea) SELECT ?,?,YEAR(emitida_en),?,DATE(emitida_en),NULLIF(?,''),NULLIF(?,'') FROM ordenes_pago_aridos WHERE id=?", e.Tipo, e.Nombre, o.cliente, e.Referencia, e.Codigo, e.ID)
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO solicitudes_materiales(solicitud_id,material_id,cantidad_comprada,precio_unitario_aplicado_clp) SELECT ?,cm.material_id,cm.cantidad_m3,cm.precio_unitario_clp FROM ordenes_pago_aridos o JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=o.cotizacion_id WHERE o.id=?", solicitud, e.ID); err != nil {
		return 0, err
	}
	if o.cuentaMunicipal {
		// La autorización inicial ya comprometió el material en la planta del trámite.
		var retiro int64
		err = tx.QueryRowContext(ctx, `SELECT r.id FROM retiros_aridos r
			JOIN tramites_municipales_aridos t ON t.orden_id=r.orden_id
			WHERE r.orden_id=? AND r.estado='pendiente_visacion' AND t.planta_id=? AND t.pago_id IS NOT NULL AND t.anulado_en IS NULL
			FOR UPDATE OF r`, e.ID, planta).Scan(&retiro)
		if err == sql.ErrNoRows {
			return 0, conflicto("Verifica el pago de Caja y la planta reservada en el trámite")
		}
		if err != nil {
			return 0, err
		}
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE retiros_aridos SET estado='autorizado',autorizado_por=?,autorizado_en=UTC_TIMESTAMP(3) WHERE id=?", p.ID, retiro)); err != nil {
			return 0, err
		}
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE ordenes_pago_aridos SET solicitud_id=? WHERE id=?", solicitud, e.ID)); err != nil {
			return 0, err
		}
		return retiro, nil
	}
	retiro, err := insertarID(ctx, tx, "INSERT INTO retiros_aridos(orden_id,autorizado_por) VALUES(?,?)", e.ID, p.ID)
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT material_id,cantidad_comprada FROM solicitudes_materiales WHERE solicitud_id=? ORDER BY material_id", solicitud)
	if err != nil {
		return 0, err
	}
	var lineas []lineaFlujo
	for rows.Next() {
		var l lineaFlujo
		if err = rows.Scan(&l.Material, &l.Cantidad); err != nil {
			rows.Close()
			return 0, err
		}
		lineas = append(lineas, l)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	if len(lineas) == 0 {
		return 0, conflicto("La orden no contiene materiales")
	}
	for _, l := range lineas {
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE inventario_aridos SET reservado_m3=reservado_m3+? WHERE planta_id=? AND material_id=? AND fisico_m3-reservado_m3>=?", m3(l.Cantidad), planta, l.Material, m3(l.Cantidad))); err != nil {
			return 0, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO reservas_aridos(retiro_id,planta_id,material_id,cantidad_m3) VALUES(?,?,?,?)", retiro, planta, l.Material, m3(l.Cantidad)); err != nil {
			return 0, err
		}
		if err = movimientoFlujo(ctx, tx, p, planta, l.Material, retiro, nil, "reserva", "Autorización de retiro", "", 0, l.Cantidad); err != nil {
			return 0, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE ordenes_pago_aridos SET solicitud_id=? WHERE id=?", solicitud, e.ID); err != nil {
		return 0, err
	}
	return retiro, nil
}

func coordinarViajeFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	var orden int64
	if err := tx.QueryRowContext(ctx, "SELECT orden_id FROM retiros_aridos WHERE id=?", e.ID).Scan(&orden); err != nil {
		return nil, err
	}
	digital, err := hayRetiroDigitalFlujo(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if digital {
		return nil, conflicto("Abre la ficha QR del retiro para registrar la entrega")
	}
	return coordinarViajeAutorizadoFlujo(ctx, tx, p, e)
}

func coordinarViajeAutorizadoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (int64, error) {
	if err := accesoPlanta(ctx, tx, p, e.Planta); err != nil {
		return 0, err
	}
	if !fechaValida(e.Fecha) {
		return 0, conflicto("Indica la fecha del viaje")
	}
	id, err := insertarID(ctx, tx, "INSERT INTO viajes_aridos(retiro_id,planta_id,programado_para,estado,observaciones,coordinado_por) SELECT r.id,?,?,'programado',?,? FROM retiros_aridos r WHERE r.id=? AND r.estado='autorizado' AND EXISTS(SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=r.id AND a.planta_id=? AND a.cantidad_m3>a.entregado_m3+a.liberado_m3)", e.Planta, e.Fecha, e.Nota, p.ID, e.ID, e.Planta)
	if err == nil && id == 0 {
		return 0, conflicto("El retiro no tiene material pendiente en esa planta")
	}
	return id, err
}

func despacharFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	return despacharViajeFlujo(ctx, tx, p, e, false)
}

func despacharViajeFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo, desdeQR bool) (any, error) {
	if err := validarLineasFlujo(e.Lineas, false); err != nil {
		return nil, err
	}
	if !fechaValida(e.Fecha) || e.Chofer <= 0 || e.Vehiculo <= 0 {
		return nil, conflicto("Indica fecha efectiva, chofer y vehículo")
	}
	var orden, planta, retiro int64
	if err := tx.QueryRowContext(ctx, "SELECT r.orden_id,v.planta_id,v.retiro_id FROM viajes_aridos v JOIN retiros_aridos r ON r.id=v.retiro_id WHERE v.id=?", e.ID).Scan(&orden, &planta, &retiro); err != nil {
		return nil, err
	}
	if err := accesoPlanta(ctx, tx, p, planta); err != nil {
		return nil, err
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if !desdeQR {
		digital, err := hayRetiroDigitalFlujo(ctx, tx, orden)
		if err != nil {
			return nil, err
		}
		if digital {
			return nil, conflicto("Abre la ficha QR del retiro para registrar la entrega")
		}
	}
	saldo, err := saldoFlujo(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if !o.solicitud.Valid || o.estado != "emitida" || saldo != 0 {
		return nil, conflicto("La orden no tiene pago completo y autorización vigente")
	}
	var estadoViaje, estadoRetiro string
	if err = tx.QueryRowContext(ctx, "SELECT v.estado,r.estado FROM viajes_aridos v JOIN retiros_aridos r ON r.id=v.retiro_id WHERE v.id=? FOR UPDATE", e.ID).Scan(&estadoViaje, &estadoRetiro); err != nil {
		return nil, err
	}
	if estadoViaje != "programado" || estadoRetiro != "autorizado" {
		return nil, conflicto("El viaje ya se despachó o el retiro está cerrado")
	}
	if err = validarCatalogoActivo(ctx, tx, "choferes", &e.Chofer, "chofer_invalido", "El chofer no está activo"); err != nil {
		return nil, err
	}
	if err = validarCatalogoActivo(ctx, tx, "vehiculos", &e.Vehiculo, "vehiculo_invalido", "El vehículo no está activo"); err != nil {
		return nil, err
	}
	id, err := insertarID(ctx, tx, "INSERT INTO entregas(solicitud_id,fecha_entrega,chofer_id,vehiculo_id,observaciones) VALUES(?,?,?,?,?)", o.solicitud.Int64, e.Fecha, e.Chofer, e.Vehiculo, e.Nota)
	if err != nil {
		return nil, err
	}
	sort.Slice(e.Lineas, func(i, j int) bool { return e.Lineas[i].Material < e.Lineas[j].Material })
	for _, l := range e.Lineas {
		q := m3(l.Cantidad)
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE inventario_aridos SET fisico_m3=fisico_m3-?,reservado_m3=reservado_m3-? WHERE planta_id=? AND material_id=? AND reservado_m3>=?", q, q, planta, l.Material, q)); err != nil {
			return nil, err
		}
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE reservas_aridos SET entregado_m3=entregado_m3+? WHERE retiro_id=? AND planta_id=? AND material_id=? AND cantidad_m3-entregado_m3-liberado_m3>=?", q, retiro, planta, l.Material, q)); err != nil {
			return nil, err
		}
		if err = cambioRequerido(tx.ExecContext(ctx, "INSERT INTO entregas_materiales(entrega_id,solicitud_material_id,cantidad_entregada) SELECT ?,id,? FROM solicitudes_materiales WHERE solicitud_id=? AND material_id=?", id, q, o.solicitud.Int64, l.Material)); err != nil {
			return nil, err
		}
		if err = movimientoFlujo(ctx, tx, p, planta, l.Material, retiro, e.ID, "despacho", "Carga de camión", e.Fecha, -l.Cantidad, -l.Cantidad); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE viajes_aridos SET estado='despachado',entrega_id=?,registrado_por=? WHERE id=?", id, p.ID, e.ID); err != nil {
		return nil, err
	}
	var pendientes int
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM reservas_aridos WHERE retiro_id=? AND cantidad_m3>entregado_m3+liberado_m3", retiro).Scan(&pendientes); err != nil {
		return nil, err
	}
	if pendientes == 0 {
		if _, err = tx.ExecContext(ctx, "UPDATE retiros_aridos SET estado='cerrado',cerrado_en=UTC_TIMESTAMP(3) WHERE id=?", retiro); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE ordenes_pago_aridos SET estado='cerrada' WHERE id=?", orden); err != nil {
			return nil, err
		}
	}
	return id, nil
}

func revertirDespachoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if validarLargo("Motivo", e.Nota, 3, 255) != nil {
		return nil, conflicto("Explica la corrección o devolución física del material")
	}
	var orden, planta, retiro, entrega int64
	err := tx.QueryRowContext(ctx, "SELECT r.orden_id,v.planta_id,r.id,v.entrega_id FROM viajes_aridos v JOIN retiros_aridos r ON r.id=v.retiro_id WHERE v.id=? AND v.estado='despachado'", e.ID).Scan(&orden, &planta, &retiro, &entrega)
	if err != nil {
		return nil, err
	}
	if err = accesoPlanta(ctx, tx, p, planta); err != nil {
		return nil, err
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if !o.solicitud.Valid || o.estado != "emitida" && o.estado != "cerrada" {
		return nil, conflicto("La orden no está disponible para corregir")
	}
	if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE viajes_aridos SET estado='cancelado',observaciones=CONCAT_WS(' · ',observaciones,?) WHERE id=? AND estado='despachado'", e.Nota, e.ID)); err != nil {
		return nil, err
	}
	if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE entregas SET estado='anulada',observaciones=CONCAT_WS(' · ',observaciones,?) WHERE id=? AND solicitud_id=? AND estado='confirmada'", e.Nota, entrega, o.solicitud.Int64)); err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT material_id,-cambio_fisico_m3 FROM movimientos_inventario_aridos WHERE viaje_id=? AND tipo='despacho' ORDER BY material_id", e.ID)
	if err != nil {
		return nil, err
	}
	var lineas []lineaFlujo
	for rows.Next() {
		var l lineaFlujo
		if err = rows.Scan(&l.Material, &l.Cantidad); err != nil {
			rows.Close()
			return nil, err
		}
		lineas = append(lineas, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if len(lineas) == 0 {
		return nil, conflicto("El viaje no tiene movimientos registrados")
	}
	for _, l := range lineas {
		q := m3(l.Cantidad)
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE inventario_aridos SET fisico_m3=fisico_m3+?,reservado_m3=reservado_m3+? WHERE planta_id=? AND material_id=?", q, q, planta, l.Material)); err != nil {
			return nil, err
		}
		if err = cambioRequerido(tx.ExecContext(ctx, "UPDATE reservas_aridos SET entregado_m3=entregado_m3-? WHERE retiro_id=? AND planta_id=? AND material_id=? AND entregado_m3>=?", q, retiro, planta, l.Material, q)); err != nil {
			return nil, err
		}
		if err = movimientoFlujo(ctx, tx, p, planta, l.Material, retiro, e.ID, "reversa", e.Nota, "", l.Cantidad, l.Cantidad); err != nil {
			return nil, err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE retiros_aridos SET estado='autorizado',cerrado_en=NULL WHERE id=? AND estado='cerrado'", retiro); err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE ordenes_pago_aridos SET estado='emitida' WHERE id=? AND estado='cerrada'", orden)
	return entrega, err
}
