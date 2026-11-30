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
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

type correoCompraConfig struct {
	smtp          configRegistroSMTP
	destinatarios []string
}

func cargarCorreoCompra() (correoCompraConfig, error) {
	usuario := strings.TrimSpace(os.Getenv("GMAIL_USER"))
	clave := strings.Join(strings.Fields(os.Getenv("GMAIL_PASSWORD")), "")
	if !correoValido(usuario) || clave == "" || strings.ContainsRune(clave, 0) {
		return correoCompraConfig{}, errors.New("configura GMAIL_USER y GMAIL_PASSWORD")
	}
	destinatarios := strings.Split(os.Getenv("ARIDOS_CORREOS_PRUEBA"), ",")
	for i, correo := range destinatarios {
		destinatarios[i] = strings.ToLower(strings.TrimSpace(correo))
	}
	if len(destinatarios) != 2 || destinatarios[0] == destinatarios[1] || !correoValido(destinatarios[0]) || !correoValido(destinatarios[1]) {
		return correoCompraConfig{}, errors.New("configura los dos destinatarios en ARIDOS_CORREOS_PRUEBA")
	}
	return correoCompraConfig{
		smtp:          configRegistroSMTP{host: "smtp.gmail.com", puerto: "587", tlsModo: "starttls", usuario: usuario, clave: clave, remitente: usuario},
		destinatarios: destinatarios,
	}, nil
}

func (s *Servidor) enlaceRetiroQR(token string) (string, error) {
	base, err := url.Parse(s.origenPermitido)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return "", errors.New("configura APP_BASE_URL con el dominio de la aplicación")
	}
	local := base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1" || base.Hostname() == "::1"
	if base.Scheme != "https" && !(base.Scheme == "http" && local && !s.cookieSegura) {
		return "", errors.New("configura APP_BASE_URL con HTTPS")
	}
	return base.JoinPath("retiro", token).String(), nil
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

// IniciarCorreosCompra entrega la cola de pruebas después del commit del pago.
func (s *Servidor) IniciarCorreosCompra(ctx context.Context) {
	if !s.modoPruebas {
		return
	}
	config, err := cargarCorreoCompra()
	if err == nil {
		_, err = s.enlaceRetiroQR("validacion")
	}
	if err != nil {
		s.logger.Warn("los correos de compra de prueba quedan pendientes", "configuracion", err.Error())
		return
	}
	go func() {
		intervalo := time.NewTicker(3 * time.Second)
		defer intervalo.Stop()
		for {
			for i := 0; i < 8 && ctx.Err() == nil; i++ {
				procesado, err := s.procesarSiguienteCorreoCompra(ctx, config, config.smtp.enviarMensaje)
				if err != nil && ctx.Err() == nil {
					s.logger.Warn("no se pudo procesar la cola de correos de prueba", "error", err.Error())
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

func (s *Servidor) tomarCorreoCompra(ctx context.Context) (ordenID int64, intento int, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT orden_id,intentos FROM correos_compra_aridos
		WHERE enviado_en IS NULL AND siguiente_intento_en<=UTC_TIMESTAMP(3)
		ORDER BY siguiente_intento_en,orden_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&ordenID, &intento)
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
	ordenID, intento, err := s.tomarCorreoCompra(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var folio, token string
	err = s.db.QueryRowContext(ctx, `SELECT o.folio,c.token FROM control_retiros_aridos c
		JOIN ordenes_pago_aridos o ON o.id=c.orden_id WHERE c.orden_id=? AND c.simulado=1`, ordenID).Scan(&folio, &token)
	if err != nil {
		return true, err
	}
	enlace, err := s.enlaceRetiroQR(token)
	if err != nil {
		return true, err
	}
	mensaje, err := config.mensaje(folio, enlace)
	if err != nil {
		return true, err
	}
	if err = enviar(ctx, config.destinatarios, mensaje); err == nil {
		_, err = s.db.ExecContext(ctx, `UPDATE correos_compra_aridos SET enviado_en=UTC_TIMESTAMP(3),ultimo_error=NULL
			WHERE orden_id=? AND intentos=?`, ordenID, intento)
		return true, err
	}
	// El identificador del mensaje se mantiene en todos los reintentos del mismo folio.
	segundos := 15 << min(intento-1, 5)
	_, actualizacion := s.db.ExecContext(ctx, `UPDATE correos_compra_aridos SET ultimo_error='Error de entrega SMTP',
		siguiente_intento_en=TIMESTAMPADD(SECOND,?,UTC_TIMESTAMP(3)) WHERE orden_id=? AND intentos=?`, segundos, ordenID, intento)
	return true, errors.Join(err, actualizacion)
}

func (c correoCompraConfig) mensaje(folio, enlace string) ([]byte, error) {
	imagen, err := qrcode.Encode(enlace, qrcode.Medium, 320)
	if err != nil {
		return nil, err
	}
	var cuerpo, alternativas bytes.Buffer
	relacionado := multipart.NewWriter(&cuerpo)
	alternativo := multipart.NewWriter(&alternativas)
	_, dominio, _ := strings.Cut(c.smtp.remitente, "@")
	hash := sha256.Sum256([]byte(enlace))
	idImagen := fmt.Sprintf("qr-retiro-%x@%s", hash[:12], dominio)
	texto := fmt.Sprintf("Pago con tarjeta simulado aprobado para la orden %s.\r\nPresenta este correo y tu cédula en el MOP.\r\nAbre la ficha de la compra de prueba en %s\r\n", folio, enlace)
	pagina := fmt.Sprintf(`<html lang="es"><body><h2>Pago simulado aprobado</h2><p>Orden de prueba <strong>%s</strong></p><p>Presenta este correo y tu cédula en el MOP.</p><p><a href="%s">Abrir ficha de la compra</a></p><img src="cid:%s" width="240" height="240" alt="QR de la orden de prueba"></body></html>`, html.EscapeString(folio), html.EscapeString(enlace), idImagen)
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
	if err = alternativo.Close(); err != nil {
		return nil, err
	}
	parte, err := relacionado.CreatePart(textproto.MIMEHeader{"Content-Type": {
		mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternativo.Boundary()}),
	}})
	if err != nil {
		return nil, err
	}
	if _, err = alternativas.WriteTo(parte); err != nil {
		return nil, err
	}
	parteImagen, err := relacionado.CreatePart(textproto.MIMEHeader{
		"Content-Type": {"image/png; name=qr-retiro.png"}, "Content-Transfer-Encoding": {"base64"},
		"Content-ID": {"<" + idImagen + ">"}, "Content-Disposition": {"inline; filename=qr-retiro.png"},
	})
	if err != nil {
		return nil, err
	}
	qr64 := base64.StdEncoding.EncodeToString(imagen)
	for i := 0; i < len(qr64); i += 76 {
		if _, err = fmt.Fprint(parteImagen, qr64[i:min(i+76, len(qr64))], "\r\n"); err != nil {
			return nil, err
		}
	}
	if err = relacionado.Close(); err != nil {
		return nil, err
	}
	var mensaje bytes.Buffer
	asunto := mime.QEncoding.Encode("UTF-8", "[PRUEBA] Áridos · Pago simulado "+folio)
	formato := mime.FormatMediaType("multipart/related", map[string]string{"boundary": relacionado.Boundary(), "type": "multipart/alternative"})
	fmt.Fprintf(&mensaje, "From: <%s>\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s>\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n",
		c.smtp.remitente, strings.Join(c.destinatarios, ", "), asunto, time.Now().UTC().Format(time.RFC1123Z), idImagen, formato)
	mensaje.Write(cuerpo.Bytes())
	return mensaje.Bytes(), nil
}
