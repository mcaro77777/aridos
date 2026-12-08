package httpapi

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const desdeTramiteMunicipalSQL = ` FROM tramites_municipales_aridos t
JOIN ordenes_pago_aridos o ON o.id=t.orden_id
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
JOIN pedidos_aridos pe ON pe.id=c.pedido_id
JOIN plantas pl ON pl.id=t.planta_id
JOIN retiros_aridos re ON re.orden_id=o.id
LEFT JOIN pagos_aridos pg ON pg.id=t.pago_id
LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id `

// En la modalidad memo_cim el trámite espera el CIM (memo_emitido) hasta que el MOP lo registra
// con la fecha de retiro; los trámites giro_caja conservan las etapas de giro, Caja y visación.
const estadoTramiteMunicipalSQL = `CASE
WHEN t.anulado_en IS NOT NULL THEN 'anulado'
WHEN t.modalidad='memo_cim' AND t.pago_id IS NULL AND (o.estado='vencida' OR t.memo_vence_hasta<=UTC_TIMESTAMP(3)) THEN 'memo_vencido'
WHEN t.modalidad='memo_cim' AND t.pago_id IS NULL THEN 'memo_emitido'
WHEN t.giro IS NULL AND t.modalidad<>'memo_cim' THEN 'pendiente_giro'
WHEN t.pago_id IS NULL THEN 'pendiente_pago'
WHEN q.retiro_id IS NULL THEN 'pendiente_visacion'
WHEN re.estado='cerrado' THEN 'entregado'
WHEN t.modalidad='memo_cim' AND t.retiro_vence_hasta<=UTC_TIMESTAMP(3) THEN 'retiro_vencido'
WHEN EXISTS(SELECT 1 FROM reservas_aridos a WHERE a.retiro_id=re.id AND a.entregado_m3>0) THEN 'parcial'
ELSE 'autorizado' END`

// diasAlertaTramite marca un trámite sin movimiento para que el MOP lo revise.
// El plazo es provisional: falta confirmar con el MOP el plazo oficial para pagar y retirar.
const diasAlertaTramite = 30

const ultimaActividadTramiteSQL = `GREATEST(t.creado_en,COALESCE(t.girado_en,t.creado_en),COALESCE(pg.confirmado_en,t.creado_en),
COALESCE(q.emitido_en,t.creado_en),COALESCE((SELECT MAX(mi.registrado_en) FROM movimientos_inventario_aridos mi WHERE mi.retiro_id=re.id),t.creado_en))`

const diasSinMovimientoSQL = `TIMESTAMPDIFF(DAY,` + ultimaActividadTramiteSQL + `,UTC_TIMESTAMP())`

// etapasEnEspera son las etapas en que el trámite depende de que el vecino vuelva.
const etapasEnEsperaSQL = `('memo_emitido','pendiente_giro','pendiente_pago','pendiente_visacion','autorizado','parcial','retiro_vencido')`

type materialMunicipal struct {
	MaterialID int64   `json:"materialId"`
	Nombre     string  `json:"material"`
	Solicitado float64 `json:"solicitadoM3"`
	Cantidad   float64 `json:"cantidadM3"`
	Precio     int64   `json:"precioUnitarioClp"`
	Entregado  float64 `json:"entregadoM3"`
}

type tramiteMunicipal struct {
	orden             int64
	Folio             string              `json:"folio"`
	RUT               string              `json:"rut"`
	Cliente           string              `json:"cliente"`
	Celular           string              `json:"celular"`
	Correo            string              `json:"correo"`
	PlantaID          int64               `json:"plantaId"`
	Planta            string              `json:"planta"`
	Estado            string              `json:"estado"`
	CreadoEn          time.Time           `json:"creadoEn"`
	Total             int64               `json:"total"`
	Giro              string              `json:"giro"`
	Comprobante       string              `json:"comprobante"`
	FechaPago         string              `json:"fechaPago"`
	Token             string              `json:"token"`
	FolioRetiro       string              `json:"folioRetiro"`
	MotivoAnulacion   string              `json:"motivoAnulacion,omitempty"`
	Seguimiento       string              `json:"seguimiento"`
	Ubicacion         string              `json:"ubicacion"`
	AnuladoEn         *time.Time          `json:"anuladoEn,omitempty"`
	GiradoEn          *time.Time          `json:"giradoEn,omitempty"`
	DiasSinMovimiento int64               `json:"diasSinMovimiento"`
	AutorizadoPor     string              `json:"autorizadoPor,omitempty"`
	GiradoPor         string              `json:"giradoPor,omitempty"`
	PagoRegistradoPor string              `json:"pagoRegistradoPor,omitempty"`
	Modalidad         string              `json:"modalidad"`
	NumeroMemo        int64               `json:"numeroMemo,omitempty"`
	AnioMemo          int64               `json:"anioMemo,omitempty"`
	Memo              string              `json:"memo,omitempty"`
	MemoVenceEn       string              `json:"memoVenceEn,omitempty"`
	CIM               string              `json:"cim,omitempty"`
	CIMTimbrado       bool                `json:"cimTimbrado"`
	RetiroVenceEn     string              `json:"retiroVenceEn,omitempty"`
	FechaRetiro       string              `json:"fechaRetiro,omitempty"`
	PatenteRetiro     string              `json:"patenteRetiro,omitempty"`
	ConductorRetiro   string              `json:"conductorRetiro,omitempty"`
	Materiales        []materialMunicipal `json:"materiales"`
}

// retiroMemoCIMSQL deja en la chancadora solo los retiros con memo y CIM cuando la compra directa
// está apagada: las ventas antiguas (giro y Caja, compras y ventas presenciales) ya no se entregan.
const retiroMemoCIMSQL = "EXISTS(SELECT 1 FROM tramites_municipales_aridos tmm WHERE tmm.orden_id=o.id AND tmm.modalidad='memo_cim')"

// soloMemoCIMSQL deja fuera los trámites antiguos con giro y Caja (modalidad giro_caja).
const soloMemoCIMSQL = "t.modalidad='memo_cim'"

func alcanceTramitesMunicipales(p perfil, ambito string) (string, []any, error) {
	if ambito != "" && ambito != "cliente" {
		return "", nil, conflicto("Ámbito de consulta desconocido")
	}
	if ambito == "cliente" || !p.permite("mop", "tesoreria", "atencion_municipal") {
		if !p.permite("cliente") {
			return "", nil, errSinPermiso
		}
		return "EXISTS(SELECT 1 FROM usuarios_solicitantes us WHERE us.usuario_id=? AND us.solicitante_id=pe.solicitante_id)", []any{p.ID}, nil
	}
	if p.permite("tesoreria", "atencion_municipal") {
		return "1=1", nil, nil
	}
	return "EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.usuario_id=? AND up.planta_id=t.planta_id)", []any{p.ID}, nil
}

func (s *Servidor) obtenerTramiteMunicipal(w http.ResponseWriter, r *http.Request) {
	s.consultarTramitesMunicipales(w, r, true)
}

func (s *Servidor) listarTramitesMunicipales(w http.ResponseWriter, r *http.Request) {
	s.consultarTramitesMunicipales(w, r, false)
}

func (s *Servidor) consultarTramitesMunicipales(w http.ResponseWriter, r *http.Request, uno bool) {
	params := r.URL.Query()
	where, args, err := alcanceTramitesMunicipales(perfilActual(r), params.Get("ambito"))
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	pagina := 1
	if uno {
		where += " AND o.folio=?"
		args = append(args, r.PathValue("folio"))
	} else {
		if v := params.Get("pagina"); v != "" {
			numero, err := strconv.Atoi(v)
			if err != nil || numero < 1 || numero > 1000000 {
				s.errorFlujo(w, conflicto("Página inválida"))
				return
			}
			pagina = numero
		}
		if estado := params.Get("estado"); estado != "" {
			where += " AND (" + estadoTramiteMunicipalSQL + ")=?"
			args = append(args, estado)
		}
		// El MOP trabaja solo con memo y CIM: los trámites antiguos con giro y Caja no se muestran.
		switch params.Get("recorrido") {
		case "":
		case "vigente":
			where += " AND " + soloMemoCIMSQL
		default:
			s.errorFlujo(w, conflicto("Recorrido desconocido"))
			return
		}
		if params.Get("girados") == "1" {
			where += " AND t.giro IS NOT NULL"
		}
		if params.Get("pagados") == "1" {
			where += " AND t.pago_id IS NOT NULL"
		}
		switch params.Get("alerta") {
		case "":
		case "antiguos":
			where += " AND (" + estadoTramiteMunicipalSQL + ") IN " + etapasEnEsperaSQL + " AND " + diasSinMovimientoSQL + ">=?"
			args = append(args, diasAlertaTramite)
		case "anulados_giro":
			where += " AND t.anulado_en IS NOT NULL AND t.giro IS NOT NULL"
		default:
			s.errorFlujo(w, conflicto("Alerta desconocida"))
			return
		}
		if v := params.Get("materialId"); v != "" {
			material, err := strconv.ParseInt(v, 10, 64)
			if err != nil || material <= 0 {
				s.errorFlujo(w, conflicto("Material inválido"))
				return
			}
			where += " AND EXISTS(SELECT 1 FROM cotizaciones_aridos_materiales m WHERE m.cotizacion_id=c.id AND m.material_id=?)"
			args = append(args, material)
		}
		if buscar := strings.TrimSpace(params.Get("buscar")); buscar != "" {
			if len(buscar) > 254 {
				s.errorFlujo(w, conflicto("La búsqueda admite hasta 254 caracteres"))
				return
			}
			patron := "%" + escaparBusquedaFlujo.Replace(buscar) + "%"
			rut, _ := normalizarRUTRetiro(buscar)
			memo := strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(buscar), "N°"), "MEMO")
			memo = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(memo), "N°"))
			where += ` AND (o.folio LIKE ? ESCAPE '!' OR CONCAT(t.nombre,' ',t.apellido) LIKE ? ESCAPE '!'
				OR t.giro LIKE ? ESCAPE '!' OR pg.referencia_caja LIKE ? ESCAPE '!' OR t.correo LIKE ? ESCAPE '!'
				OR t.rut LIKE ? ESCAPE '!' OR t.rut=? OR t.celular LIKE ? ESCAPE '!' OR t.cim=?
				OR CONCAT(t.numero_memo,'/',t.anio_memo)=? OR CAST(t.numero_memo AS CHAR)=?)`
			args = append(args, patron, patron, patron, patron, patron, patron, rut, patron, buscar, memo, memo)
		}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	var total int
	if !uno {
		if err = tx.QueryRowContext(ctx, "SELECT COUNT(*)"+desdeTramiteMunicipalSQL+" WHERE "+where, args...).Scan(&total); err != nil {
			s.errorTramite(w, err)
			return
		}
	}
	filas, err := leerFilasMunicipales(ctx, tx, where, args, 50*(pagina-1))
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	for i := range filas {
		filas[i].Seguimiento = s.claveSeguimiento(filas[i].Folio)
	}
	if params.Get("ambito") == "cliente" || !perfilActual(r).permite("mop", "atencion_municipal", "tesoreria") {
		for i := range filas {
			filas[i].AutorizadoPor = ""
			filas[i].GiradoPor = ""
			filas[i].PagoRegistradoPor = ""
		}
	}
	if err = tx.Commit(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	if uno {
		if len(filas) == 0 {
			s.errorFlujo(w, sql.ErrNoRows)
			return
		}
		escribirJSON(w, 200, filas[0])
		return
	}
	escribirJSON(w, 200, map[string]any{"filas": filas, "total": total})
}

func leerFilasMunicipales(ctx context.Context, tx *sql.Tx, where string, args []any, desde int) ([]tramiteMunicipal, error) {
	const campos = `SELECT o.id,o.folio,t.rut,CONCAT(t.nombre,' ',t.apellido),t.celular,t.correo,t.planta_id,pl.nombre,COALESCE(pl.ubicacion,''),
		t.creado_en,o.monto_clp,COALESCE(t.giro,''),COALESCE(pg.referencia_caja,''),COALESCE(DATE_FORMAT(pg.pagado_en,'%Y-%m-%d'),''),
		COALESCE(q.token,''),COALESCE(q.comprobante_folio,''),COALESCE(t.motivo_anulacion,''),t.anulado_en,t.girado_en,` + diasSinMovimientoSQL + `,
		um.nombre,COALESCE(ug.nombre,''),COALESCE(ut.nombre,''),t.modalidad,COALESCE(t.numero_memo,0),COALESCE(t.anio_memo,0),
		COALESCE(DATE_FORMAT(t.memo_vence_en,'%Y-%m-%d'),''),COALESCE(t.cim,''),t.cim_timbrado,COALESCE(DATE_FORMAT(t.retiro_vence_en,'%Y-%m-%d'),''),
		COALESCE(DATE_FORMAT(q.fecha_retiro,'%Y-%m-%d'),''),COALESCE(t.patente_retiro,''),COALESCE(t.conductor_retiro,''),`
	rows, err := tx.QueryContext(ctx, campos+estadoTramiteMunicipalSQL+desdeTramiteMunicipalSQL+` JOIN usuarios um ON um.id=t.creado_por LEFT JOIN usuarios ug ON ug.id=t.girado_por LEFT JOIN usuarios ut ON ut.id=pg.confirmado_por WHERE `+where+" ORDER BY o.id DESC LIMIT 50 OFFSET ?", append(args, desde)...)
	if err != nil {
		return nil, err
	}
	filas := []tramiteMunicipal{}
	indices := map[int64]int{}
	var ids []any
	for rows.Next() {
		var f tramiteMunicipal
		var anulado, girado sql.NullTime
		if err = rows.Scan(&f.orden, &f.Folio, &f.RUT, &f.Cliente, &f.Celular, &f.Correo, &f.PlantaID, &f.Planta, &f.Ubicacion, &f.CreadoEn, &f.Total, &f.Giro, &f.Comprobante, &f.FechaPago, &f.Token, &f.FolioRetiro, &f.MotivoAnulacion, &anulado, &girado, &f.DiasSinMovimiento, &f.AutorizadoPor, &f.GiradoPor, &f.PagoRegistradoPor,
			&f.Modalidad, &f.NumeroMemo, &f.AnioMemo, &f.MemoVenceEn, &f.CIM, &f.CIMTimbrado, &f.RetiroVenceEn, &f.FechaRetiro, &f.PatenteRetiro, &f.ConductorRetiro, &f.Estado); err != nil {
			rows.Close()
			return nil, err
		}
		if anulado.Valid {
			f.AnuladoEn = &anulado.Time
		}
		if girado.Valid {
			f.GiradoEn = &girado.Time
		}
		f.Memo = numeroMemoTexto(f.NumeroMemo, f.AnioMemo)
		f.Materiales = []materialMunicipal{}
		ids = append(ids, f.orden)
		indices[f.orden] = len(filas)
		filas = append(filas, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(filas) == 0 {
		return filas, err
	}
	marcas := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	rows, err = tx.QueryContext(ctx, `SELECT o.id,cm.material_id,m.nombre,pm.cantidad_m3,cm.cantidad_m3,cm.precio_unitario_clp,a.entregado_m3
		FROM ordenes_pago_aridos o JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
		JOIN cotizaciones_aridos_materiales cm ON cm.cotizacion_id=c.id JOIN materiales m ON m.id=cm.material_id
		JOIN pedidos_aridos_materiales pm ON pm.pedido_id=c.pedido_id AND pm.material_id=cm.material_id
		JOIN retiros_aridos re ON re.orden_id=o.id JOIN reservas_aridos a ON a.retiro_id=re.id AND a.material_id=cm.material_id
		WHERE o.id IN (`+marcas+`) ORDER BY o.id,m.nombre,m.id`, ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var m materialMunicipal
		if err = rows.Scan(&id, &m.MaterialID, &m.Nombre, &m.Solicitado, &m.Cantidad, &m.Precio, &m.Entregado); err != nil {
			return nil, err
		}
		f := &filas[indices[id]]
		f.Materiales = append(f.Materiales, m)
	}
	return filas, rows.Err()
}

func (s *Servidor) opcionesTramiteMunicipal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := perfilActual(r)
	filtro := "pl.activa=1"
	var args []any
	if !p.permite() {
		filtro += " AND EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.usuario_id=? AND up.planta_id=pl.id)"
		args = append(args, p.ID)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT pl.id,pl.nombre,m.id,m.nombre,i.fisico_m3-i.reservado_m3,m.precio_unitario_actual_clp
		FROM plantas pl LEFT JOIN (inventario_aridos i JOIN materiales m ON m.id=i.material_id AND m.activo=1 AND m.unidad_medida='m3'
			AND m.precio_unitario_actual_clp BETWEEN 1 AND ?) ON i.planta_id=pl.id
		WHERE `+filtro+` ORDER BY pl.nombre,pl.id,m.nombre,m.id`, append([]any{precioMaximoCotizacion}, args...)...)
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	defer rows.Close()
	plantas := []plantaRetiroQR{}
	materiales := []map[string]any{}
	for rows.Next() {
		var pl plantaRetiroQR
		var id, precio sql.NullInt64
		var material sql.NullString
		var disponible sql.NullFloat64
		if err = rows.Scan(&pl.ID, &pl.Nombre, &id, &material, &disponible, &precio); err != nil {
			s.errorFlujo(w, err)
			return
		}
		if len(plantas) == 0 || plantas[len(plantas)-1].ID != pl.ID {
			plantas = append(plantas, pl)
		}
		if id.Valid {
			materiales = append(materiales, map[string]any{"plantaId": pl.ID, "materialId": id.Int64, "nombre": material.String, "disponibleM3": disponible.Float64, "precioUnitarioClp": precio.Int64})
		}
	}
	if err = rows.Err(); err != nil {
		s.errorTramite(w, err)
		return
	}
	escribirJSON(w, 200, map[string]any{"plantas": plantas, "materiales": materiales})
}

// clienteTramite son los datos con que el MOP atendió antes a un RUT, para no escribirlos de nuevo.
type clienteTramite struct {
	RUT      string `json:"rut"`
	Nombre   string `json:"nombre"`
	Apellido string `json:"apellido"`
	Celular  string `json:"celular"`
	Correo   string `json:"correo"`
}

const maximoClientesTramite = 5000

// clientesTramiteMunicipal lista cada RUT atendido una vez, con los datos de su trámite más reciente.
// Suma los RUT de las ventas presenciales que aún no tienen trámite, con el nombre completo en Nombre.
func (s *Servidor) clientesTramiteMunicipal(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT rut,nombre,apellido,celular,correo FROM (
			SELECT t.rut,t.nombre,t.apellido,t.celular,t.correo,t.creado_en AS fecha,
				ROW_NUMBER() OVER (PARTITION BY t.rut ORDER BY t.creado_en DESC,t.operacion DESC) AS n
			FROM tramites_municipales_aridos t
		) x WHERE n=1
		UNION ALL
		SELECT c.rut,s.nombre,'','','' FROM clientes_presenciales_aridos c JOIN solicitantes s ON s.id=c.solicitante_id
		WHERE s.activo=1 AND NOT EXISTS(SELECT 1 FROM tramites_municipales_aridos t WHERE t.rut=c.rut)
		ORDER BY nombre,apellido,rut LIMIT ?`, maximoClientesTramite)
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	defer rows.Close()
	clientes := []clienteTramite{}
	for rows.Next() {
		var c clienteTramite
		if err = rows.Scan(&c.RUT, &c.Nombre, &c.Apellido, &c.Celular, &c.Correo); err != nil {
			s.errorFlujo(w, err)
			return
		}
		clientes = append(clientes, c)
	}
	if err = rows.Err(); err != nil {
		s.errorTramite(w, err)
		return
	}
	escribirJSON(w, 200, clientes)
}
