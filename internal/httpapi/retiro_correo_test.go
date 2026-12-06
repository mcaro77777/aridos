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
	"slices"
	"strings"
	"testing"
	"time"
)

func TestConstanciaMunicipalCorreo(t *testing.T) {
	recibo := reciboPagoCompra{folio: "MOP-01", montoCLP: 1200, presencial: true,
		caja: &pagoCajaTramite{giro: "G-11", comprobante: "C&12", fecha: "03/12/2026"}}
	texto, pagina := cuerpoCorreoCompra(recibo, "https://aridos.example.test/retiro/token", "codigo")
	for _, dato := range []string{"Constancia de pago municipal", "Pago en Caja el 03/12/2026", "Giro municipal G-11", "$1.200", "comprobante de Caja en el MOP"} {
		if !strings.Contains(texto, dato) || !strings.Contains(pagina, dato) {
			t.Errorf("falta %q en la constancia de Caja", dato)
		}
	}
	if !strings.Contains(texto, "C&12") || !strings.Contains(pagina, "C&amp;12") {
		t.Fatal("el folio de Caja debe aparecer en ambos formatos")
	}
}

func TestCorreoDeCajaEnlazaAlSeguimientoPublico(t *testing.T) {
	recibo := reciboPagoCompra{folio: "MOP-02", montoCLP: 5000, presencial: true, seguimiento: "https://aridos.example.test/seguimiento/MOP-02-abcdefghijklmnop",
		caja: &pagoCajaTramite{giro: "G-12", comprobante: "C-13", fecha: "03/12/2026"}}
	texto, pagina := cuerpoCorreoCompra(recibo, "https://aridos.example.test/retiro/token", "codigo")
	for _, dato := range []string{"Ver en qué va mi trámite", recibo.seguimiento, "Qué llevar al MOP", "🪪 Tu cédula", "🧾 El comprobante de Caja"} {
		if !strings.Contains(texto, dato) || !strings.Contains(pagina, dato) {
			t.Errorf("falta %q en el correo de Caja", dato)
		}
	}
	if strings.Contains(texto, "/retiro/token") {
		t.Error("el vecino no debe recibir el enlace de la ficha interna, que pide iniciar sesión")
	}
}

func TestCorreoDeCompraDePrueba(t *testing.T) {
	t.Setenv("GMAIL_USER", "remitente@example.test")
	t.Setenv("GMAIL_PASSWORD", "abcd efgh ijkl mnop")
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "operaciones@example.test, qa@example.test")
	c, err := cargarCorreoCompra()
	if err != nil || c.smtp.clave != "abcdefghijklmnop" || c.smtp.host != "smtp.gmail.com" || len(c.destinatarios) != 2 {
		t.Fatalf("Configuración de correo de prueba inválida: %v", err)
	}
	const enlace = "https://aridos.example.test/retiro/token-de-prueba"
	recibo := reciboPagoCompra{folio: "AR-TEST-01", montoCLP: 23253, pagadoEn: time.Date(2026, 6, 1, 16, 30, 0, 0, time.UTC), simulado: true,
		materiales: []materialRetiroQR{{Material: "Árido <de prueba>", Cantidad: 2.5, PrecioUnitarioClp: 9301, TotalClp: 23253}}}
	contenido, destinos, err := c.mensaje(recibo, enlace, "cliente@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(destinos, c.destinatarios) {
		t.Fatalf("destinatarios de prueba incorrectos: %v", destinos)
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
	formato, parametros, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || formato != "multipart/mixed" {
		t.Fatalf("mensaje con adjunto inválido: %s, %v", formato, err)
	}
	mixto := multipart.NewReader(msg.Body, parametros["boundary"])
	principal, err := mixto.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	formato, parametros, err = mime.ParseMediaType(principal.Header.Get("Content-Type"))
	if err != nil || formato != "multipart/related" {
		t.Fatalf("mensaje con QR embebido inválido: %s, %v", formato, err)
	}
	partes := multipart.NewReader(principal, parametros["boundary"])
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
		if err != nil || !strings.HasPrefix(parte.Header.Get("Content-Type"), formato) || !strings.Contains(string(texto), enlace) ||
			!strings.Contains(string(texto), "$23.253") || !strings.Contains(string(texto), "2,5 m³") {
			t.Fatalf("Parte %s inválida: %v", formato, err)
		}
		pagina = string(texto)
	}
	if strings.Contains(pagina, "<de prueba>") || !strings.Contains(pagina, "&lt;de prueba&gt;") {
		t.Fatal("el nombre del material debe escaparse en HTML")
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
	adjunto, err := mixto.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	disposicion, opciones, err := mime.ParseMediaType(adjunto.Header.Get("Content-Disposition"))
	if err != nil || disposicion != "attachment" || opciones["filename"] != "comprobante-pago-AR-TEST-01.pdf" {
		t.Fatalf("adjunto incorrecto %s: %v", disposicion, err)
	}
	pdf, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, adjunto))
	if err != nil || adjunto.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("comprobante PDF inválido: %v", err)
	}
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "QA@example.test,qa@example.test")
	if _, err := cargarCorreoCompra(); err == nil {
		t.Fatal("Los destinatarios de prueba deben ser distintos")
	}
}

func TestCorreoDeCompraProduccionUsaDestinatariosDeCompra(t *testing.T) {
	t.Setenv("ARIDOS_REGISTRO_PUBLICO", "0")
	t.Setenv("ARIDOS_SMTP_HOST", "smtp.example.test")
	t.Setenv("ARIDOS_SMTP_PUERTO", "587")
	t.Setenv("ARIDOS_SMTP_TLS", "starttls")
	t.Setenv("ARIDOS_SMTP_USUARIO", "remitente@example.test")
	t.Setenv("ARIDOS_SMTP_REMITENTE", "remitente@example.test")
	t.Setenv("ARIDOS_SMTP_CLAVE", "ejemplo")
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "falso1@example.test,falso2@example.test")
	t.Setenv("ARIDOS_CORREOS_COPIA", "operaciones@example.test,CLIENTE@example.test,Operaciones@example.test")
	c, err := cargarCorreoCompraProduccion()
	if err != nil {
		t.Fatal(err)
	}
	c.copias, err = cargarCopiasCompra()
	if err != nil {
		t.Fatal(err)
	}
	recibo := reciboPagoCompra{folio: "AR-01", montoCLP: 6700, pagadoEn: time.Now()}
	contenido, destinos, err := c.mensaje(recibo, "https://aridos.example.test/retiro/token", "cliente@example.test")
	if err != nil || !slices.Equal(destinos, []string{"cliente@example.test", "operaciones@example.test"}) {
		t.Fatalf("destinatarios incorrectos: %v, %v", destinos, err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(contenido))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Header.Get("To") != "cliente@example.test" || msg.Header.Get("Cc") != "operaciones@example.test" || strings.Contains(string(contenido), "[PRUEBA]") {
		t.Fatalf("encabezados del correo de producción incorrectos: %v", msg.Header)
	}
}

func TestCorreoDeCompraConTarjetaSimuladaEnBaseCompartida(t *testing.T) {
	t.Setenv("GMAIL_USER", "remitente@example.test")
	t.Setenv("GMAIL_PASSWORD", "abcd efgh ijkl mnop")
	t.Setenv("ARIDOS_CORREOS_PRUEBA", "aislado1@example.test,aislado2@example.test")
	t.Setenv("ARIDOS_CORREOS_COPIA", "mop@example.test,operaciones@example.test")
	c, err := cargarCorreoCompraCompartida()
	if err != nil || !c.simulado || c.smtp.host != "smtp.gmail.com" || len(c.destinatarios) != 0 {
		t.Fatalf("Configuración compartida de correo inválida: %v", err)
	}
	c.copias, err = cargarCopiasCompra()
	if err != nil {
		t.Fatal(err)
	}
	r := reciboPagoCompra{folio: "AR-COMPARTIDA", montoCLP: 1000, pagadoEn: time.Now(), simulado: true}
	const enlace = "https://aridos.example.test/retiro/token"
	for _, prueba := range []struct {
		comprador string
		copias    []string
	}{
		{"comprador@example.test", []string{"mop@example.test", "operaciones@example.test"}},
		{"operaciones@example.test", []string{"mop@example.test"}},
	} {
		contenido, destinos, err := c.mensaje(r, enlace, prueba.comprador)
		if err != nil || !slices.Equal(destinos, append([]string{prueba.comprador}, prueba.copias...)) {
			t.Fatalf("No se usaron el comprador y las copias esperadas: %v, %v", destinos, err)
		}
		msg, err := mail.ReadMessage(bytes.NewReader(contenido))
		if err != nil {
			t.Fatal(err)
		}
		para, err := msg.Header.AddressList("To")
		if err != nil || len(para) != 1 || para[0].Address != prueba.comprador {
			t.Fatalf("El comprobante debe llegar al comprador autenticado: %v", err)
		}
		cc, err := msg.Header.AddressList("Cc")
		if err != nil || len(cc) != len(prueba.copias) {
			t.Fatalf("Copias incorrectas: %v", err)
		}
		for i, copia := range cc {
			if copia.Address != prueba.copias[i] {
				t.Fatalf("Copia inesperada: %s", copia.Address)
			}
		}
	}
}
