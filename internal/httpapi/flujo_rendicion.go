package httpapi

import (
	"context"
	"database/sql"
	"sort"
)

func conciliarFlow(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if len(e.IDs) == 0 || len(e.IDs) > 500 || !fechaValida(e.Fecha) || e.Neto < 0 || validarLargo("Referencia", e.Referencia, 1, 120) != nil || validarLargo("Liquidación", e.Codigo, 1, 120) != nil {
		return nil, conflicto("Indica pagos, movimiento bancario, folio, monto neto y fecha")
	}
	comisiones := map[int64]int64{}
	for _, l := range e.Lineas {
		if l.Precio < 0 {
			return nil, conflicto("La comisión no puede ser negativa")
		}
		comisiones[l.Material] = l.Precio
	}
	id, err := insertarID(ctx, tx, "INSERT INTO abonos_aridos(cuenta_recaudadora_id,origen,referencia_bancaria,folio_liquidacion,fecha_abono,monto_neto_clp,estado) VALUES(?,'flow',?,?,?,?,'pendiente')", e.Cuenta, e.Referencia, e.Codigo, e.Fecha, e.Neto)
	if err != nil {
		return nil, err
	}
	sort.Slice(e.IDs, func(i, j int) bool { return e.IDs[i] < e.IDs[j] })
	var total int64
	for _, pago := range e.IDs {
		var bruto int64
		if err = tx.QueryRowContext(ctx, "SELECT monto_clp FROM pagos_aridos WHERE id=? AND cuenta_recaudadora_id=? AND canal='flow' AND estado='confirmado' FOR UPDATE", pago, e.Cuenta).Scan(&bruto); err != nil {
			return nil, err
		}
		comision := comisiones[pago]
		if comision > bruto {
			return nil, conflicto("La comisión excede el pago")
		}
		total += bruto - comision
		if _, err = tx.ExecContext(ctx, "INSERT INTO abonos_aridos_pagos(abono_id,pago_id,cuenta_recaudadora_id,bruto_clp,comision_clp) VALUES(?,?,?,?,?)", id, pago, e.Cuenta, bruto, comision); err != nil {
			return nil, err
		}
	}
	if total != e.Neto {
		return nil, conflicto("El total de pagos menos comisiones difiere del abono")
	}
	return id, cambioRequerido(tx.ExecContext(ctx, "UPDATE abonos_aridos SET estado='conciliado',conciliado_por=?,conciliado_en=UTC_TIMESTAMP(3) WHERE id=?", p.ID, id))
}

func rendirFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if len(e.IDs) == 0 || len(e.IDs) > 500 || !fechaValida(e.Fecha) || !fechaValida(e.Hasta) || e.Fecha > e.Hasta {
		return nil, conflicto("Indica período y abonos conciliados")
	}
	folio, err := folioFlujo("REN")
	if err != nil {
		return nil, err
	}
	id, err := insertarID(ctx, tx, "INSERT INTO rendiciones_aridos(cuenta_recaudadora_id,folio,periodo_desde,periodo_hasta,estado,preparado_por,emitido_en,observaciones) VALUES(?,?,?,?,'emitida',?,UTC_TIMESTAMP(3),?)", e.Cuenta, folio, e.Fecha, e.Hasta, p.ID, e.Nota)
	if err != nil {
		return nil, err
	}
	for _, abono := range e.IDs {
		if err = cambioRequerido(tx.ExecContext(ctx, "INSERT INTO rendiciones_aridos_abonos(rendicion_id,abono_id,cuenta_recaudadora_id) SELECT ?,id,cuenta_recaudadora_id FROM abonos_aridos WHERE id=? AND cuenta_recaudadora_id=? AND estado='conciliado' AND fecha_abono BETWEEN ? AND ?", id, abono, e.Cuenta, e.Fecha, e.Hasta)); err != nil {
			return nil, err
		}
	}
	return id, nil
}

func revisarRendicionFlujo(ctx context.Context, tx *sql.Tx, p perfil, e entradaFlujo) (any, error) {
	if e.Tipo != "revisada" && e.Tipo != "observada" {
		return nil, conflicto("Selecciona revisada u observada")
	}
	if e.Tipo == "observada" && e.Nota == "" {
		return nil, conflicto("Indica la observación")
	}
	return e.ID, cambioRequerido(tx.ExecContext(ctx, "UPDATE rendiciones_aridos SET estado=?,revisado_por=?,revisado_en=UTC_TIMESTAMP(3),observaciones=CONCAT_WS(' · ',observaciones,NULLIF(?,'')) WHERE id=? AND estado IN ('emitida','observada')", e.Tipo, p.ID, e.Nota, e.ID))
}
