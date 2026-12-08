package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Flujo Memorándum + CIM. El MOP emite el memo y reserva el material; el cliente paga en el
// banco, la Municipalidad emite el CIM en su propio sistema y el MOP lo registra junto con la
// fecha de retiro. Los pasos de giro y Caja municipal quedan para los trámites giro_caja.
const (
	modalidadMemoCIM  = "memo_cim"
	modalidadGiroCaja = "giro_caja"
	// diasVigenciaMemo cuenta el día de emisión: un memo del 01-12 vence el 15-12.
	diasVigenciaMemo = 15
	// diasPlazoRetiro cuenta el día en que el MOP registra el CIM.
	diasPlazoRetiro = 21
)

// ahoraTramite permite fijar el reloj en las pruebas de vigencia.
var ahoraTramite = time.Now

// plazoRapaNui devuelve el último día de un plazo de "dias" días que parte en "desde"
// (AAAA-MM-DD, hora de Rapa Nui, contando ese día) y el instante UTC en que el plazo termina.
func plazoRapaNui(desde string, dias int) (string, time.Time, error) {
	zona, err := time.LoadLocation("Pacific/Easter")
	if err != nil {
		return "", time.Time{}, err
	}
	inicio, err := time.ParseInLocation(time.DateOnly, desde, zona)
	if err != nil {
		return "", time.Time{}, err
	}
	ultimo := inicio.AddDate(0, 0, dias-1)
	hasta := time.Date(ultimo.Year(), ultimo.Month(), ultimo.Day()+1, 0, 0, 0, 0, zona)
	return ultimo.Format(time.DateOnly), hasta.UTC(), nil
}

func diaRapaNui(t time.Time) (string, error) {
	return fechaMinimaRetiroQR(t)
}

// numeroMemoTexto es el número que se imprime y con el que se busca: "8/2026".
func numeroMemoTexto(numero, anio int64) string {
	if numero <= 0 {
		return ""
	}
	return strconv.FormatInt(numero, 10) + "/" + strconv.FormatInt(anio, 10)
}

// asignarNumeroMemo toma el siguiente correlativo del año. El bloqueo de la fila del año también
// ordena las emisiones simultáneas, así la regla de compras pendientes ve los memos recién creados.
func asignarNumeroMemo(ctx context.Context, tx *sql.Tx, anio int) (int64, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO correlativos_memo_aridos(anio,ultimo) VALUES(?,0)
		ON DUPLICATE KEY UPDATE anio=anio`, anio); err != nil {
		return 0, err
	}
	var ultimo int64
	if err := tx.QueryRowContext(ctx, `SELECT ultimo FROM correlativos_memo_aridos WHERE anio=? FOR UPDATE`, anio).Scan(&ultimo); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE correlativos_memo_aridos SET ultimo=? WHERE anio=?`, ultimo+1, anio); err != nil {
		return 0, err
	}
	return ultimo + 1, nil
}

// comprobarComprasPendientes aplica la condición IV del memo: no se emiten nuevas autorizaciones
// si el titular tiene un memo vigente sin CIM o una compra pagada que todavía no retira completa.
func comprobarComprasPendientes(ctx context.Context, tx *sql.Tx, rut string) error {
	var folio, estado string
	var numero, anio sql.NullInt64
	var pendiente float64
	err := tx.QueryRowContext(ctx, `SELECT o.folio,t.numero_memo,t.anio_memo,
		CASE WHEN t.pago_id IS NULL THEN 'sin_cim' ELSE 'por_retirar' END,
		COALESCE((SELECT SUM(a.cantidad_m3-a.entregado_m3-a.liberado_m3) FROM reservas_aridos a WHERE a.retiro_id=re.id),0)
		FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id
		JOIN retiros_aridos re ON re.orden_id=o.id
		WHERE t.rut=? AND t.anulado_en IS NULL AND o.estado NOT IN ('anulada','vencida')
			AND re.estado NOT IN ('cerrado','revocado')
			AND NOT (t.modalidad='memo_cim' AND t.pago_id IS NULL AND t.memo_vence_hasta<=UTC_TIMESTAMP(3))
		ORDER BY o.id LIMIT 1`, rut).Scan(&folio, &numero, &anio, &estado, &pendiente)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	documento := "el trámite " + folio
	if numero.Valid {
		documento = "el memo N° " + numeroMemoTexto(numero.Int64, anio.Int64)
	}
	if estado == "sin_cim" {
		return conflicto("No se puede emitir otro memo: este RUT tiene " + documento + " vigente y sin CIM. Anúlalo antes si el cliente ya no lo usará")
	}
	return conflicto("No se puede emitir otro memo: este RUT todavía no retira " + cantidadCompra(pendiente) + " m³ de " + documento + " (condición IV del memo)")
}

// prepararMemo deja el número, la vigencia y la modalidad del trámite recién creado.
func prepararMemo(ctx context.Context, tx *sql.Tx, orden int64, anio int, numero int64, hoy string) error {
	vence, hasta, err := plazoRapaNui(hoy, diasVigenciaMemo)
	if err != nil {
		return err
	}
	if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET modalidad='memo_cim',anio_memo=?,numero_memo=?,
		memo_vence_en=?,memo_vence_hasta=? WHERE orden_id=?`, anio, numero, vence, hasta, orden)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE ordenes_pago_aridos SET vence_en=?,
		instrucciones_pago='Paga en el banco y lleva el comprobante con este memo a la Municipalidad para obtener el CIM.' WHERE id=?`, hasta, orden)
	return err
}

type entradaCIM struct {
	CIM         string `json:"cim"`
	FechaPago   string `json:"fechaPago"`
	Monto       int64  `json:"monto"`
	RUT         string `json:"rut"`
	FechaRetiro string `json:"fechaRetiro"`
	Timbrado    bool   `json:"timbrado"`
	Patente     string `json:"patente"`
	Conductor   string `json:"conductor"`
}

func (s *Servidor) registrarCIMTramite(w http.ResponseWriter, r *http.Request) {
	var e entradaCIM
	if !leerJSON(w, r, &e) {
		return
	}
	e.CIM = strings.TrimSpace(e.CIM)
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	err = registrarCIM(ctx, tx, perfilActual(r), r.PathValue("folio"), e)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	s.obtenerTramiteMunicipal(w, r)
}

func registrarCIM(ctx context.Context, tx *sql.Tx, p perfil, folio string, e entradaCIM) error {
	if p.ID <= 0 {
		return conflicto("Ingresa con una cuenta individual del MOP para registrar el CIM")
	}
	var orden, planta, cuenta, total, retiro, numero, anio int64
	var rut, modalidad, cimActual, estadoOrden, estadoRetiro, venceMemo, fechaRetiroActual string
	var pagado, anulado bool
	var creado time.Time
	err := tx.QueryRowContext(ctx, `SELECT o.id,t.planta_id,o.cuenta_recaudadora_id,o.monto_clp,re.id,t.rut,t.modalidad,
		COALESCE(t.cim,''),o.estado,re.estado,COALESCE(DATE_FORMAT(t.memo_vence_en,'%Y-%m-%d'),''),t.pago_id IS NOT NULL,
		t.anulado_en IS NOT NULL,t.creado_en,COALESCE(t.numero_memo,0),COALESCE(t.anio_memo,0),
		COALESCE((SELECT DATE_FORMAT(q.fecha_retiro,'%Y-%m-%d') FROM control_retiros_aridos q WHERE q.orden_id=o.id),'')
		FROM ordenes_pago_aridos o JOIN tramites_municipales_aridos t ON t.orden_id=o.id
		JOIN retiros_aridos re ON re.orden_id=o.id WHERE o.folio=? FOR UPDATE OF o,t,re`, folio).
		Scan(&orden, &planta, &cuenta, &total, &retiro, &rut, &modalidad, &cimActual, &estadoOrden, &estadoRetiro, &venceMemo,
			&pagado, &anulado, &creado, &numero, &anio, &fechaRetiroActual)
	if err != nil {
		return err
	}
	if err = accesoPlanta(ctx, tx, p, planta); err != nil {
		return err
	}
	if modalidad != modalidadMemoCIM {
		return conflicto("Este trámite es anterior al memo: sigue con el giro y el pago en Caja municipal")
	}
	if anulado {
		return conflicto("Este memo está anulado. No registres el CIM: el cliente debe pedir un memo nuevo")
	}
	if pagado {
		if cimActual == e.CIM && (e.FechaRetiro == "" || e.FechaRetiro == fechaRetiroActual) {
			return nil
		}
		return conflicto("Este memo ya tiene registrado el CIM " + cimActual + ". No lo registres de nuevo")
	}
	normalizado, valido := normalizarRUTRetiro(e.RUT)
	if !valido {
		return conflicto("Revisa el RUT de la cédula: el dígito verificador no coincide")
	}
	if normalizado != rut {
		return conflicto("El RUT de la cédula no es el del memo. Solo el titular puede registrar el CIM")
	}
	if !numeroDocumentoValido(e.CIM, 30) {
		return conflicto("Escribe el folio del CIM tal como aparece en el formulario: letras, números y guiones")
	}
	if e.Monto != total {
		return conflicto("El total girado del CIM debe ser exactamente " + pesosCompra(total) + ", que es el total del memo")
	}
	if !fechaValida(e.FechaPago) {
		return conflicto("Escribe la fecha de pago del CIM")
	}
	ahora := ahoraTramite()
	hoy, err := diaRapaNui(ahora)
	if err != nil {
		return err
	}
	emision, err := diaRapaNui(creado)
	if err != nil {
		return err
	}
	if e.FechaPago > hoy {
		return conflicto("La fecha de pago del CIM no puede ser posterior a hoy en Rapa Nui")
	}
	if e.FechaPago < emision {
		return conflicto("La fecha de pago del CIM no puede ser anterior a la emisión del memo, el " + fechaLegible(emision))
	}
	if venceMemo != "" && e.FechaPago > venceMemo {
		return conflicto("El CIM se pagó el " + fechaLegible(e.FechaPago) + ", después del vencimiento del memo (" + fechaLegible(venceMemo) + "). El cliente debe pedir un memo nuevo")
	}
	if !e.Timbrado {
		return conflicto("Timbra el CIM con el timbre de agua y marca la casilla antes de guardar")
	}
	venceRetiro, hastaRetiro, err := plazoRapaNui(hoy, diasPlazoRetiro)
	if err != nil {
		return err
	}
	if !fechaValida(e.FechaRetiro) || e.FechaRetiro < hoy || e.FechaRetiro > venceRetiro {
		return conflicto("Elige una fecha de retiro entre hoy y el " + fechaLegible(venceRetiro) + " (plazo de 21 días)")
	}
	patente, conductor, err := camionRetiro(e.Patente, e.Conductor)
	if err != nil {
		return err
	}
	if estadoOrden == "vencida" || estadoRetiro == "revocado" {
		// El memo venció sin CIM y su reserva se liberó, pero el pago se hizo dentro de la vigencia.
		if err = reactivarReservaMemo(ctx, tx, p, orden, retiro, planta, numeroMemoTexto(numero, anio)); err != nil {
			return err
		}
	} else if estadoOrden != "emitida" || estadoRetiro != "pendiente_visacion" {
		return conflicto("Este memo no admite registrar un CIM en su estado actual")
	}
	pago, err := insertarID(ctx, tx, `INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,medio,estado,monto_clp,referencia_caja,pagado_en,confirmado_en,confirmado_por,creado_por)
		VALUES(?,?,'caja_municipal','caja_municipal','confirmado',?,?,?,UTC_TIMESTAMP(3),?,?)`, orden, cuenta, total, "CIM "+e.CIM, e.FechaPago, p.ID, p.ID)
	if duplicadoRegistro(err) {
		return conflicto("El CIM " + e.CIM + " ya está registrado en otro memo")
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET pago_id=?,cim=?,cim_registrado_por=?,cim_registrado_en=UTC_TIMESTAMP(3),
		cim_timbrado=1,retiro_vence_en=?,retiro_vence_hasta=?,patente_retiro=?,conductor_retiro=? WHERE orden_id=?`,
		pago, e.CIM, p.ID, venceRetiro, hastaRetiro, patente, conductor, orden)
	if duplicadoRegistro(err) {
		return conflicto("El CIM " + e.CIM + " ya está registrado en otro memo")
	}
	if err != nil {
		return err
	}
	if _, err = registrarRetiroDigital(ctx, tx, orden, rut, false); err != nil {
		return err
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return err
	}
	entrada := entradaFlujo{ID: orden, Planta: planta, Tipo: "cim", Nombre: e.CIM, Referencia: numeroMemoTexto(numero, anio)}
	idRetiro, err := autorizarOrdenRetiroFlujo(ctx, tx, p, entrada, o)
	if err != nil {
		return err
	}
	folioRetiro, err := folioFlujo("RET")
	if err != nil {
		return err
	}
	if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE control_retiros_aridos
		SET planta_id=?,retiro_id=?,comprobante_folio=?,emitido_por=?,emitido_en=UTC_TIMESTAMP(3),fecha_retiro=?
		WHERE orden_id=? AND comprobante_folio IS NULL`, planta, idRetiro, folioRetiro, p.ID, e.FechaRetiro, orden)); err != nil {
		return err
	}
	detalle, _ := json.Marshal(map[string]any{"cim": e.CIM, "fechaPago": e.FechaPago, "monto": e.Monto, "fechaRetiro": e.FechaRetiro, "timbrado": true,
		"patente": patente, "conductor": conductor})
	if err = auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", "registrar_cim", string(detalle)); err != nil {
		return err
	}
	return encolarAvisoTramite(ctx, tx, orden, avisoAutorizado, "")
}

// camionRetiro valida el camión y el conductor que el cliente indica al MOP para retirar.
func camionRetiro(patente, conductor string) (string, string, error) {
	normalizada, ok := normalizarPatente(patente)
	if !ok {
		return "", "", conflicto("Escribe la patente del camión con 5 o 6 letras y números, por ejemplo BBBB12 o AB1234")
	}
	conductor = strings.ToUpper(strings.Join(strings.Fields(conductor), " "))
	if !nombrePersonaValido(conductor, 120) {
		return "", "", conflicto("Escribe el nombre y apellido del conductor que irá a retirar")
	}
	return normalizada, conductor, nil
}

type entradaFechaRetiro struct {
	FechaRetiro string `json:"fechaRetiro"`
	Motivo      string `json:"motivo"`
	// Patente y Conductor son opcionales: si llegan, reemplazan el camión autorizado.
	Patente   string `json:"patente"`
	Conductor string `json:"conductor"`
}

func (s *Servidor) reprogramarRetiroTramite(w http.ResponseWriter, r *http.Request) {
	var e entradaFechaRetiro
	if !leerJSON(w, r, &e) {
		return
	}
	e.Motivo = strings.TrimSpace(e.Motivo)
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	err = reprogramarRetiro(ctx, tx, perfilActual(r), r.PathValue("folio"), e)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	s.obtenerTramiteMunicipal(w, r)
}

// reprogramarRetiro da una nueva fecha cuando el cliente no alcanzó a retirar o la planta
// falló (condición III del memo). Abre un nuevo plazo de 21 días desde hoy.
func reprogramarRetiro(ctx context.Context, tx *sql.Tx, p perfil, folio string, e entradaFechaRetiro) error {
	if p.ID <= 0 {
		return conflicto("Ingresa con una cuenta individual del MOP")
	}
	var orden, planta int64
	var modalidad, estadoRetiro, fechaActual string
	var pagado bool
	err := tx.QueryRowContext(ctx, `SELECT o.id,t.planta_id,t.modalidad,re.estado,t.pago_id IS NOT NULL,
		COALESCE((SELECT DATE_FORMAT(q.fecha_retiro,'%Y-%m-%d') FROM control_retiros_aridos q WHERE q.orden_id=o.id),'')
		FROM ordenes_pago_aridos o JOIN tramites_municipales_aridos t ON t.orden_id=o.id
		JOIN retiros_aridos re ON re.orden_id=o.id WHERE o.folio=? FOR UPDATE OF o,t`, folio).Scan(&orden, &planta, &modalidad, &estadoRetiro, &pagado, &fechaActual)
	if err != nil {
		return err
	}
	if err = accesoPlanta(ctx, tx, p, planta); err != nil {
		return err
	}
	if modalidad != modalidadMemoCIM || !pagado || estadoRetiro != "autorizado" {
		return conflicto("Solo se reprograma un memo con CIM registrado y material por retirar")
	}
	if !textoTramiteValido(e.Motivo, 255) {
		return conflicto("Escribe el motivo del cambio")
	}
	detalle := map[string]string{"fechaRetiro": e.FechaRetiro, "motivo": e.Motivo}
	cambiaCamion := strings.TrimSpace(e.Patente) != "" || strings.TrimSpace(e.Conductor) != ""
	if cambiaCamion {
		patente, conductor, err := camionRetiro(e.Patente, e.Conductor)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET patente_retiro=?,conductor_retiro=? WHERE orden_id=?`, patente, conductor, orden); err != nil {
			return err
		}
		detalle["patente"], detalle["conductor"] = patente, conductor
	}
	// Si la fecha no cambia, solo se cambia el camión o el conductor y el plazo sigue igual.
	if cambiaCamion && e.FechaRetiro == fechaActual {
		texto, _ := json.Marshal(detalle)
		return auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", "cambiar_camion_retiro", string(texto))
	}
	hoy, err := diaRapaNui(ahoraTramite())
	if err != nil {
		return err
	}
	vence, hasta, err := plazoRapaNui(hoy, diasPlazoRetiro)
	if err != nil {
		return err
	}
	if !fechaValida(e.FechaRetiro) || e.FechaRetiro < hoy || e.FechaRetiro > vence {
		return conflicto("Elige una fecha de retiro entre hoy y el " + fechaLegible(vence))
	}
	if _, err = tx.ExecContext(ctx, `UPDATE tramites_municipales_aridos SET retiro_vence_en=?,retiro_vence_hasta=? WHERE orden_id=?`, vence, hasta, orden); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE control_retiros_aridos SET fecha_retiro=? WHERE orden_id=?`, e.FechaRetiro, orden); err != nil {
		return err
	}
	texto, _ := json.Marshal(detalle)
	if err = auditarAccionFlujo(ctx, tx, p.ID, orden, "tramite_municipal", "reprogramar_retiro", string(texto)); err != nil {
		return err
	}
	return encolarAvisoTramite(ctx, tx, orden, avisoAutorizado, "reprogramado-"+e.FechaRetiro)
}

// liberarReservasTramite devuelve al disponible lo que el trámite tenía apartado y no se cargó.
func liberarReservasTramite(ctx context.Context, tx *sql.Tx, p perfil, retiro, planta int64, motivo string) error {
	rows, err := tx.QueryContext(ctx, `SELECT material_id,cantidad_m3 FROM reservas_aridos WHERE retiro_id=? AND planta_id=? AND liberado_m3=0 AND entregado_m3=0 ORDER BY material_id FOR UPDATE`, retiro, planta)
	if err != nil {
		return err
	}
	var lineas []lineaFlujo
	for rows.Next() {
		var l lineaFlujo
		if err = rows.Scan(&l.Material, &l.Cantidad); err != nil {
			rows.Close()
			return err
		}
		lineas = append(lineas, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(lineas) == 0 {
		return conflicto("La reserva ya no está disponible para anular")
	}
	for _, l := range lineas {
		if err = cambioRequerido(tx.ExecContext(ctx, `UPDATE inventario_aridos SET reservado_m3=reservado_m3-? WHERE planta_id=? AND material_id=? AND reservado_m3>=?`, m3(l.Cantidad), planta, l.Material, m3(l.Cantidad))); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE reservas_aridos SET liberado_m3=cantidad_m3 WHERE retiro_id=? AND planta_id=? AND material_id=?`, retiro, planta, l.Material); err != nil {
			return err
		}
		if err = movimientoFlujo(ctx, tx, p, planta, l.Material, retiro, nil, "liberacion", motivo, "", 0, -l.Cantidad); err != nil {
			return err
		}
	}
	return nil
}

// reactivarReservaMemo vuelve a apartar el material de un memo vencido cuyo CIM se pagó a tiempo.
func reactivarReservaMemo(ctx context.Context, tx *sql.Tx, p perfil, orden, retiro, planta int64, memo string) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.material_id,m.nombre,a.cantidad_m3 FROM reservas_aridos a JOIN materiales m ON m.id=a.material_id
		WHERE a.retiro_id=? AND a.planta_id=? AND a.entregado_m3=0 AND a.liberado_m3=a.cantidad_m3 ORDER BY a.material_id FOR UPDATE OF a`, retiro, planta)
	if err != nil {
		return err
	}
	type linea struct {
		material int64
		nombre   string
		cantidad float64
	}
	var lineas []linea
	for rows.Next() {
		var l linea
		if err = rows.Scan(&l.material, &l.nombre, &l.cantidad); err != nil {
			rows.Close()
			return err
		}
		lineas = append(lineas, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(lineas) == 0 {
		return conflicto("Este memo no tiene material para volver a reservar")
	}
	for _, l := range lineas {
		res, err := tx.ExecContext(ctx, `UPDATE inventario_aridos SET reservado_m3=reservado_m3+?
			WHERE planta_id=? AND material_id=? AND fisico_m3-reservado_m3>=?`, m3(l.cantidad), planta, l.material, m3(l.cantidad))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return conflicto("El memo venció y ya no quedan " + cantidadCompra(l.cantidad) + " m³ de " + l.nombre + " disponibles. Coordina una nueva fecha antes de registrar el CIM")
		}
		if _, err = tx.ExecContext(ctx, `UPDATE reservas_aridos SET liberado_m3=0 WHERE retiro_id=? AND planta_id=? AND material_id=?`, retiro, planta, l.material); err != nil {
			return err
		}
		if err = movimientoFlujo(ctx, tx, p, planta, l.material, retiro, nil, "reserva", "CIM pagado dentro de la vigencia del memo "+memo, "", 0, l.cantidad); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE retiros_aridos SET estado='pendiente_visacion',motivo_revocacion=NULL WHERE id=?`, retiro); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE ordenes_pago_aridos SET estado='emitida' WHERE id=?`, orden)
	return err
}

// liberarMemosVencidos libera la reserva de los memos que pasaron su vigencia sin CIM.
func (s *Servidor) liberarMemosVencidos(ctx context.Context) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.id FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id
		JOIN retiros_aridos re ON re.orden_id=o.id
		WHERE t.modalidad='memo_cim' AND t.pago_id IS NULL AND t.anulado_en IS NULL AND o.estado='emitida'
			AND re.estado='pendiente_visacion' AND t.memo_vence_hasta<=UTC_TIMESTAMP(3) ORDER BY o.id LIMIT 200`)
	if err != nil {
		return 0, err
	}
	var ordenes []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ordenes = append(ordenes, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	liberados := 0
	for _, orden := range ordenes {
		ok, err := s.liberarMemoVencido(ctx, orden)
		if err != nil {
			return liberados, err
		}
		if ok {
			liberados++
		}
	}
	return liberados, nil
}

func (s *Servidor) liberarMemoVencido(ctx context.Context, orden int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var retiro, planta, creador, numero, anio int64
	err = tx.QueryRowContext(ctx, `SELECT re.id,t.planta_id,t.creado_por,t.numero_memo,t.anio_memo
		FROM ordenes_pago_aridos o JOIN tramites_municipales_aridos t ON t.orden_id=o.id JOIN retiros_aridos re ON re.orden_id=o.id
		WHERE o.id=? AND t.modalidad='memo_cim' AND t.pago_id IS NULL AND t.anulado_en IS NULL AND o.estado='emitida'
			AND re.estado='pendiente_visacion' AND t.memo_vence_hasta<=UTC_TIMESTAMP(3) FOR UPDATE OF o,t,re`, orden).
		Scan(&retiro, &planta, &creador, &numero, &anio)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	motivo := "Memo N° " + numeroMemoTexto(numero, anio) + " vencido sin CIM"
	p := perfil{ID: creador}
	if err = liberarReservasTramite(ctx, tx, p, retiro, planta, motivo); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE retiros_aridos SET estado='revocado',motivo_revocacion=? WHERE id=?`, motivo, retiro); err != nil {
		return false, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE ordenes_pago_aridos SET estado='vencida' WHERE id=?`, orden); err != nil {
		return false, err
	}
	if err = auditarAccionFlujo(ctx, tx, creador, orden, "tramite_municipal", "memo_vencido", nil); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// IniciarVencimientoMemos revisa cada 15 minutos los memos vencidos para liberar su material.
func (s *Servidor) IniciarVencimientoMemos(ctx context.Context) {
	go func() {
		intervalo := time.NewTicker(15 * time.Minute)
		defer intervalo.Stop()
		for {
			if n, err := s.liberarMemosVencidos(ctx); err != nil && ctx.Err() == nil && !tablaMySQLNoExiste(err) && !columnaMySQLNoExiste(err) {
				s.logger.Warn("no se pudieron liberar los memos vencidos", "error", err.Error())
			} else if n > 0 {
				s.logger.Info("memos vencidos liberados", "cantidad", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-intervalo.C:
			}
		}
	}()
}

func columnaMySQLNoExiste(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1054
}
