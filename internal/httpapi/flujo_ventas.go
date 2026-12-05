package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const precioMaximoCotizacion = 1_000_000_000

func validarLineasFlujo(lineas []lineaFlujo, cotizacion bool) error {
	if len(lineas) == 0 || len(lineas) > 100 {
		return conflicto("Agrega entre 1 y 100 materiales")
	}
	vistos := make(map[int64]bool)
	for _, l := range lineas {
		if l.Material <= 0 || vistos[l.Material] || !cantidadValida(l.Cantidad) || (cotizacion && (l.Precio <= 0 || l.Precio > precioMaximoCotizacion)) {
			return conflicto("Revisa las cantidades, precios y materiales repetidos")
		}
		vistos[l.Material] = true
	}
	return nil
}

func m3(v float64) string { return fmt.Sprintf("%.3f", v) }

func crearPedidoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	ventanilla := p.permite("atencion_municipal")
	if e.Cliente == 0 && !ventanilla {
		var id sql.NullInt64
		var cantidad int
		err := tx.QueryRowContext(ctx, `SELECT MIN(s.id), COUNT(*) FROM usuarios_solicitantes us
			JOIN solicitantes s ON s.id=us.solicitante_id
			WHERE us.usuario_id=? AND s.activo=1`, p.ID).Scan(&id, &cantidad)
		if err != nil {
			return nil, err
		}
		if cantidad == 0 {
			return nil, conflicto("Tu cuenta necesita una ficha de cliente activa")
		}
		if cantidad > 1 {
			return nil, conflicto("Selecciona la ficha a la que pertenece este pedido")
		}
		e.Cliente = id.Int64
	}
	if err := accesoCliente(ctx, tx, p, e.Cliente, "atencion_municipal"); err != nil {
		return nil, err
	}
	if e.Cliente <= 0 {
		return nil, conflicto("Selecciona o crea un cliente para este pedido")
	}
	if err := validarLineasFlujo(e.Lineas, false); err != nil {
		return nil, err
	}
	if len(e.Referencia) > 254 || len(e.Nota) > 4000 {
		return nil, conflicto("Revisa los datos de contacto y observaciones")
	}
	origen := "portal"
	if ventanilla {
		origen = "ventanilla"
	} else if strings.TrimSpace(e.Referencia) == "" {
		if err := tx.QueryRowContext(ctx, "SELECT correo FROM usuarios WHERE id=?", p.ID).Scan(&e.Referencia); err != nil {
			return nil, err
		}
	}
	return registrarPedidoFlujo(ctx, tx, p.ID, origen, e)
}

func registrarPedidoFlujo(ctx context.Context, tx *sql.Tx, usuario int64, origen string, e entradaFlujo) (int64, error) {
	id, err := insertarID(ctx, tx, "INSERT INTO pedidos_aridos(solicitante_id,origen,contacto,observaciones,creado_por) SELECT id,?,?,?,? FROM solicitantes WHERE id=? AND activo=1", origen, e.Referencia, e.Nota, usuario, e.Cliente)
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, conflicto("El solicitante no está activo")
	}
	for _, l := range e.Lineas {
		err = cambioRequerido(tx.ExecContext(ctx, "INSERT INTO pedidos_aridos_materiales SELECT ?,id,? FROM materiales WHERE id=? AND activo=1 AND unidad_medida='m3'", id, m3(l.Cantidad), l.Material))
		if err != nil {
			return 0, err
		}
	}
	return id, nil
}

func cotizarFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if err := validarLineasFlujo(e.Lineas, true); err != nil {
		return nil, err
	}
	if !fechaValida(e.Hasta) {
		return nil, conflicto("Indica la fecha de vigencia")
	}
	if e.Hasta < time.Now().UTC().Format(time.DateOnly) {
		return nil, conflicto("La vigencia no puede terminar antes de hoy")
	}
	if err := cambioRequerido(tx.ExecContext(ctx, "UPDATE pedidos_aridos SET estado='cotizado' WHERE id=? AND estado IN ('recibido','en_revision')", e.ID)); err != nil {
		return nil, err
	}
	folio, err := folioFlujo("COT")
	if err != nil {
		return nil, err
	}
	id, err := insertarID(ctx, tx, "INSERT INTO cotizaciones_aridos(pedido_id,folio,estado,emitida_en,vence_en,emitida_por,observaciones) VALUES(?,?,'emitida',UTC_TIMESTAMP(3),TIMESTAMP(?,'23:59:59'),?,?)", e.ID, folio, e.Hasta, p.ID, e.Nota)
	if err != nil {
		return nil, err
	}
	for _, l := range e.Lineas {
		err = cambioRequerido(tx.ExecContext(ctx, "INSERT INTO cotizaciones_aridos_materiales SELECT ?,id,?,? FROM materiales WHERE id=? AND activo=1 AND unidad_medida='m3'", id, m3(l.Cantidad), l.Precio, l.Material))
		if err != nil {
			return nil, err
		}
	}
	if err := comprobarExistenciasCotizacion(ctx, tx, id); err != nil {
		return nil, err
	}
	return id, nil
}

func comprobarExistenciasCotizacion(ctx context.Context, tx *sql.Tx, id int64) error {
	var hayStock bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM plantas p WHERE p.activa=1 AND NOT EXISTS(SELECT 1 FROM cotizaciones_aridos_materiales c LEFT JOIN inventario_aridos i ON i.planta_id=p.id AND i.material_id=c.material_id WHERE c.cotizacion_id=? AND (i.material_id IS NULL OR i.fisico_m3-i.reservado_m3<c.cantidad_m3)))", id).Scan(&hayStock)
	if err == nil && !hayStock {
		return conflicto("Ninguna planta tiene stock libre suficiente para todos los materiales")
	}
	return err
}

func decidirCotizacion(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo, aceptar bool) (any, error) {
	var cliente int64
	if err := tx.QueryRowContext(ctx, "SELECT pe.solicitante_id FROM cotizaciones_aridos c JOIN pedidos_aridos pe ON pe.id=c.pedido_id WHERE c.id=?", e.ID).Scan(&cliente); err != nil {
		return nil, err
	}
	if err := accesoCliente(ctx, tx, p, cliente, "atencion_municipal"); err != nil {
		return nil, err
	}
	if aceptar {
		return e.ID, aceptarCotizacionRegistrada(ctx, tx, p.ID, e.ID)
	}
	if err := cambioRequerido(tx.ExecContext(ctx, "UPDATE cotizaciones_aridos SET estado='rechazada' WHERE id=? AND estado='emitida'", e.ID)); err != nil {
		return nil, err
	}
	return e.ID, cambioRequerido(tx.ExecContext(ctx, "UPDATE pedidos_aridos p JOIN cotizaciones_aridos c ON c.pedido_id=p.id SET p.estado='cerrado' WHERE c.id=? AND p.estado='cotizado'", e.ID))
}

func aceptarCotizacionRegistrada(ctx context.Context, tx *sql.Tx, usuario, cotizacion int64) error {
	return cambioRequerido(tx.ExecContext(ctx, "UPDATE cotizaciones_aridos SET estado='aceptada',aceptada_en=UTC_TIMESTAMP(3),aceptada_por=? WHERE id=? AND estado='emitida' AND vence_en>=UTC_TIMESTAMP(3)", usuario, cotizacion))
}

func aceptarFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	return decidirCotizacion(ctx, tx, p, e, true)
}

func rechazarCotizacionFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	return decidirCotizacion(ctx, tx, p, e, false)
}

func emitirOrdenFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	return emitirOrdenConCuenta(ctx, tx, p, e, false)
}

func emitirOrdenConCuenta(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo, simulada bool) (any, error) {
	var estado string
	if err := tx.QueryRowContext(ctx, "SELECT estado FROM cotizaciones_aridos WHERE id=? FOR UPDATE", e.ID).Scan(&estado); err != nil {
		return nil, err
	}
	if estado != "aceptada" {
		return nil, conflicto("La cotización debe estar aceptada")
	}
	var titular, banco, tipo, numero string
	if err := tx.QueryRowContext(ctx, `SELECT titular,banco,tipo_cuenta,numero_cuenta FROM cuentas_recaudadoras
		WHERE id=? AND activa=1 AND (codigo=?)=?`, e.Cuenta, codigoCuentaCompraPrueba, simulada).Scan(&titular, &banco, &tipo, &numero); err != nil {
		return nil, err
	}
	var monto int64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(ROUND(cantidad_m3*precio_unitario_clp,0)),0) FROM cotizaciones_aridos_materiales WHERE cotizacion_id=?", e.ID).Scan(&monto); err != nil {
		return nil, err
	}
	if monto <= 0 {
		return nil, conflicto("El total de la cotización debe ser mayor a cero")
	}
	if err := comprobarExistenciasCotizacion(ctx, tx, e.ID); err != nil {
		return nil, err
	}
	folio, err := folioFlujo("AR")
	if err != nil {
		return nil, err
	}
	instrucciones := fmt.Sprintf("%s · %s · %s · %s\nIdentifica el pago con el folio %s.", titular, banco, tipo, numero, folio)
	if strings.TrimSpace(e.Nota) != "" {
		instrucciones += "\n" + e.Nota
	}
	return insertarID(ctx, tx, "INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por) VALUES(?,?,?,?,?,?)", folio, e.ID, e.Cuenta, monto, instrucciones, p.ID)
}

type ordenFlujo struct {
	id, cliente, cuenta, monto int64
	solicitud                  sql.NullInt64
	estado                     string
	cuentaSimulada             bool
	cuentaMunicipal            bool
}

func leerOrden(ctx context.Context, tx *sql.Tx, id int64) (ordenFlujo, error) {
	o := ordenFlujo{id: id}
	err := tx.QueryRowContext(ctx, `SELECT p.solicitante_id,o.cuenta_recaudadora_id,o.monto_clp,o.solicitud_id,o.estado,a.codigo=?,a.codigo=?
		FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id
		JOIN cuentas_recaudadoras a ON a.id=o.cuenta_recaudadora_id WHERE o.id=? FOR UPDATE OF o`, codigoCuentaCompraPrueba, cuentaCajaTramites, id).
		Scan(&o.cliente, &o.cuenta, &o.monto, &o.solicitud, &o.estado, &o.cuentaSimulada, &o.cuentaMunicipal)
	return o, err
}

func saldoFlujo(ctx context.Context, tx *sql.Tx, id int64) (int64, error) {
	var saldo int64
	err := tx.QueryRowContext(ctx, "SELECT saldo_clp FROM vista_saldo_cobro_aridos WHERE orden_id=?", id).Scan(&saldo)
	return saldo, err
}

func informarPagoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	o, err := leerOrden(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	if err = accesoCliente(ctx, tx, p, o.cliente, "tesoreria"); err != nil {
		return nil, err
	}
	if o.cuentaMunicipal {
		return nil, conflicto("Registra el comprobante de Caja desde Trámites municipales")
	}
	if o.cuentaSimulada {
		return nil, conflicto("Esta orden corresponde a un pago de prueba")
	}
	if directa, err := esCompraDirecta(ctx, tx, e.ID); err != nil {
		return nil, err
	} else if directa {
		return nil, conflicto("Usa el pago en línea disponible en la ficha de esta compra")
	}
	if o.estado != "emitida" || e.Monto <= 0 || !fechaValida(e.Fecha) || validarLargo("Referencia", e.Referencia, 1, 100) != nil {
		return nil, conflicto("Indica monto, fecha y referencia del comprobante para una orden vigente")
	}
	saldo, err := saldoFlujo(ctx, tx, e.ID)
	if err != nil {
		return nil, err
	}
	if saldo <= 0 {
		return nil, conflicto("La orden ya está pagada")
	}
	return insertarID(ctx, tx, "INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,estado,monto_clp,pagado_en,creado_por,observaciones) VALUES(?,?,'banco','en_revision',?,?,?,?)", e.ID, o.cuenta, e.Monto, e.Fecha, p.ID, e.Referencia)
}

func (s *Servidor) confirmarPagoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	var orden int64
	if err := tx.QueryRowContext(ctx, "SELECT orden_id FROM pagos_aridos WHERE id=?", e.ID).Scan(&orden); err != nil {
		return nil, err
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if o.cuentaMunicipal {
		return nil, conflicto("Registra el comprobante de Caja desde Trámites municipales")
	}
	if o.cuentaSimulada {
		return nil, conflicto("Esta orden corresponde a un pago de prueba")
	}
	if o.estado != "emitida" || !fechaValida(e.Fecha) || validarLargo("Referencia bancaria", e.Referencia, 1, 120) != nil {
		return nil, conflicto("Indica la fecha de abono y la referencia de cartola")
	}
	var monto int64
	if err = tx.QueryRowContext(ctx, "SELECT monto_clp FROM pagos_aridos WHERE id=? AND canal='banco' AND estado='en_revision' FOR UPDATE", e.ID).Scan(&monto); err != nil {
		return nil, err
	}
	saldo, err := saldoFlujo(ctx, tx, orden)
	if err != nil {
		return nil, err
	}
	if e.Monto != monto || monto > saldo {
		return nil, conflicto("El monto de la cartola debe coincidir con el comprobante y el saldo de la orden")
	}
	abono, err := insertarID(ctx, tx, "INSERT INTO abonos_aridos(cuenta_recaudadora_id,origen,referencia_bancaria,fecha_abono,monto_neto_clp,estado,conciliado_por,conciliado_en) VALUES(?,'banco',?,?,?,'conciliado',?,UTC_TIMESTAMP(3))", o.cuenta, e.Referencia, e.Fecha, monto, p.ID)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO abonos_aridos_pagos(abono_id,pago_id,cuenta_recaudadora_id,bruto_clp) VALUES(?,?,?,?)", abono, e.ID, o.cuenta, monto); err != nil {
		return nil, err
	}
	if err := cambioRequerido(tx.ExecContext(ctx, "UPDATE pagos_aridos SET estado='confirmado',confirmado_en=UTC_TIMESTAMP(3),confirmado_por=? WHERE id=? AND estado='en_revision'", p.ID, e.ID)); err != nil {
		return nil, err
	}
	if monto == saldo {
		return e.ID, s.registrarRetiroTransferenciaPresencial(ctx, tx, orden)
	}
	return e.ID, nil
}

func rechazarPagoFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if validarLargo("Motivo", e.Nota, 1, 255) != nil {
		return nil, conflicto("Indica el motivo del rechazo")
	}
	return e.ID, cambioRequerido(tx.ExecContext(ctx, "UPDATE pagos_aridos SET estado='rechazado',confirmado_por=?,observaciones=CONCAT_WS(' · ',observaciones,?) WHERE id=? AND canal='banco' AND estado='en_revision'", p.ID, e.Nota, e.ID))
}
