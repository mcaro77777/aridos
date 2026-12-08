package httpapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

type plantaRetiroQR struct {
	ID     int64  `json:"id"`
	Nombre string `json:"nombre"`
}

type materialRetiroQR struct {
	ID                int64   `json:"materialId"`
	Material          string  `json:"material"`
	Cantidad          float64 `json:"cantidadM3"`
	PrecioUnitarioClp int64   `json:"precioUnitarioClp"`
	TotalClp          int64   `json:"totalClp"`
	Entregado         float64 `json:"entregadoM3"`
	Pendiente         float64 `json:"pendienteM3"`
}

type comprobanteRetiroQR struct {
	Folio       string    `json:"folio"`
	RetiroID    int64     `json:"retiroId"`
	PlantaID    int64     `json:"plantaId"`
	Planta      string    `json:"planta"`
	Ubicacion   string    `json:"ubicacion"`
	EmitidoEn   time.Time `json:"emitidoEn"`
	EmitidoPor  string    `json:"emitidoPor"`
	FechaRetiro *string   `json:"fechaRetiro"`
}

type fichaRetiroQR struct {
	caja                *pagoCajaTramite
	Token               string               `json:"token"`
	Folio               string               `json:"folio"`
	Cliente             string               `json:"cliente"`
	RUT                 string               `json:"rut"`
	MontoClp            int64                `json:"montoClp"`
	PagadoEn            time.Time            `json:"pagadoEn"`
	Simulado            bool                 `json:"simulado"`
	Estado              string               `json:"estado"`
	GiroMunicipal       string               `json:"giroMunicipal,omitempty"`
	ComprobanteCaja     string               `json:"comprobanteCaja,omitempty"`
	CIM                 string               `json:"cim,omitempty"`
	Memo                string               `json:"memo,omitempty"`
	RetiroVenceEn       string               `json:"retiroVenceEn,omitempty"`
	PatenteAutorizada   string               `json:"patenteAutorizada,omitempty"`
	ConductorAutorizado string               `json:"conductorAutorizado,omitempty"`
	PuedeEmitir         bool                 `json:"puedeEmitir"`
	FechaMinimaRetiro   string               `json:"fechaMinimaRetiro,omitempty"`
	PuedeEntregar       bool                 `json:"puedeEntregar"`
	PuedeCorregir       bool                 `json:"puedeCorregir"`
	Cargas              []cargaRetiroQR      `json:"cargas"`
	Plantas             []plantaRetiroQR     `json:"plantas"`
	Comprobante         *comprobanteRetiroQR `json:"comprobante"`
	Materiales          []materialRetiroQR   `json:"materiales"`
}

// cargaRetiroQR resume cada viaje registrado en la planta para este comprobante.
type cargaRetiroQR struct {
	Viaje      int64   `json:"viaje"`
	Fecha      string  `json:"fecha"`
	CantidadM3 float64 `json:"cantidadM3"`
	Detalle    string  `json:"detalle"`
	Chofer     string  `json:"chofer"`
	Patente    string  `json:"patente"`
	Corregida  bool    `json:"corregida"`
}

func cargasDeRetiroQR(ctx context.Context, tx *sql.Tx, retiro int64) ([]cargaRetiroQR, error) {
	cargas := []cargaRetiroQR{}
	rows, err := tx.QueryContext(ctx, `SELECT v.id,DATE_FORMAT(e.fecha_entrega,'%Y-%m-%d'),COALESCE(SUM(em.cantidad_entregada),0),
		COALESCE(GROUP_CONCAT(CONCAT(m.nombre,' ',TRIM(TRAILING '.' FROM TRIM(TRAILING '0' FROM em.cantidad_entregada)),' m³') ORDER BY m.nombre SEPARATOR ' · '),''),
		c.nombre,vh.patente,v.estado='cancelado'
		FROM viajes_aridos v JOIN entregas e ON e.id=v.entrega_id
		JOIN choferes c ON c.id=e.chofer_id JOIN vehiculos vh ON vh.id=e.vehiculo_id
		LEFT JOIN entregas_materiales em ON em.entrega_id=e.id
		LEFT JOIN solicitudes_materiales sm ON sm.id=em.solicitud_material_id
		LEFT JOIN materiales m ON m.id=sm.material_id
		WHERE v.retiro_id=? AND v.estado IN ('despachado','cancelado')
		GROUP BY v.id,e.fecha_entrega,c.nombre,vh.patente,v.estado ORDER BY v.id DESC`, retiro)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c cargaRetiroQR
		if err = rows.Scan(&c.Viaje, &c.Fecha, &c.CantidadM3, &c.Detalle, &c.Chofer, &c.Patente, &c.Corregida); err != nil {
			return nil, err
		}
		cargas = append(cargas, c)
	}
	return cargas, rows.Err()
}

type filaRetiroQR struct {
	Token       string    `json:"token"`
	Folio       string    `json:"folio"`
	Cliente     string    `json:"cliente"`
	MontoClp    int64     `json:"montoClp"`
	Simulado    bool      `json:"simulado"`
	Estado      string    `json:"estado"`
	Planta      *string   `json:"planta"`
	PagadoEn    time.Time `json:"pagadoEn"`
	Comprobante *string   `json:"comprobante"`
	FechaRetiro *string   `json:"fechaRetiro"`
	PendienteM3 *float64  `json:"pendienteM3,omitempty"`
	CIM         string    `json:"cim,omitempty"`
	Memo        string    `json:"memo,omitempty"`
}

const desdeRetiroQR = ` FROM control_retiros_aridos q
JOIN ordenes_pago_aridos o ON o.id=q.orden_id
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
JOIN pedidos_aridos pe ON pe.id=c.pedido_id
JOIN solicitantes s ON s.id=pe.solicitante_id
JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
LEFT JOIN retiros_aridos r ON r.id=q.retiro_id
LEFT JOIN plantas p ON p.id=q.planta_id`

const nombreRetiroPresencialSQL = `COALESCE(CONCAT(vp.nombre,' ',vp.apellido),s.nombre)`
const enlaceRetiroPresencialSQL = ` LEFT JOIN ventas_presenciales_aridos vp ON vp.orden_id=o.id`
const nombreTitularMunicipalSQL = `COALESCE(CONCAT(tm.nombre,' ',tm.apellido),CONCAT(vp.nombre,' ',vp.apellido),s.nombre)`
const enlaceTitularMunicipalSQL = enlaceRetiroPresencialSQL + ` LEFT JOIN tramites_municipales_aridos tm ON tm.orden_id=o.id`
const fechaRetiroSQL = `DATE_FORMAT(q.fecha_retiro,'%Y-%m-%d')`

const estadoRetiroQR = `CASE
	WHEN r.estado='revocado' THEN 'revocado'
	WHEN b.saldo_clp<>0 OR o.estado IN ('anulada','vencida') THEN 'pago_no_vigente'
	WHEN r.estado IS NOT NULL THEN r.estado
	ELSE 'pendiente_validacion' END`

func (s *Servidor) registrarRutasRetiroQR(mux *http.ServeMux) {
	mux.Handle("GET /api/flujo/retiro-qr", s.autenticar(http.HandlerFunc(s.listarRetirosQR)))
	mux.Handle("GET /api/flujo/retiro-qr/{token}", s.autenticar(http.HandlerFunc(s.obtenerRetiroQR)))
	mux.Handle("GET /api/flujo/retiro-qr/hoy", s.autenticar(http.HandlerFunc(s.resumenHoyChancadora)))
	mux.Handle("POST /api/flujo/retiro-qr/{token}/emitir", s.autenticar(http.HandlerFunc(s.emitirRetiroQR)))
	mux.Handle("POST /api/flujo/retiro-qr/{token}/entregar", s.autenticar(http.HandlerFunc(s.entregarRetiroQR)))
	mux.Handle("GET /api/flujo/retiro-qr/{token}/imagen", s.autenticar(http.HandlerFunc(s.imagenRetiroQR)))
	mux.Handle("GET /api/flujo/retiro-qr/{token}/comprobante-pago", s.autenticar(http.HandlerFunc(s.comprobantePagoRetiroQR)))
}

func normalizarRUTRetiro(valor string) (string, bool) {
	valor = strings.ToUpper(strings.TrimSpace(valor))
	valor = strings.NewReplacer(".", "", "-", "").Replace(valor)
	if len(valor) < 2 || len(valor) > 9 {
		return "", false
	}
	digito := valor[len(valor)-1]
	numero := strings.TrimLeft(valor[:len(valor)-1], "0")
	if numero == "" {
		return "", false
	}
	suma, factor := 0, 2
	for i := len(numero) - 1; i >= 0; i-- {
		d := numero[i]
		if d < '0' || d > '9' {
			return "", false
		}
		suma += int(d-'0') * factor
		factor = 2 + (factor-1)%6
	}
	esperado := "0123456789K"[(11-suma%11)%11]
	if digito != esperado {
		return "", false
	}
	return numero + "-" + string(digito), true
}

func tokenValidoRetiroQR(token string) bool {
	if len(token) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(b) == 32
}

// Quien llama conserva el bloqueo de la orden, igual que al confirmar un pago.
func registrarRetiroDigital(ctx context.Context, tx *sql.Tx, ordenID int64, rut string, simulado bool) (string, error) {
	normalizado, valido := normalizarRUTRetiro(rut)
	if !valido {
		return "", conflicto("Ingresa un RUT válido del comprador")
	}
	var token, declarado string
	var existenteSimulado bool
	err := tx.QueryRowContext(ctx, `SELECT token,rut,simulado FROM control_retiros_aridos WHERE orden_id=?`, ordenID).
		Scan(&token, &declarado, &existenteSimulado)
	if err == nil {
		if declarado != normalizado || existenteSimulado != simulado {
			return "", conflicto("La orden ya tiene un RUT registrado para el retiro")
		}
		return token, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var bytes [32]byte
	if _, err = rand.Read(bytes[:]); err != nil {
		return "", err
	}
	token = base64.RawURLEncoding.EncodeToString(bytes[:])
	_, err = tx.ExecContext(ctx, `INSERT INTO control_retiros_aridos(orden_id,token,rut,simulado,creado_en)
		VALUES(?,?,?,?,UTC_TIMESTAMP(3))`, ordenID, token, normalizado, simulado)
	return token, err
}

// En la base de ensayo también se puede recorrer el trámite presencial con su recibo de Caja.
const modoRetiroQR = `(?=0 OR q.simulado=1 OR EXISTS(SELECT 1 FROM pagos_aridos pcm
	JOIN cuentas_recaudadoras cc ON cc.id=pcm.cuenta_recaudadora_id
	WHERE pcm.orden_id=q.orden_id AND pcm.canal='caja_municipal' AND pcm.estado='confirmado'
	AND cc.codigo='` + cuentaCajaTramites + `'))`

func (s *Servidor) alcanceRetiroQR(p perfil, enChancadora bool) (string, []any, error) {
	const modo = modoRetiroQR
	const asignada = `EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.usuario_id=? AND up.planta_id=q.planta_id)`
	if enChancadora {
		if !p.permite("operador_chancadora") || p.ID <= 0 {
			return "", nil, errSinPermiso
		}
		if !p.permite() {
			return modo + " AND " + asignada, []any{s.modoPruebas, p.ID}, nil
		}
		return modo, []any{s.modoPruebas}, nil
	}
	if p.permite("mop", "tesoreria") {
		return modo, []any{s.modoPruebas}, nil
	}
	var condiciones []string
	args := []any{s.modoPruebas}
	if p.permite("operador_chancadora") {
		condiciones = append(condiciones, asignada)
		args = append(args, p.ID)
	}
	if p.permite("cliente") {
		condiciones = append(condiciones, `(EXISTS(SELECT 1 FROM usuarios_solicitantes us
			WHERE us.usuario_id=? AND us.solicitante_id=pe.solicitante_id)
			AND NOT EXISTS(SELECT 1 FROM compras_directas_aridos d WHERE d.orden_id=q.orden_id AND d.usuario_id<>?))`)
		args = append(args, p.ID, p.ID)
	}
	if len(condiciones) == 0 {
		return "", nil, errSinPermiso
	}
	return modo + " AND (" + strings.Join(condiciones, " OR ") + ")", args, nil
}

func fechaMinimaRetiroQR(ahora time.Time) (string, error) {
	zona, err := time.LoadLocation("Pacific/Easter")
	if err != nil {
		return "", err
	}
	return ahora.In(zona).Format(time.DateOnly), nil
}

func columnaFechaRetiroFalta(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1054 && strings.Contains(mysqlErr.Message, "'q.fecha_retiro'")
}

func (s *Servidor) cargarFichaRetiroQR(ctx context.Context, token string, p perfil) (fichaRetiroQR, error) {
	ficha := fichaRetiroQR{Materiales: []materialRetiroQR{}, Plantas: []plantaRetiroQR{}, Cargas: []cargaRetiroQR{}}
	if !tokenValidoRetiroQR(token) {
		return ficha, sql.ErrNoRows
	}
	alcance, args, err := s.alcanceRetiroQR(p, false)
	if err != nil {
		return ficha, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return ficha, err
	}
	defer tx.Rollback()
	var cotizacion int64
	var retiro, planta sql.NullInt64
	var folio, lugar, ubicacion, responsable sql.NullString
	var fechaRetiro *string
	var emision sql.NullTime
	consultarFecha := func(nombre, venta, fechaSQL string) error {
		return tx.QueryRowContext(ctx, `SELECT q.token,o.folio,`+nombre+`,q.rut,o.monto_clp,q.creado_en,q.simulado,`+
			estadoRetiroQR+`,o.cotizacion_id,q.comprobante_folio,q.retiro_id,q.planta_id,p.nombre,p.ubicacion,q.emitido_en,u.nombre,`+fechaSQL+
			desdeRetiroQR+venta+` LEFT JOIN usuarios u ON u.id=q.emitido_por WHERE q.token=? AND `+alcance, append([]any{token}, args...)...).
			Scan(&ficha.Token, &ficha.Folio, &ficha.Cliente, &ficha.RUT, &ficha.MontoClp, &ficha.PagadoEn, &ficha.Simulado, &ficha.Estado,
				&cotizacion, &folio, &retiro, &planta, &lugar, &ubicacion, &emision, &responsable, &fechaRetiro)
	}
	consultar := func(nombre, venta string) error {
		err := consultarFecha(nombre, venta, fechaRetiroSQL)
		if columnaFechaRetiroFalta(err) {
			return consultarFecha(nombre, venta, "NULL")
		}
		return err
	}
	err = consultar(nombreTitularMunicipalSQL, enlaceTitularMunicipalSQL)
	if tablaMySQLNoExiste(err) {
		err = consultar(nombreRetiroPresencialSQL, enlaceRetiroPresencialSQL)
	}
	if tablaMySQLNoExiste(err) {
		err = consultar("s.nombre", "")
	}
	if tablaMySQLNoExiste(err) {
		return ficha, sql.ErrNoRows
	}
	if err != nil {
		return ficha, err
	}
	if caja, err := leerPagoCajaTramite(ctx, tx, token); err != nil {
		return ficha, err
	} else if caja != nil {
		ficha.caja = caja
		ficha.GiroMunicipal = caja.giro
		ficha.ComprobanteCaja = caja.comprobante
		ficha.CIM, ficha.Memo, ficha.RetiroVenceEn = caja.cim, caja.memo, caja.retiroVence
		ficha.PatenteAutorizada, ficha.ConductorAutorizado = caja.patente, caja.conductor
	}
	if folio.Valid {
		ficha.Comprobante = &comprobanteRetiroQR{
			Folio: folio.String, RetiroID: retiro.Int64, PlantaID: planta.Int64, Planta: lugar.String,
			Ubicacion: ubicacion.String, EmitidoEn: emision.Time, EmitidoPor: responsable.String, FechaRetiro: fechaRetiro,
		}
	}
	ficha.Materiales, err = materialesDeRetiroQR(ctx, tx, cotizacion, retiro)
	if err != nil {
		return ficha, err
	}
	ficha.PuedeEmitir = p.ID > 0 && p.permite("mop") && ficha.Estado == "pendiente_validacion" && ficha.Comprobante == nil
	if retiro.Valid {
		if ficha.Cargas, err = cargasDeRetiroQR(ctx, tx, retiro.Int64); err != nil {
			return ficha, err
		}
	}
	if (ficha.Estado == "autorizado" || ficha.Estado == "cerrado") && ficha.Comprobante != nil {
		err = accesoPlantaEntregaQR(ctx, tx, p, ficha.Comprobante.PlantaID)
		if err != nil && !errors.Is(err, errSinPermiso) {
			return ficha, err
		}
		habilitada := err == nil
		ficha.PuedeEntregar = habilitada && ficha.Estado == "autorizado" &&
			slices.ContainsFunc(ficha.Materiales, func(m materialRetiroQR) bool { return m.Pendiente > 0 })
		// Pendiente de confirmar con el MOP quién autoriza la corrección de una carga.
		ficha.PuedeCorregir = habilitada && slices.ContainsFunc(ficha.Cargas, func(c cargaRetiroQR) bool { return !c.Corregida })
	}
	if ficha.PuedeEmitir {
		ficha.FechaMinimaRetiro, err = fechaMinimaRetiroQR(time.Now())
		if err != nil {
			return ficha, err
		}
		if ficha.GiroMunicipal != "" {
			// La planta de esta autorización ya tiene reservado el volumen, incluso si el saldo libre es cero.
			var reservada plantaRetiroQR
			err = tx.QueryRowContext(ctx, `SELECT pl.id,pl.nombre FROM tramites_municipales_aridos t
				JOIN ordenes_pago_aridos o ON o.id=t.orden_id JOIN plantas pl ON pl.id=t.planta_id AND pl.activa=1
				WHERE o.cotizacion_id=? AND (? OR EXISTS(SELECT 1 FROM usuarios_plantas up WHERE up.usuario_id=? AND up.planta_id=pl.id))`,
				cotizacion, p.permite(), p.ID).Scan(&reservada.ID, &reservada.Nombre)
			if errors.Is(err, sql.ErrNoRows) {
				ficha.PuedeEmitir = false
				err = nil
			} else if err == nil {
				ficha.Plantas = []plantaRetiroQR{reservada}
			}
		} else {
			ficha.Plantas, err = plantasParaRetiroQR(ctx, tx, cotizacion)
		}
		if err != nil {
			return ficha, err
		}
	}
	return ficha, tx.Commit()
}

func materialesDeRetiroQR(ctx context.Context, tx *sql.Tx, cotizacion int64, retiro sql.NullInt64) ([]materialRetiroQR, error) {
	materiales := []materialRetiroQR{}
	rows, err := tx.QueryContext(ctx, `SELECT cm.material_id,m.nombre,cm.cantidad_m3,cm.precio_unitario_clp,
		ROUND(cm.cantidad_m3*cm.precio_unitario_clp,0),COALESCE(a.entregado_m3,0),
		cm.cantidad_m3-COALESCE(a.entregado_m3,0)-COALESCE(a.liberado_m3,0)
		FROM cotizaciones_aridos_materiales cm JOIN materiales m ON m.id=cm.material_id
		LEFT JOIN reservas_aridos a ON a.retiro_id=? AND a.material_id=cm.material_id
		WHERE cm.cotizacion_id=? ORDER BY m.nombre,m.id`, retiro, cotizacion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m materialRetiroQR
		if err = rows.Scan(&m.ID, &m.Material, &m.Cantidad, &m.PrecioUnitarioClp, &m.TotalClp, &m.Entregado, &m.Pendiente); err != nil {
			return nil, err
		}
		materiales = append(materiales, m)
	}
	return materiales, rows.Err()
}

func plantasParaRetiroQR(ctx context.Context, tx *sql.Tx, cotizacion int64) ([]plantaRetiroQR, error) {
	plantas := []plantaRetiroQR{}
	rows, err := tx.QueryContext(ctx, `SELECT p.id,p.nombre FROM plantas p WHERE p.activa=1 AND NOT EXISTS (
		SELECT 1 FROM cotizaciones_aridos_materiales cm
		LEFT JOIN inventario_aridos i ON i.planta_id=p.id AND i.material_id=cm.material_id
		WHERE cm.cotizacion_id=? AND (i.material_id IS NULL OR i.fisico_m3-i.reservado_m3<cm.cantidad_m3)
	) ORDER BY p.nombre,p.id`, cotizacion)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p plantaRetiroQR
		if err = rows.Scan(&p.ID, &p.Nombre); err != nil {
			return nil, err
		}
		plantas = append(plantas, p)
	}
	return plantas, rows.Err()
}

func (s *Servidor) obtenerRetiroQR(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	enChancadora := r.Method == http.MethodGet && r.URL.Query().Get("ambito") == "chancadora"
	if enChancadora && (p.ID <= 0 || !p.permite("operador_chancadora")) {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	ficha, err := s.cargarFichaRetiroQR(r.Context(), r.PathValue("token"), p)
	if enChancadora && (errors.Is(err, sql.ErrNoRows) || err == nil && !ficha.PuedeEntregar && !ficha.PuedeCorregir) {
		escribirError(w, http.StatusNotFound, "retiro_no_pendiente", "Este retiro no está pendiente de entrega en tus plantas", nil)
		return
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, ficha)
}

func (s *Servidor) listarRetirosQR(w http.ResponseWriter, r *http.Request) {
	enChancadora := r.URL.Query().Get("ambito") == "chancadora"
	alcance, args, err := s.alcanceRetiroQR(perfilActual(r), enChancadora)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	buscar := strings.TrimSpace(r.URL.Query().Get("buscar"))
	if len(buscar) > 64 {
		escribirError(w, 400, "folio_invalido", "El folio es demasiado largo", nil)
		return
	}
	saldo, reservas := "NULL", ""
	if enChancadora {
		reservas = ` JOIN LATERAL (SELECT SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3) AS pendiente
			FROM reservas_aridos a WHERE a.retiro_id=q.retiro_id AND a.planta_id=q.planta_id) reserva ON TRUE`
		saldo = "reserva.pendiente"
		if !s.compraDirecta {
			alcance += " AND " + retiroMemoCIMSQL
		}
		if buscar != "" {
			// Al buscar un folio también aparecen los retiros completos, para corregir una carga mal registrada.
			alcance += " AND p.activa=1 AND (" + estadoRetiroQR + ") IN ('autorizado','cerrado')"
		} else {
			alcance += " AND p.activa=1 AND (" + estadoRetiroQR + ")='autorizado' AND reserva.pendiente>0"
		}
	}
	if enChancadora && tokenValidoRetiroQR(buscar) {
		alcance += " AND q.token=?"
		args = append(args, buscar)
	} else if buscar != "" {
		// En el flujo memo + CIM la planta recibe el CIM timbrado: se busca por su folio,
		// por el número del memo (8 o 8/2026) o por el RUT del titular.
		rut, _ := normalizarRUTRetiro(buscar)
		memo := strings.TrimSpace(strings.TrimPrefix(strings.ToUpper(buscar), "N°"))
		alcance += ` AND (LEFT(o.folio,CHAR_LENGTH(?))=? OR LEFT(q.comprobante_folio,CHAR_LENGTH(?))=? OR q.rut=?
			OR EXISTS(SELECT 1 FROM tramites_municipales_aridos tb WHERE tb.orden_id=o.id
				AND (tb.cim=? OR CONCAT(tb.numero_memo,'/',tb.anio_memo)=? OR CAST(tb.numero_memo AS CHAR)=?)))`
		args = append(args, buscar, buscar, buscar, buscar, rut, buscar, memo, memo)
	}
	consultarFecha := func(nombre, venta, fecha string) (*sql.Rows, error) {
		memo := `'',''`
		if venta == enlaceTitularMunicipalSQL {
			memo = `COALESCE(tm.cim,''),COALESCE(CONCAT(tm.numero_memo,'/',tm.anio_memo),'')`
		}
		return s.db.QueryContext(r.Context(), `SELECT q.token,o.folio,`+nombre+`,o.monto_clp,q.simulado,`+estadoRetiroQR+
			`,p.nombre,q.creado_en,q.comprobante_folio,`+fecha+","+saldo+","+memo+desdeRetiroQR+venta+reservas+` WHERE `+alcance+` ORDER BY q.creado_en DESC,q.orden_id DESC LIMIT 50`, args...)
	}
	consultar := func(nombre, venta string) (*sql.Rows, error) {
		rows, err := consultarFecha(nombre, venta, fechaRetiroSQL)
		if columnaFechaRetiroFalta(err) {
			return consultarFecha(nombre, venta, "NULL")
		}
		return rows, err
	}
	rows, err := consultar(nombreTitularMunicipalSQL, enlaceTitularMunicipalSQL)
	if tablaMySQLNoExiste(err) {
		rows, err = consultar(nombreRetiroPresencialSQL, enlaceRetiroPresencialSQL)
	}
	if tablaMySQLNoExiste(err) {
		rows, err = consultar("s.nombre", "")
	}
	if tablaMySQLNoExiste(err) && !s.modoPruebas {
		w.Header().Set("Cache-Control", "no-store")
		escribirJSON(w, http.StatusOK, map[string]any{"filas": []filaRetiroQR{}})
		return
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	filas := []filaRetiroQR{}
	for rows.Next() {
		var fila filaRetiroQR
		if err = rows.Scan(&fila.Token, &fila.Folio, &fila.Cliente, &fila.MontoClp, &fila.Simulado,
			&fila.Estado, &fila.Planta, &fila.PagadoEn, &fila.Comprobante, &fila.FechaRetiro, &fila.PendienteM3, &fila.CIM, &fila.Memo); err != nil {
			s.errorFlujo(w, err)
			return
		}
		filas = append(filas, fila)
	}
	if err = rows.Err(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas})
}

type entradaRetiroQR struct {
	Planta              int64  `json:"planta"`
	RUT                 string `json:"rut"`
	IdentidadVerificada bool   `json:"identidadVerificada"`
	FechaRetiro         string `json:"fechaRetiro"`
}

func (s *Servidor) emitirRetiroQR(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite("mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	if p.ID == 0 {
		s.errorFlujo(w, conflicto("Ingresa con una cuenta individual del MOP para emitir el comprobante"))
		return
	}
	var datos entradaRetiroQR
	if !leerJSON(w, r, &datos) {
		return
	}
	token := r.PathValue("token")
	if !tokenValidoRetiroQR(token) {
		s.errorFlujo(w, sql.ErrNoRows)
		return
	}
	if err := s.emitirComprobanteRetiroQR(r.Context(), p, token, datos); err != nil {
		s.errorFlujo(w, err)
		return
	}
	s.obtenerRetiroQR(w, r)
}

func (s *Servidor) emitirComprobanteRetiroQR(ctx context.Context, p perfil, token string, datos entradaRetiroQR) error {
	rut, valido := normalizarRUTRetiro(datos.RUT)
	if datos.Planta <= 0 || !datos.IdentidadVerificada || !valido {
		return conflicto("Selecciona una planta y confirma el RUT de la cédula")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var ordenID int64
	var simulado bool
	if err = tx.QueryRowContext(ctx, `SELECT q.orden_id,q.simulado FROM control_retiros_aridos q
		WHERE q.token=? AND `+modoRetiroQR, token, s.modoPruebas).Scan(&ordenID, &simulado); err != nil {
		if tablaMySQLNoExiste(err) {
			return sql.ErrNoRows
		}
		return err
	}
	orden, err := leerOrden(ctx, tx, ordenID)
	if err != nil {
		return err
	}
	if orden.cuentaMunicipal {
		if err = accesoPlanta(ctx, tx, p, datos.Planta); err != nil {
			return err
		}
	}
	var planta sql.NullInt64
	var fechaRegistrada sql.NullString
	var folioOrden, declarado string
	if err = tx.QueryRowContext(ctx, `SELECT q.rut,q.planta_id,o.folio,`+fechaRetiroSQL+` FROM control_retiros_aridos q
		JOIN ordenes_pago_aridos o ON o.id=q.orden_id WHERE q.orden_id=? FOR UPDATE OF q`, ordenID).
		Scan(&declarado, &planta, &folioOrden, &fechaRegistrada); err != nil {
		if columnaFechaRetiroFalta(err) {
			return conflicto("Aplica migracion_fecha_retiro_aridos.sql para emitir comprobantes con fecha de retiro")
		}
		return err
	}
	if declarado != rut {
		return conflicto("El RUT de la cédula no es el del trámite. Solo el titular puede autorizar el retiro con su cédula")
	}
	if planta.Valid {
		if planta.Int64 != datos.Planta {
			return conflicto("El comprobante ya está emitido para otra planta")
		}
		if datos.FechaRetiro != "" && (!fechaRegistrada.Valid || datos.FechaRetiro != fechaRegistrada.String) {
			return conflicto("El comprobante ya está emitido y su fecha de retiro se conserva")
		}
		return tx.Commit()
	}
	if !fechaValida(datos.FechaRetiro) {
		return conflicto("Selecciona una fecha de retiro válida")
	}
	hoy, err := fechaMinimaRetiroQR(time.Now())
	if err != nil {
		return err
	}
	if datos.FechaRetiro < hoy {
		return conflicto("La fecha de retiro debe ser hoy o posterior en Rapa Nui")
	}
	if err = comprobarPagoRetiroQR(ctx, tx, ordenID, orden.monto, simulado); err != nil {
		return err
	}
	// El registro histórico vincula las reservas a una referencia interna estable.
	entrada := entradaFlujo{ID: ordenID, Planta: datos.Planta, Tipo: "centro_costo", Nombre: folioOrden}
	retiro, err := autorizarOrdenRetiroFlujo(ctx, tx, p, entrada, orden)
	if err != nil {
		return err
	}
	folio, err := folioFlujo("RET")
	if err != nil {
		return err
	}
	if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE control_retiros_aridos
		SET planta_id=?,retiro_id=?,comprobante_folio=?,emitido_por=?,emitido_en=UTC_TIMESTAMP(3),fecha_retiro=?
		WHERE orden_id=? AND comprobante_folio IS NULL`, datos.Planta, retiro, folio, p.ID, datos.FechaRetiro, ordenID)); err != nil {
		return err
	}
	detalle, _ := json.Marshal(map[string]string{"fechaRetiro": datos.FechaRetiro})
	if err = auditarAccionFlujo(ctx, tx, p.ID, ordenID, "retiro_qr", "emitir_comprobante", string(detalle)); err != nil {
		return err
	}
	if orden.cuentaMunicipal {
		if err = encolarAvisoTramite(ctx, tx, ordenID, avisoAutorizado, ""); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func comprobarPagoRetiroQR(ctx context.Context, tx *sql.Tx, orden, monto int64, simulado bool) error {
	canal := "flow"
	if simulado {
		canal = "simulado"
	}
	var confirmado bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pagos_aridos
		WHERE orden_id=? AND canal=? AND estado='confirmado' AND monto_clp=?)`, orden, canal, monto).Scan(&confirmado); err != nil {
		return err
	}
	if !confirmado && !simulado {
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pagos_aridos p
			JOIN ventas_presenciales_aridos v ON v.orden_id=p.orden_id AND v.medio=?
			WHERE p.orden_id=? AND p.canal='banco' AND p.medio='transferencia'
				AND p.estado='confirmado' AND p.monto_clp=?)`, medioTransferenciaVenta, orden, monto).Scan(&confirmado)
		if err != nil && !tablaMySQLNoExiste(err) {
			return err
		}
	}
	if !confirmado && !simulado {
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pagos_aridos p JOIN cuentas_recaudadoras a ON a.id=p.cuenta_recaudadora_id
			WHERE p.orden_id=? AND a.codigo=? AND p.canal='caja_municipal' AND p.estado='confirmado' AND p.monto_clp=?)`, orden, cuentaCajaTramites, monto).Scan(&confirmado)
		if err != nil {
			return err
		}
	}
	if !confirmado {
		return conflicto("El pago todavía no está registrado. Revisa el trámite en el MOP")
	}
	return nil
}
