package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"codeberg.org/go-pdf/fpdf"
	"github.com/skip2/go-qrcode"
)

type reciboPagoCompra struct {
	folio      string
	montoCLP   int64
	pagadoEn   time.Time
	simulado   bool
	presencial bool
	materiales []materialRetiroQR
	caja       *pagoCajaTramite
	// seguimiento es el enlace público para que el vecino vea en qué va su trámite.
	seguimiento string
}

type pagoCajaTramite struct {
	giro, comprobante, fecha, correo string
	// En el flujo memo + CIM no hay giro: el comprobante es el CIM de la Municipalidad.
	cim, memo, retiroVence string
	// Camión y conductor que el MOP autorizó al timbrar el CIM.
	patente, conductor string
}

func leerPagoCajaTramite(ctx context.Context, db consultaCompraDirecta, token string) (*pagoCajaTramite, error) {
	var caja pagoCajaTramite
	err := db.QueryRowContext(ctx, `SELECT COALESCE(t.giro,''),pg.referencia_caja,DATE_FORMAT(pg.pagado_en,'%d/%m/%Y'),COALESCE(t.correo,''),
		COALESCE(t.cim,''),COALESCE(CONCAT(t.numero_memo,'/',t.anio_memo),''),COALESCE(DATE_FORMAT(t.retiro_vence_en,'%Y-%m-%d'),''),
		COALESCE(t.patente_retiro,''),COALESCE(t.conductor_retiro,'')
		FROM tramites_municipales_aridos t JOIN pagos_aridos pg ON pg.id=t.pago_id
		JOIN control_retiros_aridos q ON q.orden_id=t.orden_id
		WHERE q.token=? AND pg.estado='confirmado'`, token).Scan(&caja.giro, &caja.comprobante, &caja.fecha, &caja.correo, &caja.cim, &caja.memo, &caja.retiroVence, &caja.patente, &caja.conductor)
	if errors.Is(err, sql.ErrNoRows) || tablaMySQLNoExiste(err) {
		return nil, nil
	}
	return &caja, err
}

// descripcion nombra los documentos municipales del pago: memo y CIM, o giro y Caja.
func (c *pagoCajaTramite) descripcion() string {
	if c.cim != "" {
		return "Memorándum N° " + c.memo + " · CIM " + c.cim
	}
	return "Giro municipal " + c.giro + " · Comprobante de Caja " + c.comprobante
}

func (r reciboPagoCompra) titulo() string {
	if r.caja != nil {
		return "Constancia de pago municipal"
	}
	return "Comprobante de pago"
}

func (r reciboPagoCompra) nombreArchivo() string {
	return "comprobante-pago-" + r.folio + ".pdf"
}

func (r reciboPagoCompra) estadoPago() string {
	if r.simulado {
		return "Pago simulado aprobado · Prueba"
	}
	return "Pago confirmado"
}

func fechaPagoRapaNui(fecha time.Time) string {
	if lugar, err := time.LoadLocation("Pacific/Easter"); err == nil {
		return fecha.In(lugar).Format("02/01/2006 a las 15:04 (Rapa Nui)")
	}
	return fecha.UTC().Format("02/01/2006 a las 15:04 UTC")
}

func pesosCompra(monto int64) string {
	digitos := strconv.FormatInt(monto, 10)
	var agrupado strings.Builder
	agrupado.WriteByte('$')
	for i := range len(digitos) {
		if i != 0 && (len(digitos)-i)%3 == 0 {
			agrupado.WriteByte('.')
		}
		agrupado.WriteByte(digitos[i])
	}
	return agrupado.String()
}

func cantidadCompra(cantidad float64) string {
	decimal := strconv.FormatFloat(cantidad, 'f', 3, 64)
	return strings.Replace(strings.TrimRight(strings.TrimRight(decimal, "0"), "."), ".", ",", 1)
}

func (s *Servidor) comprobantePagoRetiroQR(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	ficha, err := s.cargarFichaRetiroQR(r.Context(), token, perfilActual(r))
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if ficha.Estado == "revocado" || ficha.Estado == "pago_no_vigente" {
		s.errorFlujo(w, conflicto("El comprobante de esta compra ya no está vigente"))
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
	recibo := reciboPagoCompra{folio: ficha.Folio, montoCLP: ficha.MontoClp, pagadoEn: ficha.PagadoEn,
		simulado: ficha.Simulado, materiales: ficha.Materiales, caja: ficha.caja}
	if recibo.caja != nil {
		if recibo.seguimiento, err = s.enlaceSeguimiento(recibo.folio); err != nil {
			escribirError(w, http.StatusServiceUnavailable, "qr_sin_url", err.Error(), nil)
			return
		}
	}
	documento, err := recibo.pdf(enlace, imagen)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": recibo.nombreArchivo()}))
	_, _ = w.Write(documento)
}

func (r reciboPagoCompra) pdf(enlace string, qr []byte) ([]byte, error) {
	const margen = 18.0
	const ancho = 174.0
	const limitePagina = 276.0
	const altoQR = 34.0

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(margen, 18, margen)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(r.titulo()+" "+r.folio, true)
	pdf.SetAuthor("Control de Áridos", true)
	pdf.AliasNbPages("")
	traducir := pdf.UnicodeTranslatorFromDescriptor("")
	pdf.SetHeaderFunc(func() {
		pdf.SetTextColor(64, 54, 208)
		pdf.SetFont("Helvetica", "B", 12)
		pdf.CellFormat(ancho, 8, traducir("Control de Áridos"), "", 1, "L", false, 0, "")
		pdf.SetDrawColor(228, 227, 232)
		pdf.Line(margen, 28, margen+ancho, 28)
		pdf.SetY(34)
	})
	pdf.SetFooterFunc(func() {
		pdf.SetY(-16)
		pdf.SetTextColor(98, 98, 105)
		pdf.SetFont("Helvetica", "", 9)
		pdf.CellFormat(ancho, 5, traducir(fmt.Sprintf("Folio %s  ·  Página %d de {nb}", r.folio, pdf.PageNo())), "", 0, "L", false, 0, "")
	})
	pdf.AddPage()
	pdf.SetTextColor(23, 23, 26)
	pdf.SetFont("Helvetica", "B", 23)
	pdf.CellFormat(ancho, 11, traducir(r.titulo()), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "B", 11)
	pdf.SetTextColor(23, 113, 79)
	if r.simulado {
		pdf.SetTextColor(135, 84, 23)
	}
	pdf.CellFormat(ancho, 7, traducir(r.estadoPago()), "", 1, "L", false, 0, "")
	pdf.SetTextColor(62, 62, 70)
	pdf.SetFont("Helvetica", "", 11)
	pdf.CellFormat(ancho, 7, traducir("Folio "+r.folio), "", 1, "L", false, 0, "")
	if r.caja != nil {
		pdf.MultiCell(ancho, 6, traducir(r.caja.descripcion()+" · Fecha "+r.caja.fecha), "", "L", false)
	} else {
		pdf.CellFormat(ancho, 6, traducir(fechaPagoRapaNui(r.pagadoEn)), "", 1, "L", false, 0, "")
	}
	pdf.Ln(7)

	anchos := []float64{69, 27, 38, 40}
	dibujarCabecera := func() {
		pdf.SetTextColor(23, 23, 26)
		pdf.SetFillColor(238, 236, 255)
		pdf.SetFont("Helvetica", "B", 10)
		for i, titulo := range []string{"Material", "Cantidad", "Precio por m³", "Subtotal"} {
			alineado := "R"
			if i == 0 {
				alineado = "L"
			}
			pdf.CellFormat(anchos[i], 9, traducir(titulo), "", 0, alineado, true, 0, "")
		}
		pdf.Ln(9)
	}
	if len(r.materiales) > 0 {
		dibujarCabecera()
	}
	for i, material := range r.materiales {
		pdf.SetFont("Helvetica", "", 11)
		nombre := traducir(strings.Join(strings.Fields(material.Material), " "))
		lineas := pdf.SplitLines([]byte(nombre), anchos[0])
		alto := max(10, float64(len(lineas))*5+4)
		if pdf.GetY()+alto > limitePagina {
			pdf.AddPage()
			dibujarCabecera()
			pdf.SetFont("Helvetica", "", 11)
		}
		y := pdf.GetY()
		if i%2 == 0 {
			pdf.SetFillColor(247, 247, 249)
			pdf.Rect(margen, y, ancho, alto, "F")
		}
		pdf.SetTextColor(23, 23, 26)
		pdf.SetXY(margen, y+(alto-float64(len(lineas))*5)/2)
		pdf.MultiCell(anchos[0], 5, nombre, "", "L", false)
		pdf.SetXY(margen+anchos[0], y)
		for j, valor := range []string{cantidadCompra(material.Cantidad) + " m³", pesosCompra(material.PrecioUnitarioClp), pesosCompra(material.TotalClp)} {
			pdf.CellFormat(anchos[j+1], alto, traducir(valor), "", 0, "R", false, 0, "")
		}
		pdf.SetXY(margen, y+alto)
	}
	if pdf.GetY()+73 > limitePagina {
		pdf.AddPage()
	}
	pdf.Ln(4)
	pdf.SetTextColor(23, 23, 26)
	pdf.SetFillColor(230, 248, 241)
	pdf.SetFont("Helvetica", "B", 14)
	pdf.CellFormat(ancho, 12, traducir("Total pagado  "+pesosCompra(r.montoCLP)+" CLP"), "", 1, "R", true, 0, "")
	pdf.Ln(10)

	pos := pdf.GetY()
	opciones := fpdf.ImageOptions{ImageType: "PNG"}
	pdf.RegisterImageOptionsReader("qr-retiro", opciones, bytes.NewReader(qr))
	pdf.ImageOptions("qr-retiro", margen, pos, altoQR, altoQR, false, opciones, 0, enlace)
	const separacionQR = altoQR + 10
	pdf.SetXY(margen+separacionQR, pos+1)
	pdf.SetFont("Helvetica", "B", 12)
	pdf.CellFormat(ancho-separacionQR, 7, traducir("Presenta este QR en el MOP"), "", 1, "L", false, 0, "")
	pdf.SetX(margen + separacionQR)
	pdf.SetFont("Helvetica", "", 11)
	indicacion := "Lleva tu cédula de identidad. Allí te entregarán el comprobante de retiro impreso y con timbre en relieve."
	if r.caja != nil {
		indicacion = "Paso 4 de 5: lleva tu cédula y el comprobante oficial de Caja al MOP. Paso 5: presenta en la planta el comprobante de retiro timbrado que te entregará el MOP."
	}
	pdf.MultiCell(ancho-separacionQR, 5.6, traducir(indicacion), "", "L", false)
	pdf.SetX(margen + separacionQR)
	pdf.SetTextColor(64, 54, 208)
	pdf.SetFont("Helvetica", "BU", 11)
	textoEnlace, destino := "Abrir ficha de la compra", enlace
	if r.seguimiento != "" {
		textoEnlace, destino = "Ver en qué va mi trámite", r.seguimiento
	}
	pdf.CellFormat(ancho-separacionQR, 7, traducir(textoEnlace), "", 0, "L", false, 0, destino)
	var salida bytes.Buffer
	err := pdf.Output(&salida)
	return salida.Bytes(), err
}
