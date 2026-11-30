package httpapi

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestCorreoDeCompraDePrueba(t *testing.T) {
	t.Setenv("GMAIL_USER", "remitente@example.test")
	t.Setenv("GMAIL_PASSWORD", "abcd efgh ijkl mnop")
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "operaciones@example.test, qa@example.test")
	c, err := cargarCorreoCompra()
	if err != nil || c.smtp.clave != "abcdefghijklmnop" || c.smtp.host != "smtp.gmail.com" || len(c.destinatarios) != 2 {
		t.Fatalf("Configuración de correo de prueba inválida: %v", err)
	}
	const enlace = "https://aridos.example.test/retiro/token-de-prueba"
	contenido, err := c.mensaje("AR-TEST-01", enlace)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(contenido))
	if err != nil {
		t.Fatal(err)
	}
	lista, err := msg.Header.AddressList("To")
	if err != nil || len(lista) != 2 || lista[0].Address != c.destinatarios[0] || lista[1].Address != c.destinatarios[1] {
		t.Fatal("El correo no usa exclusivamente las dos direcciones de prueba")
	}
	asunto, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || !strings.Contains(asunto, "[PRUEBA]") || !strings.Contains(asunto, "AR-TEST-01") {
		t.Fatalf("Asunto de prueba inválido: %q (%v)", asunto, err)
	}
	_, parametros, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	partes := multipart.NewReader(msg.Body, parametros["boundary"])
	cuerpo, err := partes.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	_, parametros, err = mime.ParseMediaType(cuerpo.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	alternativas := multipart.NewReader(cuerpo, parametros["boundary"])
	var pagina string
	for _, formato := range []string{"text/plain", "text/html"} {
		parte, err := alternativas.NextRawPart()
		if err != nil {
			t.Fatal(err)
		}
		texto, err := io.ReadAll(quotedprintable.NewReader(parte))
		if err != nil || !strings.HasPrefix(parte.Header.Get("Content-Type"), formato) || !strings.Contains(string(texto), enlace) {
			t.Fatalf("Parte %s inválida: %v", formato, err)
		}
		pagina = string(texto)
	}
	qr, err := partes.NextRawPart()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Trim(qr.Header.Get("Content-ID"), "<>")
	if id == "" || !strings.Contains(pagina, `src="cid:`+id+`"`) {
		t.Fatal("El HTML no apunta a la imagen QR embebida")
	}
	imagen, err := png.Decode(base64.NewDecoder(base64.StdEncoding, qr))
	if err != nil || imagen.Bounds().Dx() < 240 || imagen.Bounds().Dy() != imagen.Bounds().Dx() {
		t.Fatalf("PNG inválido: %v", err)
	}
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "QA@example.test,qa@example.test")
	if _, err := cargarCorreoCompra(); err == nil {
		t.Fatal("Los destinatarios de prueba deben ser distintos")
	}
}
