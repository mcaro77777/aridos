package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"math"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Tipos de aviso al vecino. Cada uno le dice qué pasó y qué le toca hacer ahora.
const (
	avisoRegistrado = "registrado"
	avisoGirado     = "girado"
	avisoAutorizado = "autorizado"
	avisoEntrega    = "entrega"
	avisoAnulado    = "anulado"
	// avisoRecordatorio se envía una sola vez cada vez que un trámite se detiene.
	avisoRecordatorio = "recordatorio"
)

// diasRecordatorioTramite es cuántos días sin movimiento esperan antes de recordar al vecino.
// Plazo provisional: falta confirmarlo con el MOP. Los trámites detenidos desde antes del
// plazo de revisión del MOP (diasAlertaTramite) no reciben recordatorio para no escribir a casos viejos.
const diasRecordatorioTramite = 7

// encolarRecordatoriosTramite deja un recordatorio para cada trámite detenido. La referencia es
// la fecha del último movimiento: si el trámite avanza y vuelve a detenerse, se recuerda otra vez.
func (s *Servidor) encolarRecordatoriosTramite(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO avisos_tramite_aridos(orden_id,tipo,referencia,siguiente_intento_en)
		SELECT o.id,?,DATE_FORMAT(`+ultimaActividadTramiteSQL+`,'%Y%m%d%H%i%s'),UTC_TIMESTAMP(3)`+desdeTramiteMunicipalSQL+`
		WHERE t.correo<>'' AND (`+estadoTramiteMunicipalSQL+`) IN `+etapasEnEsperaSQL+`
		AND `+diasSinMovimientoSQL+` BETWEEN ? AND ?
		ON DUPLICATE KEY UPDATE orden_id=avisos_tramite_aridos.orden_id`, avisoRecordatorio, diasRecordatorioTramite, diasAlertaTramite-1)
	return err
}

// encolarAvisoTramite deja un aviso pendiente si el trámite tiene correo.
// Si la migración de avisos no está aplicada, el trámite sigue sin enviar el aviso.
func encolarAvisoTramite(ctx context.Context, tx *sql.Tx, orden int64, tipo, referencia string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO avisos_tramite_aridos(orden_id,tipo,referencia,siguiente_intento_en)
		SELECT t.orden_id,?,?,UTC_TIMESTAMP(3) FROM tramites_municipales_aridos t WHERE t.orden_id=? AND t.correo<>''
		ON DUPLICATE KEY UPDATE orden_id=avisos_tramite_aridos.orden_id`, tipo, referencia, orden)
	if tablaMySQLNoExiste(err) {
		return nil
	}
	return err
}

// encolarAvisoEntrega avisa al vecino cuando la planta registra una carga de su trámite.
func encolarAvisoEntrega(ctx context.Context, tx *sql.Tx, retiro, viaje int64) error {
	var orden int64
	err := tx.QueryRowContext(ctx, `SELECT re.orden_id FROM retiros_aridos re
		JOIN tramites_municipales_aridos t ON t.orden_id=re.orden_id WHERE re.id=?`, retiro).Scan(&orden)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return encolarAvisoTramite(ctx, tx, orden, avisoEntrega, strconv.FormatInt(viaje, 10))
}

func (s *Servidor) iniciarColaAvisosTramite(ctx context.Context, config correoCompraConfig, err error) {
	if err == nil {
		_, err = s.enlacePublico("seguimiento")
	}
	if err != nil {
		s.logger.Warn("los avisos de trámites quedan pendientes", "configuracion", err.Error())
		return
	}
	go func() {
		intervalo := time.NewTicker(5 * time.Second)
		defer intervalo.Stop()
		var ultimoRecordatorio time.Time
		for {
			if time.Since(ultimoRecordatorio) >= time.Hour {
				ultimoRecordatorio = time.Now()
				if err := s.encolarRecordatoriosTramite(ctx); err != nil && ctx.Err() == nil && !tablaMySQLNoExiste(err) {
					s.logger.Warn("no se pudieron preparar los recordatorios de trámites", "error", err.Error())
				}
			}
			for i := 0; i < 8 && ctx.Err() == nil; i++ {
				procesado, err := s.procesarSiguienteAvisoTramite(ctx, config, config.smtp.enviarMensaje)
				if err != nil && ctx.Err() == nil && !tablaMySQLNoExiste(err) {
					s.logger.Warn("no se pudo procesar la cola de avisos de trámites", "error", err.Error())
				}
				if !procesado || err != nil {
					break
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-intervalo.C:
			}
		}
	}()
}

func (s *Servidor) procesarSiguienteAvisoTramite(ctx context.Context, config correoCompraConfig, enviar func(context.Context, []string, []byte) error) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, orden int64
	var tipo string
	var intento int
	err = tx.QueryRowContext(ctx, `SELECT id,orden_id,tipo,intentos FROM avisos_tramite_aridos
		WHERE enviado_en IS NULL AND siguiente_intento_en<=UTC_TIMESTAMP(3) AND intentos<10
		ORDER BY siguiente_intento_en,id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &orden, &tipo, &intento)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	intento++
	if _, err = tx.ExecContext(ctx, `UPDATE avisos_tramite_aridos SET intentos=?,
		siguiente_intento_en=DATE_ADD(UTC_TIMESTAMP(3),INTERVAL 2 MINUTE) WHERE id=?`, intento, id); err != nil {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	reintentar := func(causa string, err error) (bool, error) {
		segundos := 15 << min(intento-1, 8)
		_, actualizacion := s.db.ExecContext(ctx, `UPDATE avisos_tramite_aridos SET ultimo_error=?,
			siguiente_intento_en=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(3)) WHERE id=? AND intentos=?`, causa, segundos, id, intento)
		return true, errors.Join(err, actualizacion)
	}
	t, err := s.leerTramiteAviso(ctx, orden)
	if err != nil {
		return reintentar("Lectura del trámite", err)
	}
	enlace, err := s.enlaceSeguimiento(t.Folio)
	if err != nil {
		return reintentar("Enlace de seguimiento", err)
	}
	para := config.destinatarios
	if len(para) == 0 {
		if !correoValido(t.Correo) {
			_, err = s.db.ExecContext(ctx, `UPDATE avisos_tramite_aridos SET ultimo_error='Sin correo válido' WHERE id=?`, id)
			return true, err
		}
		para = []string{t.Correo}
	}
	asunto, texto, pagina := cuerpoAvisoTramite(t, tipo, enlace)
	if config.simulado {
		asunto = "[PRUEBA] " + asunto
	}
	mensaje, err := mensajeAvisoTramite(config.smtp.remitente, para, asunto, texto, pagina, fmt.Sprintf("aviso-%d", id))
	if err != nil {
		return reintentar("Preparación del aviso", err)
	}
	if err = enviar(ctx, para, mensaje); err != nil {
		return reintentar("Error de entrega SMTP", err)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE avisos_tramite_aridos SET enviado_en=UTC_TIMESTAMP(3),ultimo_error=NULL WHERE id=? AND intentos=?`, id, intento)
	return true, err
}

func (s *Servidor) leerTramiteAviso(ctx context.Context, orden int64) (tramiteMunicipal, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return tramiteMunicipal{}, err
	}
	defer tx.Rollback()
	filas, err := leerFilasMunicipales(ctx, tx, "o.id=?", []any{orden}, 0)
	if err != nil {
		return tramiteMunicipal{}, err
	}
	if len(filas) == 0 {
		return tramiteMunicipal{}, sql.ErrNoRows
	}
	return filas[0], tx.Commit()
}

// camionadas dice los m³ con una imagen fácil: cuántos camiones llenos son.
func camionadas(m3 float64) string {
	if m3 <= 0 {
		return ""
	}
	medios := math.Round(m3 / m3PorCamion * 2)
	if medios < 1 {
		return "menos de medio camión"
	}
	enteros, medio := int(medios)/2, int(medios)%2 == 1
	switch {
	case enteros == 0:
		return "medio camión"
	case enteros == 1 && !medio:
		return "1 camión"
	case enteros == 1:
		return "1 camión y medio"
	case medio:
		return fmt.Sprintf("%d camiones y medio", enteros)
	default:
		return fmt.Sprintf("%d camiones", enteros)
	}
}

// queHacerVecino es lo que le toca hacer al vecino, igual que en la página de seguimiento.
func queHacerVecino(t tramiteMunicipal) string {
	lugar := t.Planta
	if t.FechaRetiro != "" {
		lugar += " el " + fechaLegible(t.FechaRetiro)
	}
	switch t.Estado {
	case "memo_emitido":
		vence := ""
		if t.MemoVenceEn != "" {
			vence = " antes del " + fechaLegible(t.MemoVenceEn)
		}
		return "Paga " + pesosCompra(t.Total) + " en el banco" + vence + ". Lleva el comprobante y el memo a la Municipalidad para obtener el CIM, y vuelve con el CIM al MOP."
	case "memo_vencido":
		return "Tu memo venció. Si pagaste dentro del plazo, vuelve al MOP con el CIM; si no, pide un memo nuevo en el MOP."
	case "retiro_vencido":
		return "Pasó el plazo de 21 días para retirar. Acércate al MOP con tu CIM timbrado para que te den una nueva fecha."
	case "autorizado", "parcial":
		if t.Modalidad == modalidadMemoCIM {
			if t.Estado == "parcial" {
				return "Vuelve a " + t.Planta + " con tu cédula y el CIM timbrado para llevar lo que falta."
			}
			return "Ve a " + lugar + " con tu cédula y el CIM timbrado. Indica en la planta la patente del camión y el nombre del conductor."
		}
	}
	switch t.Estado {
	case "pendiente_giro":
		return "Ve a Atención municipal con el papel que te dio el MOP. Ahí te darán el giro, que es la orden para pagar."
	case "pendiente_pago":
		return "Ve a la Caja municipal y paga " + pesosCompra(t.Total) + ". Guarda el comprobante que te entregan."
	case "pendiente_visacion":
		return "Vuelve al MOP con tu cédula y el comprobante de Caja. Ahí te darán el comprobante de retiro timbrado."
	case "autorizado":
		return "Ve a " + t.Planta + " con tu cédula y el comprobante de retiro. Ahí cargan tu material."
	case "parcial":
		return "Vuelve a " + t.Planta + " con tu cédula y el comprobante de retiro para llevar lo que falta."
	}
	return ""
}

// queLlevar es la lista de cosas para el próximo paso, con un dibujito cada una.
func queLlevar(estado string, total int64) []string {
	switch estado {
	case "memo_emitido":
		return []string{"🪪 Tu cédula", "📄 El memo del MOP", "💵 " + pesosCompra(total) + " para pagar en el banco"}
	case "memo_cim_autorizado":
		return []string{"🪪 Tu cédula", "📄 El CIM timbrado por el MOP", "🚚 La patente del camión y el nombre del conductor"}
	}
	switch estado {
	case "pendiente_giro":
		return []string{"🪪 Tu cédula", "📄 La autorización del MOP"}
	case "pendiente_pago":
		return []string{"🪪 Tu cédula", "📄 El giro de Atención municipal", "💵 " + pesosCompra(total) + " para pagar"}
	case "pendiente_visacion":
		return []string{"🪪 Tu cédula", "🧾 El comprobante de Caja"}
	case "autorizado", "parcial":
		return []string{"🪪 Tu cédula", "📄 El comprobante de retiro timbrado", "🚚 Un camión para cargar"}
	}
	return nil
}

func listaMaterialesAviso(t tramiteMunicipal, pendiente bool) []string {
	var lineas []string
	for _, m := range t.Materiales {
		cantidad := m.Cantidad
		if pendiente {
			cantidad = math.Max(0, m.Cantidad-m.Entregado)
		}
		if cantidad <= 0 {
			continue
		}
		linea := fmt.Sprintf("%s: %s m³", strings.Join(strings.Fields(m.Nombre), " "), cantidadCompra(cantidad))
		if c := camionadas(cantidad); c != "" {
			linea += " (más o menos " + c + ")"
		}
		lineas = append(lineas, linea)
	}
	return lineas
}

// cuerpoAvisoTramite arma un aviso corto: qué pasó, qué hacer ahora y el enlace para ver el trámite.
func cuerpoAvisoTramite(t tramiteMunicipal, tipo, enlace string) (asunto, texto, pagina string) {
	nombre, _, _ := strings.Cut(strings.TrimSpace(t.Cliente), " ")
	total := pesosCompra(t.Total)
	var titulo, paso string
	var parrafos, lista []string
	var encuesta bool
	switch tipo {
	case avisoRegistrado:
		if t.Modalidad == modalidadMemoCIM {
			titulo, paso = "El MOP emitió tu memo N° "+t.Memo, "Paso 1 de 5 listo"
			lista = listaMaterialesAviso(t, false)
			parrafos = []string{
				"El MOP revisó que hay material y lo dejó guardado para ti hasta el " + fechaLegible(t.MemoVenceEn) + ".",
				"Ahora te toca: pagar " + total + " en el banco y llevar el comprobante con el memo a la Municipalidad para obtener el CIM.",
				"Después vuelve al MOP con el CIM para que te den la fecha de retiro.",
			}
			break
		}
		titulo, paso = "Tu solicitud de áridos quedó registrada", "Paso 1 de 5 listo"
		lista = listaMaterialesAviso(t, false)
		parrafos = []string{
			"El MOP revisó que hay material y lo dejó guardado para ti.",
			"Ahora te toca: ir a Atención municipal para que te den el giro. El giro es la orden de pago.",
			"Vas a pagar " + total + " en la Caja municipal.",
		}
	case avisoGirado:
		titulo, paso = "Ya tienes tu giro para pagar", "Paso 2 de 5 listo"
		parrafos = []string{
			"Atención municipal registró tu giro N° " + t.Giro + ".",
			"Ahora te toca: pagar " + total + " en la Caja municipal y guardar el comprobante.",
			"Después vuelve al MOP con tu cédula y el comprobante de Caja.",
		}
	case avisoAutorizado:
		titulo, paso = "¡Ya puedes retirar tu material!", "Paso 4 de 5 listo"
		lista = listaMaterialesAviso(t, true)
		lugar := t.Planta
		if t.Ubicacion != "" {
			lugar += " (" + t.Ubicacion + ")"
		}
		parrafos = []string{
			"El MOP revisó tu pago y te entregó el comprobante de retiro timbrado.",
			"Ahora te toca: ir a " + lugar + " con tu cédula y ese comprobante.",
		}
		if t.Modalidad == modalidadMemoCIM {
			if t.FechaRetiro != "" {
				lugar += " el " + fechaLegible(t.FechaRetiro)
			}
			parrafos = []string{
				"El MOP registró tu CIM N° " + t.CIM + " y lo timbró.",
				"Ahora te toca: ir a " + lugar + " con tu cédula y el CIM timbrado.",
				"Tienes plazo para retirar hasta el " + fechaLegible(t.RetiroVenceEn) + ". En la planta te pedirán la patente del camión y el nombre del conductor.",
			}
		}
	case avisoEntrega:
		lista = listaMaterialesAviso(t, true)
		if len(lista) == 0 {
			titulo, paso = "Retiraste todo tu material", "Trámite terminado"
			parrafos = []string{"La planta registró la última carga. No queda material pendiente. ¡Gracias!"}
			encuesta = true
		} else {
			titulo, paso = "La planta registró una carga de tu material", "Paso 5 de 5 en curso"
			parrafos = []string{
				"Todavía te queda material por retirar.",
				"Ahora te toca: volver a " + t.Planta + " con tu cédula y el comprobante de retiro para llevar lo que falta.",
			}
			if t.Modalidad == modalidadMemoCIM {
				parrafos[1] = "Ahora te toca: volver a " + t.Planta + " con tu cédula y el CIM timbrado para llevar lo que falta."
			}
		}
	case avisoRecordatorio:
		titulo, paso = "¿Necesitas ayuda con tu trámite?", "Tu trámite está esperando"
		parrafos = []string{
			fmt.Sprintf("Tu trámite no avanza hace %d días. El material sigue guardado para ti.", t.DiasSinMovimiento),
			"Ahora te toca: " + strings.TrimSuffix(queHacerVecino(t), "."),
			"Si tienes dudas, acércate al MOP con el folio de tu trámite.",
		}
	case avisoAnulado:
		titulo, paso = "Tu trámite de áridos fue anulado", "Trámite anulado"
		parrafos = []string{"El MOP anuló este trámite. Motivo: " + t.MotivoAnulacion + ".", "No pagues este trámite. Si tienes dudas, acércate al MOP."}
	default:
		titulo, paso = "Novedades de tu trámite de áridos", ""
	}
	asunto = "Áridos · " + titulo + " · Folio " + t.Folio
	var tx, pg strings.Builder
	fmt.Fprintf(&tx, "Hola %s:\r\n\r\n%s\r\n%s · Folio %s\r\n\r\n", nombre, titulo, paso, t.Folio)
	fmt.Fprintf(&pg, `<html lang="es"><body style="font-family:Arial,sans-serif;color:#17171a;max-width:560px"><p>Hola %s:</p><h2 style="margin:.2em 0">%s</h2><p style="color:#555">%s · Folio %s</p>`,
		html.EscapeString(nombre), html.EscapeString(titulo), html.EscapeString(paso), html.EscapeString(t.Folio))
	for _, p := range parrafos {
		fmt.Fprintf(&tx, "%s\r\n", p)
		if strings.HasPrefix(p, "Ahora te toca:") {
			fmt.Fprintf(&pg, `<p style="background:#eeecff;padding:12px;border-radius:8px;font-size:1.1em"><strong>👉 %s</strong></p>`, html.EscapeString(p))
		} else {
			fmt.Fprintf(&pg, "<p>%s</p>", html.EscapeString(p))
		}
	}
	estadoLlevar := t.Estado
	if t.Modalidad == modalidadMemoCIM && (t.Estado == "autorizado" || t.Estado == "parcial") {
		estadoLlevar = "memo_cim_autorizado"
	}
	if llevar := queLlevar(estadoLlevar, t.Total); len(llevar) != 0 && tipo != avisoAnulado {
		fmt.Fprintf(&tx, "\r\nQué llevar:\r\n")
		pg.WriteString(`<p><strong>Qué llevar:</strong></p><ul style="list-style:none;padding-left:0;font-size:1.1em">`)
		for _, l := range llevar {
			fmt.Fprintf(&tx, "  %s\r\n", l)
			fmt.Fprintf(&pg, "<li>%s</li>", html.EscapeString(l))
		}
		pg.WriteString("</ul>")
	}
	if len(lista) != 0 {
		encabezado := "Material autorizado:"
		if tipo != avisoRegistrado {
			encabezado = "Material que te queda por retirar:"
		}
		fmt.Fprintf(&tx, "\r\n%s\r\n", encabezado)
		fmt.Fprintf(&pg, "<p><strong>%s</strong></p><ul>", encabezado)
		for _, l := range lista {
			fmt.Fprintf(&tx, "- %s\r\n", l)
			fmt.Fprintf(&pg, "<li>%s</li>", html.EscapeString(l))
		}
		pg.WriteString("</ul>")
	}
	if encuesta {
		fmt.Fprintf(&tx, "\r\n¿Cómo te fue? Cuéntanos con una carita:\r\n")
		pg.WriteString(`<p><strong>¿Cómo te fue?</strong> Toca una carita:</p><p style="font-size:2em">`)
		for nota, carita := range []string{"🙁", "😐", "😀"} {
			destino := enlace + "?nota=" + strconv.Itoa(nota+1)
			fmt.Fprintf(&tx, "%s %s\r\n", carita, destino)
			fmt.Fprintf(&pg, `<a href="%s" style="text-decoration:none;margin-right:.4em">%s</a>`, html.EscapeString(destino), carita)
		}
		pg.WriteString("</p>")
	}
	fmt.Fprintf(&tx, "\r\nVer en qué va tu trámite:\r\n%s\r\n", enlace)
	fmt.Fprintf(&pg, `<p><a href="%s" style="display:inline-block;background:#4b3fd6;color:#fff;padding:10px 16px;border-radius:8px;text-decoration:none">Ver en qué va mi trámite</a></p></body></html>`, html.EscapeString(enlace))
	return asunto, tx.String(), pg.String()
}

func mensajeAvisoTramite(remitente string, para []string, asunto, texto, pagina, id string) ([]byte, error) {
	var cuerpo bytes.Buffer
	alternativo := multipart.NewWriter(&cuerpo)
	for _, parte := range []struct{ formato, texto string }{{"text/plain", texto}, {"text/html", pagina}} {
		pieza, err := alternativo.CreatePart(textproto.MIMEHeader{
			"Content-Type": {parte.formato + "; charset=UTF-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		codificado := quotedprintable.NewWriter(pieza)
		if _, err = codificado.Write([]byte(parte.texto)); err != nil {
			return nil, err
		}
		if err = codificado.Close(); err != nil {
			return nil, err
		}
	}
	if err := alternativo.Close(); err != nil {
		return nil, err
	}
	_, dominio, _ := strings.Cut(remitente, "@")
	var mensaje bytes.Buffer
	fmt.Fprintf(&mensaje, "From: <%s>\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n",
		remitente, strings.Join(para, ",\r\n "), mime.QEncoding.Encode("UTF-8", asunto), time.Now().UTC().Format(time.RFC1123Z), id, dominio,
		mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternativo.Boundary()}))
	mensaje.Write(cuerpo.Bytes())
	return mensaje.Bytes(), nil
}
