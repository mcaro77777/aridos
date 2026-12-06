package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/textproto"
	"os"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

type correoCompraConfig struct {
	smtp          configRegistroSMTP
	simulado      bool
	destinatarios []string
	copias        []string
}

func destinatariosCompraSimulada() ([]string, error) {
	destinatarios := strings.Split(os.Getenv("ARIDOS_CORREOS_PRUEBA"), ",")
	for i, correo := range destinatarios {
		destinatarios[i] = strings.ToLower(strings.TrimSpace(correo))
	}
	if len(destinatarios) != 2 || destinatarios[0] == destinatarios[1] || !correoValido(destinatarios[0]) || !correoValido(destinatarios[1]) {
		return nil, errors.New("configura los dos destinatarios en ARIDOS_CORREOS_PRUEBA")
	}
	return destinatarios, nil
}

func cargarGmailCompra() (configRegistroSMTP, error) {
	usuario := strings.TrimSpace(os.Getenv("GMAIL_USER"))
	clave := strings.Join(strings.Fields(os.Getenv("GMAIL_PASSWORD")), "")
	if !correoValido(usuario) || clave == "" || strings.ContainsRune(clave, 0) {
		return configRegistroSMTP{}, errors.New("configura GMAIL_USER y GMAIL_PASSWORD")
	}
	return configRegistroSMTP{host: "smtp.gmail.com", puerto: "587", tlsModo: "starttls", usuario: usuario, clave: clave, remitente: usuario}, nil
}

func cargarCorreoCompra() (correoCompraConfig, error) {
	smtp, err := cargarGmailCompra()
	if err != nil {
		return correoCompraConfig{}, err
	}
	destinatarios, err := destinatariosCompraSimulada()
	if err != nil {
		return correoCompraConfig{}, err
	}
	return correoCompraConfig{
		smtp:          smtp,
		simulado:      true,
		destinatarios: destinatarios,
	}, nil
}

func cargarCorreoCompraCompartida() (correoCompraConfig, error) {
	smtp, err := cargarGmailCompra()
	if err != nil {
		return correoCompraConfig{}, err
	}
	return correoCompraConfig{smtp: smtp, simulado: true}, nil
}

func cargarCorreoCompraProduccion() (correoCompraConfig, error) {
	smtp, valida := cargarSMTP()
	if !valida {
		return correoCompraConfig{}, errors.New("configura el servidor de correo en ARIDOS_SMTP_*")
	}
	return correoCompraConfig{smtp: smtp}, nil
}

func cargarCopiasCompra() ([]string, error) {
	lista := strings.TrimSpace(os.Getenv("ARIDOS_CORREOS_COPIA"))
	if lista == "" {
		return []string{}, nil
	}
	correos, err := normalizarCorreosCopia(strings.Split(lista, ","))
	if err != nil {
		return nil, errors.New("revisa las direcciones en ARIDOS_CORREOS_COPIA")
	}
	return correos, nil
}

func (s *Servidor) enlaceRetiroQR(token string) (string, error) {
	return s.enlacePublico("retiro", token)
}

func (s *Servidor) imagenRetiroQR(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	if _, err := s.cargarFichaRetiroQR(r.Context(), token, perfilActual(r)); err != nil {
		s.errorFlujo(w, err)
		return
	}
	enlace, err := s.enlaceRetiroQR(token)
	if err != nil {
		escribirError(w, http.StatusServiceUnavailable, "qr_sin_url", err.Error(), nil)
		return
	}
	imagen, err := qrcode.Encode(enlace, qrcode.Medium, 320)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(imagen)
}

func (s *Servidor) encolarCorreoCompra(ctx context.Context, tx *sql.Tx, ordenID int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO correos_compra_aridos(orden_id,siguiente_intento_en)
		VALUES(?,UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE orden_id=orden_id`, ordenID)
	return err
}

// IniciarCorreosCompra entrega los comprobantes encolados después de confirmar el pago.
func (s *Servidor) IniciarCorreosCompra(ctx context.Context) {
	if s.modoPruebas {
		config, err := cargarCorreoCompra()
		s.iniciarColaCompra(ctx, config, err, true)
		s.iniciarColaAvisosTramite(ctx, config, err)
		return
	}
	config, err := cargarCorreoCompraProduccion()
	s.iniciarColaCompra(ctx, config, err, false)
	s.iniciarColaAvisosTramite(ctx, config, err)
	compartida, err := cargarCorreoCompraCompartida()
	if err == nil || s.usaPagoSimulado() {
		s.iniciarColaCompra(ctx, compartida, err, true)
	}
}

func (s *Servidor) iniciarColaCompra(ctx context.Context, config correoCompraConfig, err error, simulado bool) {
	if err == nil {
		_, err = s.enlaceRetiroQR("validacion")
	}
	if err != nil {
		s.logger.Warn("los correos de compra quedan pendientes", "pagoSimulado", simulado, "configuracion", err.Error())
		return
	}
	go func() {
		intervalo := time.NewTicker(3 * time.Second)
		defer intervalo.Stop()
		for {
			for i := 0; i < 8 && ctx.Err() == nil; i++ {
				procesado, err := s.procesarSiguienteCorreoCompra(ctx, config, config.smtp.enviarMensaje)
				if err != nil && ctx.Err() == nil {
					s.logger.Warn("no se pudo procesar la cola de correos de compra", "error", err.Error())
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

const avisoPagoNoVigente = "Pago sin vigencia"

func (s *Servidor) tomarCorreoCompra(ctx context.Context, simulado bool) (ordenID int64, intento int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT co.orden_id,co.intentos FROM correos_compra_aridos co
		JOIN control_retiros_aridos q ON q.orden_id=co.orden_id
		WHERE co.enviado_en IS NULL AND co.siguiente_intento_en<=UTC_TIMESTAMP(3) AND q.simulado=?
		AND (co.ultimo_error IS NULL OR co.ultimo_error<>?)
		ORDER BY co.siguiente_intento_en,co.orden_id LIMIT 1 FOR UPDATE SKIP LOCKED`, simulado, avisoPagoNoVigente).Scan(&ordenID, &intento)
	if err != nil {
		return 0, 0, err
	}
	intento++
	_, err = tx.ExecContext(ctx, `UPDATE correos_compra_aridos SET intentos=?,
		siguiente_intento_en=DATE_ADD(UTC_TIMESTAMP(3),INTERVAL 2 MINUTE) WHERE orden_id=?`, intento, ordenID)
	if err != nil {
		return 0, 0, err
	}
	return ordenID, intento, tx.Commit()
}

func (s *Servidor) procesarSiguienteCorreoCompra(ctx context.Context, config correoCompraConfig, enviar func(context.Context, []string, []byte) error) (bool, error) {
	ordenID, intento, err := s.tomarCorreoCompra(ctx, config.simulado)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	recibo, token, propietario, vigente, err := s.leerReciboCorreoCompra(ctx, ordenID, config.simulado)
	if err != nil {
		return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Lectura de la compra", err)
	}
	if !vigente {
		_, err = s.db.ExecContext(ctx, `UPDATE correos_compra_aridos SET ultimo_error=? WHERE orden_id=? AND intentos=?`, avisoPagoNoVigente, ordenID, intento)
		return true, err
	}
	enlace, err := s.enlaceRetiroQR(token)
	if err != nil {
		return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Enlace del comprobante", err)
	}
	if recibo.caja != nil {
		if recibo.seguimiento, err = s.enlaceSeguimiento(recibo.folio); err != nil {
			return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Enlace de seguimiento", err)
		}
	}
	if len(config.destinatarios) == 0 {
		config.copias, err = s.copiasActivasCorreoCompra(ctx)
		if err != nil {
			return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Configuración de copias", err)
		}
	}
	mensaje, destinatarios, err := config.mensaje(recibo, enlace, propietario)
	if err != nil {
		return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Preparación del comprobante", err)
	}
	if err = enviar(ctx, destinatarios, mensaje); err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE correos_compra_aridos SET enviado_en=UTC_TIMESTAMP(3),ultimo_error=NULL
			WHERE orden_id=? AND intentos=?`, ordenID, intento)
		return true, err
	}
	return true, s.reintentarCorreoCompra(ctx, ordenID, intento, "Error de entrega SMTP", err)
}

func (s *Servidor) leerReciboCorreoCompra(ctx context.Context, ordenID int64, simulado bool) (recibo reciboPagoCompra, token, propietario string, vigente bool, err error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return recibo, "", "", false, err
	}
	defer tx.Rollback()
	var estado string
	var cotizacion int64
	const selectRecibo = `SELECT o.folio,q.token,o.monto_clp,q.creado_en,q.simulado,o.cotizacion_id,`
	const joinsCompra = `
		LEFT JOIN compras_directas_aridos cd ON cd.orden_id=o.id
		LEFT JOIN usuarios comprador ON comprador.id=cd.usuario_id`
	const filtrosCompra = ` WHERE o.id=? AND q.simulado=?`
	leerCompra := func(correo, ventaPresencial, joinPresencial string) error {
		return tx.QueryRowContext(ctx, selectRecibo+correo+","+ventaPresencial+","+estadoRetiroQR+
			desdeRetiroQR+joinsCompra+joinPresencial+filtrosCompra, ordenID, simulado).
			Scan(&recibo.folio, &token, &recibo.montoCLP, &recibo.pagadoEn, &recibo.simulado, &cotizacion, &propietario, &recibo.presencial, &estado)
	}
	err = leerCompra("COALESCE(vp.correo,comprador.correo,'')", "vp.orden_id IS NOT NULL", " LEFT JOIN ventas_presenciales_aridos vp ON vp.orden_id=o.id")
	if tablaMySQLNoExiste(err) {
		err = leerCompra("COALESCE(comprador.correo,'')", "FALSE", "")
	}
	if err != nil {
		return recibo, "", "", false, err
	}
	vigente = estado != "revocado" && estado != "pago_no_vigente"
	if vigente {
		recibo.caja, err = leerPagoCajaTramite(ctx, tx, token)
		if err != nil {
			return recibo, "", "", false, err
		}
		if recibo.caja != nil {
			propietario, recibo.presencial = recibo.caja.correo, true
		}
		recibo.materiales, err = materialesDeRetiroQR(ctx, tx, cotizacion, sql.NullInt64{})
		if err != nil {
			return recibo, "", "", false, err
		}
	}
	return recibo, token, propietario, vigente, tx.Commit()
}

func (s *Servidor) reintentarCorreoCompra(ctx context.Context, ordenID int64, intento int, causa string, err error) error {
	// El identificador del mensaje se mantiene en todos los reintentos del mismo folio.
	segundos := 15 << min(intento-1, 5)
	_, actualizacion := s.db.ExecContext(ctx, `UPDATE correos_compra_aridos SET ultimo_error=?,
		siguiente_intento_en=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(3)) WHERE orden_id=? AND intentos=?`, causa, segundos, ordenID, intento)
	return errors.Join(err, actualizacion)
}

func (c correoCompraConfig) mensaje(recibo reciboPagoCompra, enlace, propietario string) ([]byte, []string, error) {
	para := c.destinatarios
	var copias []string
	if !recibo.simulado || len(para) == 0 {
		if !correoValido(propietario) {
			return nil, nil, errors.New("la compra no tiene un correo de cliente válido")
		}
		para = []string{propietario}
		for _, correo := range c.copias {
			if !strings.EqualFold(correo, propietario) {
				copias = append(copias, correo)
			}
		}
	}
	imagen, err := qrcode.Encode(enlace, qrcode.Medium, 320)
	if err != nil {
		return nil, nil, err
	}
	documento, err := recibo.pdf(enlace, imagen)
	if err != nil {
		return nil, nil, err
	}
	_, dominio, _ := strings.Cut(c.smtp.remitente, "@")
	hash := sha256.Sum256([]byte(enlace))
	idImagen := fmt.Sprintf("qr-retiro-%x@%s", hash[:12], dominio)
	var cuerpo bytes.Buffer
	mixto := multipart.NewWriter(&cuerpo)
	var principal bytes.Buffer
	relacionado := multipart.NewWriter(&principal)
	var alternativas bytes.Buffer
	alternativo := multipart.NewWriter(&alternativas)
	texto, pagina := cuerpoCorreoCompra(recibo, enlace, idImagen)
	for _, parte := range []struct{ formato, texto string }{{"text/plain", texto}, {"text/html", pagina}} {
		pieza, err := alternativo.CreatePart(textproto.MIMEHeader{
			"Content-Type": {parte.formato + "; charset=UTF-8"}, "Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, nil, err
		}
		codificado := quotedprintable.NewWriter(pieza)
		if _, err = codificado.Write([]byte(parte.texto)); err != nil {
			return nil, nil, err
		}
		if err = codificado.Close(); err != nil {
			return nil, nil, err
		}
	}
	if err = alternativo.Close(); err != nil {
		return nil, nil, err
	}
	parte, err := relacionado.CreatePart(textproto.MIMEHeader{"Content-Type": {
		mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternativo.Boundary()}),
	}})
	if err != nil {
		return nil, nil, err
	}
	if _, err = alternativas.WriteTo(parte); err != nil {
		return nil, nil, err
	}
	parteImagen, err := relacionado.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"image/png; name=qr-retiro.png"}, "Content-Transfer-Encoding": {"base64"},
		"Content-ID": {"<" + idImagen + ">"}, "Content-Disposition": {"inline; filename=qr-retiro.png"},
	})
	if err != nil {
		return nil, nil, err
	}
	if err = escribirBase64Correo(parteImagen, imagen); err != nil {
		return nil, nil, err
	}
	if err = relacionado.Close(); err != nil {
		return nil, nil, err
	}
	parte, err = mixto.CreatePart(textproto.MIMEHeader{"Content-Type": {
		mime.FormatMediaType("multipart/related", map[string]string{"boundary": relacionado.Boundary(), "type": "multipart/alternative"}),
	}})
	if err != nil {
		return nil, nil, err
	}
	if _, err = principal.WriteTo(parte); err != nil {
		return nil, nil, err
	}
	adjunto, err := mixto.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"application/pdf"}, "Content-Transfer-Encoding": {"base64"},
		"Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": recibo.nombreArchivo()})},
	})
	if err != nil {
		return nil, nil, err
	}
	if err = escribirBase64Correo(adjunto, documento); err != nil {
		return nil, nil, err
	}
	if err = mixto.Close(); err != nil {
		return nil, nil, err
	}
	var mensaje bytes.Buffer
	asunto := "Áridos · Pago confirmado " + recibo.folio
	if recibo.simulado {
		asunto = "[PRUEBA] Áridos · Pago simulado " + recibo.folio
	}
	fmt.Fprintf(&mensaje, "From: <%s>\r\nTo: %s\r\n", c.smtp.remitente, strings.Join(para, ",\r\n "))
	if len(copias) != 0 {
		fmt.Fprintf(&mensaje, "Cc: %s\r\n", strings.Join(copias, ",\r\n "))
	}
	fmt.Fprintf(&mensaje, "Subject: %s\r\nDate: %s\r\nMessage-ID: <%s>\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n",
		mime.QEncoding.Encode("UTF-8", asunto), time.Now().UTC().Format(time.RFC1123Z), idImagen,
		mime.FormatMediaType("multipart/mixed", map[string]string{"boundary": mixto.Boundary()}))
	mensaje.Write(cuerpo.Bytes())
	return mensaje.Bytes(), append(append([]string(nil), para...), copias...), nil
}

func escribirBase64Correo(w io.Writer, datos []byte) error {
	codificados := base64.StdEncoding.EncodeToString(datos)
	for i := 0; i < len(codificados); i += 76 {
		if _, err := fmt.Fprint(w, codificados[i:min(i+76, len(codificados))], "\r\n"); err != nil {
			return err
		}
	}
	return nil
}

func cuerpoCorreoCompra(r reciboPagoCompra, enlace, idImagen string) (string, string) {
	var texto, pagina strings.Builder
	titulo := r.titulo()
	siguiente := "Ve al MOP con tu cédula. Muestra el QR de este correo o del comprobante adjunto en PDF. Allí te entregarán el comprobante de retiro impreso y con timbre en relieve."
	textoEnlace := "Abrir ficha de la compra"
	if r.presencial {
		textoEnlace = "Abrir ficha de la compra para el personal del MOP"
	}
	fecha := fechaPagoRapaNui(r.pagadoEn)
	if r.caja != nil {
		fecha = "Pago en Caja el " + r.caja.fecha
		textoEnlace = "Abrir ficha del trámite"
	}
	fmt.Fprintf(&texto, "%s\r\n%s\r\nFolio %s · %s\r\n\r\n", titulo, r.estadoPago(), r.folio, fecha)
	fmt.Fprintf(&pagina, `<html lang="es"><body style="font-family:Arial,sans-serif;color:#17171a"><h2>%s</h2><p><strong>%s</strong><br>Folio %s · %s</p>`,
		titulo, r.estadoPago(), html.EscapeString(r.folio), fecha)
	if r.caja != nil {
		linea := "Giro municipal " + r.caja.giro + " · Comprobante de Caja " + r.caja.comprobante
		fmt.Fprintln(&texto, linea)
		fmt.Fprintf(&pagina, "<p>%s</p>", html.EscapeString(linea))
		siguiente = "Vas en el paso 4 de 5. Presenta tu cédula y el comprobante de Caja en el MOP para obtener el comprobante de retiro. Paso 5: lleva ese comprobante timbrado y tu cédula a la planta indicada."
	}
	if len(r.materiales) != 0 {
		pagina.WriteString(`<table cellpadding="6" cellspacing="0" style="border-collapse:collapse;text-align:left"><thead style="background:#eeecff"><tr><th scope="col">Material</th><th scope="col">Cantidad</th><th scope="col">Precio por m³</th><th scope="col">Subtotal</th></tr></thead><tbody>`)
	}
	for _, material := range r.materiales {
		nombre := strings.Join(strings.Fields(material.Material), " ")
		cantidad := cantidadCompra(material.Cantidad) + " m³"
		precio := pesosCompra(material.PrecioUnitarioClp)
		subtotal := pesosCompra(material.TotalClp)
		fmt.Fprintf(&texto, "%s: %s × %s = %s\r\n", nombre, cantidad, precio, subtotal)
		fmt.Fprintf(&pagina, "<tr><th scope=\"row\">%s</th><td>%s</td><td>%s</td><td>%s</td></tr>", html.EscapeString(nombre), cantidad, precio, subtotal)
	}
	if len(r.materiales) != 0 {
		pagina.WriteString("</tbody></table>")
	}
	total := pesosCompra(r.montoCLP)
	// En los trámites de Caja el vecino no tiene cuenta: el enlace abre la página pública de
	// seguimiento. El QR sigue siendo el de la ficha, porque es el que escanea el MOP.
	destino := enlace
	if r.seguimiento != "" {
		destino, textoEnlace = r.seguimiento, "Ver en qué va mi trámite"
	}
	fmt.Fprintf(&texto, "Total pagado %s CLP\r\n\r\n%s\r\n", total, siguiente)
	fmt.Fprintf(&pagina, `<p><strong>Total pagado %s CLP</strong></p><p>%s</p>`, total, siguiente)
	if r.caja != nil {
		llevar := queLlevar("pendiente_visacion", r.montoCLP)
		fmt.Fprintf(&texto, "Qué llevar al MOP:\r\n  %s\r\n", strings.Join(llevar, "\r\n  "))
		pagina.WriteString(`<p><strong>Qué llevar al MOP:</strong></p><ul style="list-style:none;padding-left:0;font-size:1.1em">`)
		for _, l := range llevar {
			fmt.Fprintf(&pagina, "<li>%s</li>", html.EscapeString(l))
		}
		pagina.WriteString("</ul>")
	}
	fmt.Fprintf(&texto, "%s\r\n%s\r\n", textoEnlace, destino)
	fmt.Fprintf(&pagina, `<p><a href="%s">%s</a></p><img src="cid:%s" width="240" height="240" alt="QR para presentar en el MOP"></body></html>`,
		html.EscapeString(destino), textoEnlace, idImagen)
	return texto.String(), pagina.String()
}
