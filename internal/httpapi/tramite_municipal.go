package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const cuentaCajaTramites = "CAJA_TRAMITES_ARIDOS"

type lineaSolicitudMunicipal struct {
	Material   int64   `json:"material"`
	Cantidad   float64 `json:"cantidad"`
	Solicitada float64 `json:"solicitada"`
}

type solicitudMunicipal struct {
	Operacion string                    `json:"operacion"`
	Planta    int64                     `json:"plantaId"`
	RUT       string                    `json:"rut"`
	Nombre    string                    `json:"nombre"`
	Apellido  string                    `json:"apellido"`
	Celular   string                    `json:"celular"`
	Correo    string                    `json:"correo"`
	Total     int64                     `json:"total"`
	Lineas    []lineaSolicitudMunicipal `json:"lineas"`
}

type documentoMunicipal struct {
	Giro        string `json:"giro"`
	Comprobante string `json:"comprobante"`
	Fecha       string `json:"fecha"`
	Monto       int64  `json:"monto"`
	Motivo      string `json:"motivo"`
	// GiroSinEfecto registra que la Municipalidad confirmó que el giro emitido ya no se cobrará.
	GiroSinEfecto bool `json:"giroSinEfecto"`
}

func (s *Servidor) registrarRutasTramitesMunicipales(mux *http.ServeMux) {
	registrar := func(ruta string, handler http.HandlerFunc, roles ...string) {
		mux.Handle(ruta, s.autenticar(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := perfilActual(r)
			if p.ID <= 0 || !p.permite(roles...) {
				s.errorFlujo(w, errSinPermiso)
				return
			}
			w.Header().Set("Cache-Control", "private, no-store")
			handler(w, r)
		})))
	}
	const base = "/api/tramites-municipales"
	lectores := []string{"mop", "atencion_municipal", "tesoreria", "cliente"}
	registrar("GET "+base, s.listarTramitesMunicipales, lectores...)
	registrar("GET "+base+"/{folio}", s.obtenerTramiteMunicipal, lectores...)
	registrar("GET "+base+"/opciones", s.opcionesTramiteMunicipal, "mop")
	registrar("GET "+base+"/clientes", s.clientesTramiteMunicipal, "mop")
	registrar("GET "+base+"/resumen-dia", s.resumenDiaMunicipal, "mop", "atencion_municipal", "tesoreria")
	registrar("GET "+base+"/tiempos", s.tiemposTramites, "mop")
	registrar("POST "+base, s.crearTramiteMunicipal, "mop")
	registrar("POST "+base+"/{folio}/cim", s.registrarCIMTramite, "mop")
	registrar("POST "+base+"/{folio}/reprogramar", s.reprogramarRetiroTramite, "mop")
	for accion, rol := range map[string]string{"giro": "atencion_municipal", "pago": "tesoreria", "anular": "mop"} {
		registrar("POST "+base+"/{folio}/"+accion, func(w http.ResponseWriter, r *http.Request) {
			s.actualizarTramiteMunicipal(w, r, accion)
		}, rol)
	}
}

func textoTramiteValido(s string, max int) bool {
	return validarLargo("Dato", s, 1, max) == nil && !strings.ContainsFunc(s, unicode.IsControl)
}

func normalizarSolicitudMunicipal(e *solicitudMunicipal) error {
	e.Operacion = strings.ToLower(strings.TrimSpace(e.Operacion))
	e.Nombre = strings.Join(strings.Fields(e.Nombre), " ")
	e.Apellido = strings.Join(strings.Fields(e.Apellido), " ")
	e.Celular = strings.TrimSpace(e.Celular)
	e.Correo = strings.ToLower(strings.TrimSpace(e.Correo))
	rut, ok := normalizarRUTRetiro(e.RUT)
	if !ok {
		return conflicto("Revisa el RUT: el dígito verificador no coincide")
	}
	e.RUT = rut
	if !nombrePersonaValido(e.Nombre, 120) || !nombrePersonaValido(e.Apellido, 120) {
		return conflicto("Escribe el nombre y el apellido solo con letras")
	}
	if e.Celular != "" {
		if e.Celular, ok = normalizarCelular(e.Celular); !ok {
			return conflicto("El celular debe tener 9 dígitos, por ejemplo 912345678")
		}
	}
	if e.Correo != "" && !correoValido(e.Correo) {
		return conflicto("Revisa el correo, por ejemplo nombre@gmail.com")
	}
	if !identificadorCompra.MatchString(e.Operacion) || e.Planta <= 0 || e.Total <= 0 || e.Total > maximoTotalCompraDirecta || len(e.Lineas) == 0 || len(e.Lineas) > 100 {
		return conflicto("Selecciona una planta y el material que vas a autorizar")
	}
	sort.Slice(e.Lineas, func(i, j int) bool { return e.Lineas[i].Material < e.Lineas[j].Material })
	var previo int64
	for i := range e.Lineas {
		l := &e.Lineas[i]
		if l.Solicitada == 0 {
			l.Solicitada = l.Cantidad
		}
		if l.Material <= previo || !cantidadValida(l.Cantidad) || !cantidadValida(l.Solicitada) || l.Solicitada < l.Cantidad {
			return conflicto("Los m³ autorizados deben ser positivos y no superar los solicitados")
		}
		previo = l.Material
	}
	return nil
}

func (s *Servidor) errorTramite(w http.ResponseWriter, err error) {
	if tablaMySQLNoExiste(err) {
		escribirError(w, 503, "actualizacion_pendiente", "Falta aplicar la migración de trámites municipales.", nil)
		return
	}
	s.errorFlujo(w, err)
}

func (s *Servidor) crearTramiteMunicipal(w http.ResponseWriter, r *http.Request) {
	var e solicitudMunicipal
	if !leerJSON(w, r, &e) {
		return
	}
	if err := normalizarSolicitudMunicipal(&e); err != nil {
		s.errorFlujo(w, err)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	modalidad := modalidadMemoCIM
	if s.tramiteGiroCaja {
		modalidad = modalidadGiroCaja
	}
	folio, err := registrarSolicitudMunicipal(ctx, tx, perfilActual(r), e, modalidad)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	r.SetPathValue("folio", folio)
	s.obtenerTramiteMunicipal(w, r)
}

func registrarSolicitudMunicipal(ctx context.Context, tx *sql.Tx, p perfil, e solicitudMunicipal, modalidad string) (string, error) {
	memo := modalidad == modalidadMemoCIM
	if err := accesoPlanta(ctx, tx, p, e.Planta); err != nil {
		return "", err
	}
	cuerpo, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	huella := sha256.Sum256(cuerpo)
	if _, err = tx.ExecContext(ctx, `INSERT INTO tramites_municipales_aridos
		(creado_por,operacion,huella,planta_id,rut,nombre,apellido,celular,correo,creado_en)
		VALUES(?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE operacion=tramites_municipales_aridos.operacion`,
		p.ID, e.Operacion, huella[:], e.Planta, e.RUT, e.Nombre, e.Apellido, e.Celular, e.Correo); err != nil {
		return "", err
	}
	var anterior []byte
	var folioExistente sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT t.huella,o.folio FROM tramites_municipales_aridos t
		LEFT JOIN ordenes_pago_aridos o ON o.id=t.orden_id WHERE t.creado_por=? AND t.operacion=? FOR UPDATE OF t`,
		p.ID, e.Operacion).Scan(&anterior, &folioExistente); err != nil {
		return "", err
	}
	if !bytes.Equal(huella[:], anterior) {
		return "", conflicto("Esta operación ya se utilizó para otro trámite")
	}
	if folioExistente.Valid {
		return folioExistente.String, nil
	}
	var plantaActiva bool
	if err = tx.QueryRowContext(ctx, "SELECT activa FROM plantas WHERE id=? FOR SHARE", e.Planta).Scan(&plantaActiva); err != nil {
		return "", err
	}
	if !plantaActiva {
		return "", conflicto("Selecciona una planta activa")
	}
	// El correlativo del año se toma antes de revisar las compras pendientes: su bloqueo ordena
	// dos memos simultáneos del mismo RUT y el segundo ve al primero.
	hoy, err := diaRapaNui(ahoraTramite())
	if err != nil {
		return "", err
	}
	anioMemo, _ := strconv.Atoi(hoy[:4])
	var numeroMemo int64
	if memo {
		if numeroMemo, err = asignarNumeroMemo(ctx, tx, anioMemo); err != nil {
			return "", err
		}
		if err = comprobarComprasPendientes(ctx, tx, e.RUT); err != nil {
			return "", err
		}
	}
	compra := entradaCompraDirecta{Total: e.Total}
	var solicitadas []lineaFlujo
	for _, l := range e.Lineas {
		compra.Lineas = append(compra.Lineas, lineaCompraDirecta{Material: l.Material, Cantidad: l.Cantidad})
		solicitadas = append(solicitadas, lineaFlujo{Material: l.Material, Cantidad: l.Solicitada})
	}
	aprobadas, err := valorarCompraDirecta(ctx, tx, compra)
	if err != nil {
		var regla *conflictoError
		if errors.As(err, &regla) && strings.HasPrefix(regla.mensaje, "El total cambió") {
			return "", conflicto("Los precios cambiaron mientras completabas la solicitud. Actualiza la pantalla y revisa el monto antes de autorizar.")
		}
		return "", err
	}
	cliente, err := solicitantePresencialPorRUT(ctx, tx, e.RUT, e.Nombre+" "+e.Apellido)
	if err != nil {
		return "", err
	}
	pedido, err := registrarPedidoFlujo(ctx, tx, p.ID, "ventanilla", entradaFlujo{Cliente: cliente, Referencia: e.Correo, Lineas: solicitadas, Nota: "Solicitud presencial de áridos"})
	if err != nil {
		return "", err
	}
	cotizacion, err := idCompraDirecta(cotizarFlujo(ctx, tx, p, entradaFlujo{ID: pedido, Lineas: aprobadas, Hasta: time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)}))
	if err != nil {
		return "", err
	}
	if err = aceptarCotizacionRegistrada(ctx, tx, p.ID, cotizacion); err != nil {
		return "", err
	}
	folio, err := folioFlujo("MOP")
	if err != nil {
		return "", err
	}
	var cuenta int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM cuentas_recaudadoras WHERE codigo=? AND admite_flow=0 AND activa=0`, cuentaCajaTramites).Scan(&cuenta)
	if errors.Is(err, sql.ErrNoRows) {
		return "", conflicto("Revisa la configuración de la caja municipal en la migración de trámites")
	}
	if err != nil {
		return "", err
	}
	orden, err := insertarID(ctx, tx, `INSERT INTO ordenes_pago_aridos(folio,cotizacion_id,cuenta_recaudadora_id,monto_clp,instrucciones_pago,emitida_por,emitida_en)
		VALUES(?,?,?,?,'Paga en el banco y lleva el comprobante con este memo a la Municipalidad para obtener el CIM.',?,UTC_TIMESTAMP(3))`, folio, cotizacion, cuenta, e.Total, p.ID)
	if err != nil {
		return "", err
	}
	retiro, err := insertarID(ctx, tx, `INSERT INTO retiros_aridos(orden_id,autorizado_por,estado) VALUES(?,?,'pendiente_visacion')`, orden, p.ID)
	if err != nil {
		return "", err
	}
	for _, l := range aprobadas {
		if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE inventario_aridos SET reservado_m3=reservado_m3+?
			WHERE planta_id=? AND material_id=? AND fisico_m3-reservado_m3>=?`, m3(l.Cantidad), e.Planta, l.Material, m3(l.Cantidad))); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO reservas_aridos(retiro_id,planta_id,material_id,cantidad_m3) VALUES(?,?,?,?)`, retiro, e.Planta, l.Material, m3(l.Cantidad)); err != nil {
			return "", err
		}
		if err = movimientoFlujo(ctx, tx, p, e.Planta, l.Material, retiro, nil, "reserva", "Autorización MOP "+folio, "", 0, l.Cantidad); err != nil {
			return "", err
		}
	}
	if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET orden_id=? WHERE creado_por=? AND operacion=? AND orden_id IS NULL`, orden, p.ID, e.Operacion)); err != nil {
		return "", err
	}
	if memo {
		if err = prepararMemo(ctx, tx, orden, anioMemo, numeroMemo, hoy); err != nil {
			return "", err
		}
	} else if _, err = tx.ExecContext(ctx, `UPDATE ordenes_pago_aridos SET instrucciones_pago='Presenta la autorización del MOP para obtener el giro municipal.' WHERE id=?`, orden); err != nil {
		return "", err
	}
	if err = encolarAvisoTramite(ctx, tx, orden, avisoRegistrado, ""); err != nil {
		return "", err
	}
	if !memo {
		return folio, auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", "autorizar_disponibilidad", nil)
	}
	detalle, _ := json.Marshal(map[string]string{"memo": numeroMemoTexto(numeroMemo, int64(anioMemo))})
	return folio, auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", "emitir_memo", string(detalle))
}

func (s *Servidor) actualizarTramiteMunicipal(w http.ResponseWriter, r *http.Request, accion string) {
	var e documentoMunicipal
	if !leerJSON(w, r, &e) {
		return
	}
	e.Giro = strings.TrimSpace(e.Giro)
	e.Comprobante = strings.TrimSpace(e.Comprobante)
	e.Motivo = strings.TrimSpace(e.Motivo)
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	err = s.registrarDocumentoMunicipal(ctx, tx, perfilActual(r), r.PathValue("folio"), accion, e)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	s.obtenerTramiteMunicipal(w, r)
}

func (s *Servidor) registrarDocumentoMunicipal(ctx context.Context, tx *sql.Tx, p perfil, folio, accion string, e documentoMunicipal) error {
	var orden, planta, cuenta, total, retiro int64
	var rut, correo, giro, comprobante, fecha, motivo string
	var anulado, pagado bool
	var girado sql.NullTime
	var modalidad string
	err := tx.QueryRowContext(ctx, `SELECT t.modalidad,o.id,t.planta_id,o.cuenta_recaudadora_id,o.monto_clp,re.id,t.rut,t.correo,
		COALESCE(t.giro,''),t.girado_en,t.pago_id IS NOT NULL,COALESCE(pg.referencia_caja,''),COALESCE(DATE_FORMAT(pg.pagado_en,'%Y-%m-%d'),''),
		t.anulado_en IS NOT NULL,COALESCE(t.motivo_anulacion,'')
		FROM ordenes_pago_aridos o JOIN tramites_municipales_aridos t ON t.orden_id=o.id
		JOIN retiros_aridos re ON re.orden_id=o.id LEFT JOIN pagos_aridos pg ON pg.id=t.pago_id
		WHERE o.folio=? FOR UPDATE OF o,t`, folio).Scan(&modalidad, &orden, &planta, &cuenta, &total, &retiro, &rut, &correo, &giro, &girado, &pagado, &comprobante, &fecha, &anulado, &motivo)
	if err != nil {
		return err
	}
	if accion == "anular" {
		if err = accesoPlanta(ctx, tx, p, planta); err != nil {
			return err
		}
		if anulado && e.Motivo == motivo {
			return nil
		}
	}
	if anulado {
		return conflicto("Este trámite está anulado. No hagas más pasos: no se cobra ni se entrega material")
	}
	if modalidad == modalidadMemoCIM && accion != "anular" {
		return conflicto("Este trámite usa memo y CIM: el cliente paga en el banco, la Municipalidad emite el CIM y el MOP lo registra")
	}
	switch accion {
	case "giro":
		if !numeroDocumentoValido(e.Giro, 100) {
			return conflicto("Escribe el número oficial del giro municipal: letras, números y guiones")
		}
		if giro == e.Giro {
			return nil
		}
		if giro != "" {
			return conflicto("Este trámite ya tiene el giro " + giro + ". No emitas otro")
		}
		_, err = tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET giro=?,girado_en=UTC_TIMESTAMP(3),girado_por=? WHERE orden_id=?`, e.Giro, p.ID, orden)
		if duplicadoRegistro(err) {
			return conflicto("Este giro municipal ya está registrado en otro trámite")
		}
		if err == nil {
			err = encolarAvisoTramite(ctx, tx, orden, avisoGirado, "")
		}
	case "pago":
		if giro == "" {
			return conflicto("Este trámite todavía no tiene giro. Envía al vecino a Atención municipal antes de cobrar")
		}
		if pagado {
			if comprobante == e.Comprobante && fecha == e.Fecha {
				return nil
			}
			return conflicto("Este trámite ya se pagó con el comprobante " + comprobante + ". No lo cobres de nuevo")
		}
		if e.Monto != total {
			return conflicto("El monto debe ser exactamente " + pesosCompra(total) + ", que es lo que dice el giro")
		}
		if !numeroDocumentoValido(e.Comprobante, 100) || !fechaValida(e.Fecha) {
			return conflicto("Escribe el número del comprobante de Caja y la fecha del pago")
		}
		hoy, errFecha := fechaMinimaRetiroQR(time.Now())
		if errFecha != nil {
			return errFecha
		}
		if e.Fecha > hoy {
			return conflicto("La fecha del pago no puede ser posterior a hoy en Rapa Nui")
		}
		if girado.Valid {
			diaGiro, errGiro := fechaMinimaRetiroQR(girado.Time)
			if errGiro != nil {
				return errGiro
			}
			if e.Fecha < diaGiro {
				return conflicto("La fecha del pago no puede ser anterior al giro, registrado el " + fechaLegible(diaGiro))
			}
		}
		var pago int64
		pago, err = insertarID(ctx, tx, `INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,medio,estado,monto_clp,referencia_caja,pagado_en,confirmado_en,confirmado_por,creado_por)
			VALUES(?,?,'caja_municipal','caja_municipal','confirmado',?,?,?,UTC_TIMESTAMP(3),?,?)`, orden, cuenta, total, e.Comprobante, e.Fecha, p.ID, p.ID)
		if duplicadoRegistro(err) {
			return conflicto("El comprobante de caja ya está registrado en otro trámite")
		}
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE tramites_municipales_aridos SET pago_id=? WHERE orden_id=?", pago, orden); err != nil {
			return err
		}
		if _, err = registrarRetiroDigital(ctx, tx, orden, rut, false); err != nil {
			return err
		}
		if correo != "" {
			err = s.encolarCorreoCompra(ctx, tx, orden)
		}
	case "anular":
		if pagado {
			return conflicto("Este trámite ya está pagado, así que no se puede anular desde el sistema. Consulta con Tesorería qué hacer")
		}
		if !textoTramiteValido(e.Motivo, 255) {
			return conflicto("Escribe el motivo de la anulación")
		}
		// Pendiente de confirmar con la Municipalidad quién deja sin efecto un giro emitido.
		if giro != "" && !e.GiroSinEfecto {
			return conflicto("Este trámite antiguo tiene la orden de pago " + giro + ". Confirma con la Municipalidad que quedó sin efecto antes de anular")
		}
		err = anularReservaMunicipal(ctx, tx, p, orden, retiro, planta, e.Motivo)
		if err == nil {
			err = encolarAvisoTramite(ctx, tx, orden, avisoAnulado, "")
		}
	default:
		return conflicto("Acción municipal desconocida")
	}
	if err != nil {
		return err
	}
	var detalle any
	if accion == "anular" && giro != "" {
		datos, _ := json.Marshal(map[string]any{"giro": giro, "giroSinEfecto": true})
		detalle = string(datos)
	}
	return auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", accion, detalle)
}

// fechaLegible muestra una fecha AAAA-MM-DD como DD/MM/AAAA.
func fechaLegible(fecha string) string {
	if len(fecha) != 10 {
		return fecha
	}
	return fecha[8:10] + "/" + fecha[5:7] + "/" + fecha[0:4]
}

func anularReservaMunicipal(ctx context.Context, tx *sql.Tx, p perfil, orden, retiro, planta int64, motivo string) error {
	if err := liberarReservasTramite(ctx, tx, p, retiro, planta, motivo); err != nil {
		return err
	}
	var err error
	if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE retiros_aridos SET estado='revocado',motivo_revocacion=? WHERE id=? AND estado='pendiente_visacion'`, motivo, retiro)); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ordenes_pago_aridos SET estado='anulada' WHERE id=?`, orden); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET anulado_en=UTC_TIMESTAMP(3),anulado_por=?,motivo_anulacion=? WHERE orden_id=?`, p.ID, motivo, orden)
	return err
}
