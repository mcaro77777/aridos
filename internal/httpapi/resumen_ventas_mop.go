package httpapi

import (
	"context"
	"database/sql"
	"math"
	"net/http"
)

type avanceResumenVentasMOP struct {
	CompradoM3  float64 `json:"compradoM3"`
	EntregadoM3 float64 `json:"entregadoM3"`
	Porcentaje  int64   `json:"porcentaje"`
}

type materialResumenVentasMOP struct {
	MaterialID int64  `json:"materialId"`
	Material   string `json:"material"`
	avanceResumenVentasMOP
	PendienteM3 float64 `json:"pendienteM3"`
}

// Los indicadores y su detalle usan la misma definición de cada grupo de ventas.
func condicionEtapaResumenMOP(etapa, estado, retiro string) string {
	pago := estado + " IN ('pendiente','en_revision')"
	validacion := estado + " IN ('pendiente_validacion','confirmado')"
	autorizada := "(" + estado + "='autorizado' AND EXISTS (SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=" + retiro +
		" AND a.cantidad_m3>a.entregado_m3+a.liberado_m3))"
	retirada := estado + "='cerrado'"
	switch etapa {
	case "pendientesPago":
		return pago
	case "pendientesValidacion":
		return validacion
	case "iniciadas":
		return "(" + pago + " OR " + validacion + ")"
	case "autorizadas":
		return autorizada
	case "retiradas":
		return retirada
	case "pagadas":
		return estado + " IN ('pendiente_validacion','confirmado','autorizado','cerrado')"
	case "todas":
		return "(" + pago + " OR " + validacion + " OR " + autorizada + " OR " + retirada + ")"
	}
	return ""
}

type resumenVentasMOP struct {
	EtapasMunicipales    map[string]int64           `json:"etapasMunicipales,omitempty"`
	Iniciadas            int64                      `json:"iniciadas"`
	PendientesValidacion int64                      `json:"pendientesValidacion"`
	PendientesPago       int64                      `json:"pendientesPago"`
	Autorizadas          int64                      `json:"autorizadas"`
	Retiradas            int64                      `json:"retiradas"`
	AvanceGeneral        avanceResumenVentasMOP     `json:"avanceGeneral"`
	Materiales           []materialResumenVentasMOP `json:"materiales"`
	Cobros               cobrosResumenMOP           `json:"cobros"`
	Stock                stockResumenMOP            `json:"stock"`
	Disponibles          []disponibleResumenMOP     `json:"disponibles,omitempty"`
	Esperando            []esperaResumenMOP         `json:"esperando,omitempty"`
	Alertas              *alertasResumenMOP         `json:"alertas,omitempty"`
}

// disponibleResumenMOP indica cuánto puede autorizar el MOP de cada material.
type disponibleResumenMOP struct {
	MaterialID   int64   `json:"materialId"`
	Material     string  `json:"material"`
	FisicoM3     float64 `json:"fisicoM3"`
	ReservadoM3  float64 `json:"reservadoM3"`
	DisponibleM3 float64 `json:"disponibleM3"`
}

// esperaResumenMOP cuenta los trámites detenidos en una etapa que depende del vecino.
type esperaResumenMOP struct {
	Etapa      string `json:"etapa"`
	Cantidad   int64  `json:"cantidad"`
	DiasMaximo int64  `json:"diasMaximo"`
}

type alertasResumenMOP struct {
	DiasAlerta      int64 `json:"diasAlerta"`
	Antiguos        int64 `json:"antiguos"`
	AnuladosConGiro int64 `json:"anuladosConGiro"`
	// MemosPorVencer son memos sin CIM que vencen en los próximos 3 días.
	MemosPorVencer int64 `json:"memosPorVencer"`
	// RetirosVencidos son CIM registrados con material por retirar después del plazo de 21 días.
	RetirosVencidos int64 `json:"retirosVencidos"`
}

type cobrosResumenMOP struct {
	RealClp     int64 `json:"realClp"`
	SimuladoClp int64 `json:"simuladoClp"`
}

type stockResumenMOP struct {
	FisicoM3     float64 `json:"fisicoM3"`
	ReservadoM3  float64 `json:"reservadoM3"`
	DisponibleM3 float64 `json:"disponibleM3"`
}

func (s *Servidor) resumenVentasMOP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	var datos resumenVentasMOP
	municipal := r.URL.Query().Get("circuito") == "municipal"
	if municipal {
		datos, err = consultarResumenMunicipal(ctx, tx, perfilActual(r))
	} else {
		datos, err = s.consultarResumenVentasMOP(ctx, tx, true)
		if tablaMySQLNoExiste(err) {
			datos, err = s.consultarResumenVentasMOP(ctx, tx, false)
		}
		if tablaMySQLNoExiste(err) {
			datos, err = resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}, nil
		}
	}
	if err != nil {
		if municipal {
			s.errorTramite(w, err)
		} else {
			s.errorFlujo(w, err)
		}
		return
	}
	stockSQL := `SELECT COALESCE(SUM(i.fisico_m3),0),COALESCE(SUM(i.reservado_m3),0),
		COALESCE(SUM(i.fisico_m3-i.reservado_m3),0) FROM inventario_aridos i
		JOIN plantas p ON p.id=i.planta_id WHERE p.activa=1`
	var stockArgs []any
	if municipal && !perfilActual(r).permite() {
		stockSQL += ` AND EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.planta_id=p.id AND up.usuario_id=?)`
		stockArgs = append(stockArgs, perfilActual(r).ID)
	}
	err = tx.QueryRowContext(ctx, stockSQL, stockArgs...).
		Scan(&datos.Stock.FisicoM3, &datos.Stock.ReservadoM3, &datos.Stock.DisponibleM3)
	if err != nil && !tablaMySQLNoExiste(err) {
		s.errorFlujo(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, datos)
}

func (s *Servidor) consultarResumenVentasMOP(ctx context.Context, tx *sql.Tx, directas bool) (resumenVentasMOP, error) {
	desde, estado, simulado, donde := origenConsultaVentasMOP(directas)
	etapa := func(grupo string) string { return condicionEtapaResumenMOP(grupo, "v.estado", "v.retiro_id") }
	consulta := `WITH ventas AS (
		SELECT o.cotizacion_id,o.monto_clp,q.retiro_id,` + estado + ` AS estado,` + simulado + ` AS simulado` + desde + donde + `
	), conteos AS (
		SELECT COUNT(CASE WHEN ` + etapa("pendientesPago") + ` THEN 1 END) pendientes_pago,
		       COUNT(CASE WHEN ` + etapa("pendientesValidacion") + ` THEN 1 END) pendientes_validacion,
		       COUNT(CASE WHEN ` + etapa("autorizadas") + ` THEN 1 END) autorizadas,
		       COUNT(CASE WHEN ` + etapa("retiradas") + ` THEN 1 END) retiradas,
		       COALESCE(SUM(CASE WHEN ` + etapa("pagadas") + ` AND v.simulado=0 THEN v.monto_clp END),0) real_clp,
		       COALESCE(SUM(CASE WHEN ` + etapa("pagadas") + ` AND v.simulado=1 THEN v.monto_clp END),0) simulado_clp
		FROM ventas v
	), volumen AS (
		SELECT l.material_id, CAST(SUM(l.cantidad_m3)*1000 AS UNSIGNED) comprado,
		       CAST(SUM(COALESCE((SELECT SUM(a.entregado_m3) FROM reservas_aridos a
		           WHERE a.retiro_id=v.retiro_id AND a.material_id=l.material_id),0))*1000 AS UNSIGNED) entregado
		FROM ventas v JOIN cotizaciones_aridos_materiales l ON l.cotizacion_id=v.cotizacion_id
		WHERE ` + etapa("pagadas") + `
		GROUP BY l.material_id
	)
	SELECT c.pendientes_pago,c.pendientes_validacion,c.autorizadas,c.retiradas,c.real_clp,c.simulado_clp,
	       COALESCE(m.id,0),m.nombre,COALESCE(v.comprado,0),COALESCE(v.entregado,0)
	FROM conteos c
	LEFT JOIN volumen v ON TRUE
	LEFT JOIN materiales m ON m.id=v.material_id
	ORDER BY m.nombre,m.id`

	datos := resumenVentasMOP{Materiales: []materialResumenVentasMOP{}}
	rows, err := tx.QueryContext(ctx, consulta, s.modoPruebas)
	if err != nil {
		return datos, err
	}
	defer rows.Close()
	var totalComprado, totalEntregado int64
	for rows.Next() {
		var material sql.NullString
		var id, comprado, entregado int64
		if err := rows.Scan(&datos.PendientesPago, &datos.PendientesValidacion, &datos.Autorizadas, &datos.Retiradas,
			&datos.Cobros.RealClp, &datos.Cobros.SimuladoClp, &id, &material, &comprado, &entregado); err != nil {
			return datos, err
		}
		if material.Valid {
			datos.Materiales = append(datos.Materiales, materialResumenVentasMOP{
				MaterialID: id, Material: material.String, avanceResumenVentasMOP: volumenResumenVentasMOP(comprado, entregado),
				PendienteM3: float64(max(0, comprado-entregado)) / 1000,
			})
		}
		totalComprado += comprado
		totalEntregado += entregado
	}
	if err := rows.Err(); err != nil {
		return datos, err
	}
	datos.Iniciadas = datos.PendientesPago + datos.PendientesValidacion
	datos.AvanceGeneral = volumenResumenVentasMOP(totalComprado, totalEntregado)
	return datos, nil
}

func consultarResumenMunicipal(ctx context.Context, tx *sql.Tx, p perfil) (resumenVentasMOP, error) {
	datos := resumenVentasMOP{Materiales: []materialResumenVentasMOP{}, EtapasMunicipales: map[string]int64{}}
	alcance, args, err := alcanceTramitesMunicipales(p, "")
	if err != nil {
		return datos, err
	}
	alcance += " AND " + soloMemoCIMSQL
	rows, err := tx.QueryContext(ctx, `SELECT `+estadoTramiteMunicipalSQL+` AS etapa, COUNT(*), COALESCE(SUM(pg.monto_clp),0)`+
		desdeTramiteMunicipalSQL+` WHERE `+alcance+` GROUP BY etapa`, args...)
	if err != nil {
		return datos, err
	}
	for rows.Next() {
		var etapa string
		var cantidad, monto int64
		if err := rows.Scan(&etapa, &cantidad, &monto); err != nil {
			rows.Close()
			return datos, err
		}
		datos.EtapasMunicipales[etapa] = cantidad
		datos.Cobros.RealClp += monto
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return datos, err
	}

	rows, err = tx.QueryContext(ctx, `SELECT m.id,m.nombre,CAST(SUM(cm.cantidad_m3)*1000 AS UNSIGNED),
		CAST(COALESCE(SUM(a.entregado_m3),0)*1000 AS UNSIGNED)
		`+desdeTramiteMunicipalSQL+`
		JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=c.id
		JOIN materiales m ON m.id=cm.material_id
		LEFT JOIN reservas_aridos a ON a.retiro_id=re.id AND a.planta_id=t.planta_id AND a.material_id=cm.material_id
		WHERE t.pago_id IS NOT NULL AND t.anulado_en IS NULL AND `+alcance+`
		GROUP BY m.id,m.nombre ORDER BY m.nombre,m.id`, args...)
	if err != nil {
		return datos, err
	}
	defer rows.Close()
	var totalComprado, totalEntregado int64
	for rows.Next() {
		var m materialResumenVentasMOP
		var comprado, entregado int64
		if err := rows.Scan(&m.MaterialID, &m.Material, &comprado, &entregado); err != nil {
			return datos, err
		}
		m.avanceResumenVentasMOP = volumenResumenVentasMOP(comprado, entregado)
		m.PendienteM3 = float64(comprado-entregado) / 1000
		datos.Materiales = append(datos.Materiales, m)
		totalComprado += comprado
		totalEntregado += entregado
	}
	datos.AvanceGeneral = volumenResumenVentasMOP(totalComprado, totalEntregado)
	if err := rows.Err(); err != nil {
		return datos, err
	}
	rows.Close()
	return datos, semaforoResumenMunicipal(ctx, tx, p, alcance, args, &datos)
}

// semaforoResumenMunicipal agrega lo que el MOP puede autorizar, lo que espera al vecino y lo que debe revisar.
func semaforoResumenMunicipal(ctx context.Context, tx *sql.Tx, p perfil, alcance string, args []any, datos *resumenVentasMOP) error {
	datos.Disponibles = []disponibleResumenMOP{}
	datos.Esperando = []esperaResumenMOP{}
	datos.Alertas = &alertasResumenMOP{DiasAlerta: diasAlertaTramite}
	filtroPlanta := ""
	var argsPlanta []any
	if !p.permite() {
		filtroPlanta = " AND EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.planta_id=pl.id AND up.usuario_id=?)"
		argsPlanta = append(argsPlanta, p.ID)
	}
	rows, err := tx.QueryContext(ctx, `SELECT m.id,m.nombre,SUM(i.fisico_m3),SUM(i.reservado_m3),SUM(i.fisico_m3-i.reservado_m3)
		FROM inventario_aridos i JOIN plantas pl ON pl.id=i.planta_id AND pl.activa=1
		JOIN materiales m ON m.id=i.material_id AND m.activo=1
		WHERE 1=1`+filtroPlanta+` GROUP BY m.id,m.nombre ORDER BY m.nombre,m.id`, argsPlanta...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var d disponibleResumenMOP
		if err = rows.Scan(&d.MaterialID, &d.Material, &d.FisicoM3, &d.ReservadoM3, &d.DisponibleM3); err != nil {
			rows.Close()
			return err
		}
		datos.Disponibles = append(datos.Disponibles, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = tx.QueryContext(ctx, `SELECT x.etapa,COUNT(*),MAX(x.dias) FROM (SELECT `+estadoTramiteMunicipalSQL+` AS etapa,`+diasSinMovimientoSQL+` AS dias`+
		desdeTramiteMunicipalSQL+` WHERE `+alcance+`) x WHERE x.etapa IN `+etapasEnEsperaSQL+` GROUP BY x.etapa`, args...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var e esperaResumenMOP
		if err = rows.Scan(&e.Etapa, &e.Cantidad, &e.DiasMaximo); err != nil {
			rows.Close()
			return err
		}
		datos.Esperando = append(datos.Esperando, e)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, `SELECT COUNT(CASE WHEN x.etapa IN `+etapasEnEsperaSQL+` AND x.dias>=? THEN 1 END),
		COUNT(CASE WHEN x.anulado_con_giro THEN 1 END),
		COUNT(CASE WHEN x.etapa='memo_emitido' AND x.vence<=UTC_TIMESTAMP(3)+INTERVAL 3 DAY THEN 1 END),
		COUNT(CASE WHEN x.etapa='retiro_vencido' THEN 1 END)
		FROM (SELECT `+estadoTramiteMunicipalSQL+` AS etapa,`+diasSinMovimientoSQL+` AS dias,
			t.anulado_en IS NOT NULL AND t.giro IS NOT NULL AS anulado_con_giro,t.memo_vence_hasta AS vence`+desdeTramiteMunicipalSQL+` WHERE `+alcance+`) x`,
		append([]any{diasAlertaTramite}, args...)...).Scan(&datos.Alertas.Antiguos, &datos.Alertas.AnuladosConGiro,
		&datos.Alertas.MemosPorVencer, &datos.Alertas.RetirosVencidos)
}

func volumenResumenVentasMOP(comprado, entregado int64) avanceResumenVentasMOP {
	volumen := avanceResumenVentasMOP{CompradoM3: float64(comprado) / 1000, EntregadoM3: float64(entregado) / 1000}
	switch {
	case comprado <= 0 || entregado <= 0:
		return volumen
	case entregado >= comprado:
		volumen.Porcentaje = 100
	default:
		volumen.Porcentaje = max(1, min(99, int64(math.Round(100*float64(entregado)/float64(comprado)))))
	}
	return volumen
}
