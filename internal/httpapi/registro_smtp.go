package httpapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"
)

type configRegistroSMTP struct {
	host      string
	puerto    string
	usuario   string
	clave     string
	remitente string
	tlsModo   string
}

func cargarRegistroSMTP() (configRegistroSMTP, bool) {
	config, valida := cargarSMTP()
	return config, valida && os.Getenv("ARIDOS_REGISTRO_PUBLICO") == "1"
}

func cargarSMTP() (configRegistroSMTP, bool) {
	c := configRegistroSMTP{
		host:      strings.TrimSpace(os.Getenv("ARIDOS_SMTP_HOST")),
		puerto:    strings.TrimSpace(os.Getenv("ARIDOS_SMTP_PUERTO")),
		usuario:   strings.TrimSpace(os.Getenv("ARIDOS_SMTP_USUARIO")),
		clave:     os.Getenv("ARIDOS_SMTP_CLAVE"),
		remitente: strings.TrimSpace(os.Getenv("ARIDOS_SMTP_REMITENTE")),
		tlsModo:   strings.ToLower(strings.TrimSpace(os.Getenv("ARIDOS_SMTP_TLS"))),
	}
	if c.puerto == "" {
		c.puerto = "587"
	}
	if c.tlsModo == "" {
		c.tlsModo = "starttls"
		if c.puerto == "465" {
			c.tlsModo = "implicito"
		}
	}
	p, err := strconv.Atoi(c.puerto)
	return c, err == nil && p > 0 && p <= 65535 &&
		(c.tlsModo == "starttls" || c.tlsModo == "implicito") &&
		c.host != "" && !strings.ContainsAny(c.host, ":/\\ \t\r\n") &&
		c.usuario != "" && !strings.ContainsAny(c.usuario, "\x00\r\n") &&
		c.clave != "" && !strings.ContainsAny(c.clave, "\x00\r\n") &&
		!strings.ContainsAny(c.remitente, "\x00\r\n") && correoValido(c.remitente)
}

func (c configRegistroSMTP) enviar(ctx context.Context, correo, enlace string) error {
	mensaje, err := c.mensaje(correo, enlace)
	if err != nil {
		return errors.New("formato de correo")
	}
	return c.enviarMensaje(ctx, []string{correo}, mensaje)
}

func (c configRegistroSMTP) enviarMensaje(ctx context.Context, destinatarios []string, mensaje []byte) error {
	ctx, cancelar := context.WithTimeout(ctx, 12*time.Second)
	defer cancelar()

	var d net.Dialer
	direccion := net.JoinHostPort(c.host, c.puerto)
	tlsConfig := &tls.Config{ServerName: c.host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	var err error
	if c.tlsModo == "implicito" {
		dTLS := tls.Dialer{NetDialer: &d, Config: tlsConfig}
		conn, err = dTLS.DialContext(ctx, "tcp", direccion)
	} else {
		conn, err = d.DialContext(ctx, "tcp", direccion)
	}
	if err != nil {
		return errors.New("conexión SMTP")
	}
	defer conn.Close()
	if limite, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(limite); err != nil {
			return errors.New("límite de conexión SMTP")
		}
	}

	cliente, err := smtp.NewClient(conn, c.host)
	if err != nil {
		return errors.New("inicio SMTP")
	}
	defer cliente.Close()
	if c.tlsModo == "starttls" {
		if ok, _ := cliente.Extension("STARTTLS"); !ok {
			return errors.New("servidor sin STARTTLS")
		}
		if err := cliente.StartTLS(tlsConfig); err != nil {
			return errors.New("negociación STARTTLS")
		}
	}
	if _, ok := cliente.TLSConnectionState(); !ok {
		return errors.New("sesión SMTP sin TLS")
	}
	if err := cliente.Auth(smtp.PlainAuth("", c.usuario, c.clave, c.host)); err != nil {
		return errors.New("autenticación SMTP")
	}
	if err := cliente.Mail(c.remitente); err != nil {
		return errors.New("remitente SMTP")
	}
	for _, correo := range destinatarios {
		if err := cliente.Rcpt(correo); err != nil {
			return errors.New("destinatario SMTP")
		}
	}
	writer, err := cliente.Data()
	if err != nil {
		return errors.New("inicio de envío SMTP")
	}
	if _, err := writer.Write(mensaje); err != nil {
		return errors.New("envío SMTP")
	}
	if err := writer.Close(); err != nil {
		return errors.New("confirmación de envío SMTP")
	}
	// El servidor ya aceptó el correo. No reintentar si solo falla QUIT.
	_ = cliente.Quit()
	return nil
}

func (c configRegistroSMTP) mensaje(correo, enlace string) ([]byte, error) {
	var mensaje bytes.Buffer
	asunto := mime.QEncoding.Encode("UTF-8", "Activa tu cuenta en Control de Áridos")
	fmt.Fprintf(&mensaje, "From: <%s>\r\nTo: <%s>\r\nSubject: %s\r\nDate: %s\r\n",
		c.remitente, correo, asunto, time.Now().UTC().Format(time.RFC1123Z))
	mensaje.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	body := quotedprintable.NewWriter(&mensaje)
	_, err := fmt.Fprintf(body,
		"Abre este enlace para definir tu contraseña y activar tu cuenta en Control de Áridos.\r\n\r\n%s\r\n\r\nEl enlace vence en 30 minutos y se puede usar una sola vez. Si no solicitaste la cuenta, ignora este correo.\r\n",
		enlace)
	if err != nil {
		return nil, err
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	return mensaje.Bytes(), nil
}
