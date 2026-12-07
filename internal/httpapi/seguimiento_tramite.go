package httpapi

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/skip2/go-qrcode"
)

// m3PorCamion traduce los m³ a camionadas para que el vecino se haga una idea.
// Valor provisional: falta confirmar con el MOP la capacidad del camión habitual.
const m3PorCamion = 7.0

// La página de seguimiento es pública y de solo lectura. No muestra RUT, nombre,
// correo ni celular: solo el estado, los pasos y el material.
type materialSeguimiento struct {
	Material   string  `json:"material"`
	CantidadM3 float64 `json:"cantidadM3"`
	Entregado  float64 `json:"entregadoM3"`
}

type seguimientoTramite struct {
	Folio       string    `json:"folio"`
	Estado      string    `json:"estado"`
	CreadoEn    time.Time `json:"creadoEn"`
	Total       int64     `json:"total"`
	Giro        string    `json:"giro"`
	FechaPago   string    `json:"fechaPago"`
	Planta      string    `json:"planta"`
	Ubicacion   string    `json:"ubicacion"`
	FechaRetiro string    `json:"fechaRetiro"`
	// Flujo memo + CIM: número del memo, su vencimiento, el CIM y el plazo para retirar.
	Modalidad     string                `json:"modalidad"`
	Memo          string                `json:"memo,omitempty"`
	MemoVenceEn   string                `json:"memoVenceEn,omitempty"`
	CIM           string                `json:"cim,omitempty"`
	RetiroVenceEn string                `json:"retiroVenceEn,omitempty"`
	M3PorCamion   float64               `json:"m3PorCamion"`
	Materiales    []materialSeguimiento `json:"materiales"`
	// PuedeOpinar indica que el trámite terminó y se puede responder con una carita.
	PuedeOpinar bool `json:"puedeOpinar"`
	Encuesta    int  `json:"encuesta"`
}

func (s *Servidor) registrarRutasSeguimiento(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/seguimiento/{clave}", s.obtenerSeguimientoTramite)
	mux.HandleFunc("GET /api/seguimiento/{clave}/qr", s.imagenSeguimientoTramite)
	mux.HandleFunc("POST /api/seguimiento/{clave}/encuesta", s.responderEncuestaTramite)
	mux.HandleFunc("GET /api/afiche/qr", s.imagenAfiche)
}

// claveSeguimiento es el folio con una firma corta de 16 caracteres. Quien no tenga
// el papel o el correo no puede adivinarla, y no sirve para retirar material.
// No lleva puntos para que la página no se confunda con un archivo.
func (s *Servidor) claveSeguimiento(folio string) string {
	return folio + "-" + s.sesiones.FirmaPublica("seguimiento", folio)
}

func (s *Servidor) folioDeClave(clave string) (string, bool) {
	const largoFirma = 16
	if len(clave) < largoFirma+2 || len(clave) > 64+1+largoFirma || clave[len(clave)-largoFirma-1] != '-' {
		return "", false
	}
	folio, firma := clave[:len(clave)-largoFirma-1], clave[len(clave)-largoFirma:]
	esperada := s.sesiones.FirmaPublica("seguimiento", folio)
	return folio, subtle.ConstantTimeCompare([]byte(firma), []byte(esperada)) == 1
}

// enlacePublico arma una dirección de la aplicación a partir de APP_BASE_URL.
func (s *Servidor) enlacePublico(partes ...string) (string, error) {
	base, err := url.Parse(s.origenPermitido)
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return "", errors.New("configura APP_BASE_URL con el dominio de la aplicación")
	}
	local := base.Hostname() == "localhost" || base.Hostname() == "127.0.0.1" || base.Hostname() == "::1"
	if base.Scheme != "https" && !(base.Scheme == "http" && local && !s.cookieSegura) {
		return "", errors.New("configura APP_BASE_URL con HTTPS")
	}
	return base.JoinPath(partes...).String(), nil
}

func (s *Servidor) enlaceSeguimiento(folio string) (string, error) {
	return s.enlacePublico("seguimiento", s.claveSeguimiento(folio))
}

func (s *Servidor) obtenerSeguimientoTramite(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	folio, ok := s.folioDeClave(r.PathValue("clave"))
	if !ok {
		escribirError(w, http.StatusNotFound, "seguimiento_no_encontrado", "No encontramos este trámite. Revisa que el enlace esté completo o pregunta en el MOP.", nil)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	filas, err := leerFilasMunicipales(ctx, tx, "o.folio=?", []any{folio}, 0)
	if err != nil {
		s.errorTramite(w, err)
		return
	}
	if len(filas) == 0 {
		escribirError(w, http.StatusNotFound, "seguimiento_no_encontrado", "No encontramos este trámite. Revisa que el enlace esté completo o pregunta en el MOP.", nil)
		return
	}
	t := filas[0]
	datos := seguimientoTramite{
		Folio: t.Folio, Estado: t.Estado, CreadoEn: t.CreadoEn, Total: t.Total, Giro: t.Giro, FechaPago: t.FechaPago,
		Planta: t.Planta, M3PorCamion: m3PorCamion, Materiales: []materialSeguimiento{},
		Modalidad: t.Modalidad, Memo: t.Memo, MemoVenceEn: t.MemoVenceEn, CIM: t.CIM, RetiroVenceEn: t.RetiroVenceEn,
	}
	var ubicacion, fechaRetiro sql.NullString
	if err = tx.QueryRowContext(ctx, `SELECT pl.ubicacion,
		(SELECT DATE_FORMAT(q.fecha_retiro,'%Y-%m-%d') FROM control_retiros_aridos q WHERE q.orden_id=? AND q.retiro_id IS NOT NULL)
		FROM plantas pl WHERE pl.id=?`, t.orden, t.PlantaID).Scan(&ubicacion, &fechaRetiro); err != nil && !columnaFechaRetiroFalta(err) {
		s.errorFlujo(w, err)
		return
	}
	datos.Ubicacion = strings.TrimSpace(ubicacion.String)
	datos.FechaRetiro = fechaRetiro.String
	for _, m := range t.Materiales {
		datos.Materiales = append(datos.Materiales, materialSeguimiento{Material: m.Nombre, CantidadM3: m.Cantidad, Entregado: m.Entregado})
	}
	if t.Estado == "entregado" {
		var nota sql.NullInt64
		err = tx.QueryRowContext(ctx, "SELECT nota FROM encuestas_tramite_aridos WHERE orden_id=?", t.orden).Scan(&nota)
		switch {
		case err == nil || errors.Is(err, sql.ErrNoRows):
			datos.PuedeOpinar, datos.Encuesta = true, int(nota.Int64)
		case !tablaMySQLNoExiste(err):
			s.errorFlujo(w, err)
			return
		}
	}
	if err = tx.Commit(); err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, http.StatusOK, datos)
}

func (s *Servidor) imagenSeguimientoTramite(w http.ResponseWriter, r *http.Request) {
	folio, ok := s.folioDeClave(r.PathValue("clave"))
	if !ok {
		escribirError(w, http.StatusNotFound, "seguimiento_no_encontrado", "No encontramos este trámite", nil)
		return
	}
	enlace, err := s.enlaceSeguimiento(folio)
	if err != nil {
		escribirError(w, http.StatusServiceUnavailable, "qr_sin_url", err.Error(), nil)
		return
	}
	imagen, err := qrcode.Encode(enlace, qrcode.Medium, 320)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(imagen)
}

// responderEncuestaTramite guarda la carita del vecino. Se puede cambiar de opinión: vale la última.
func (s *Servidor) responderEncuestaTramite(w http.ResponseWriter, r *http.Request) {
	folio, ok := s.folioDeClave(r.PathValue("clave"))
	if !ok {
		escribirError(w, http.StatusNotFound, "seguimiento_no_encontrado", "No encontramos este trámite", nil)
		return
	}
	var e struct {
		Nota int `json:"nota"`
	}
	if !leerJSON(w, r, &e) {
		return
	}
	if e.Nota < 1 || e.Nota > 3 {
		s.errorFlujo(w, conflicto("Elige una de las tres caritas"))
		return
	}
	resultado, err := s.db.ExecContext(r.Context(), `INSERT INTO encuestas_tramite_aridos(orden_id,nota)
		SELECT o.id,? FROM ordenes_pago_aridos o JOIN tramites_municipales_aridos t ON t.orden_id=o.id
		JOIN retiros_aridos re ON re.orden_id=o.id
		WHERE o.folio=? AND t.anulado_en IS NULL AND re.estado='cerrado'
		ON DUPLICATE KEY UPDATE nota=VALUES(nota),respondido_en=UTC_TIMESTAMP(3)`, e.Nota, folio)
	if tablaMySQLNoExiste(err) {
		escribirError(w, http.StatusServiceUnavailable, "actualizacion_pendiente", "La encuesta todavía no está disponible", nil)
		return
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	// Repetir la misma carita en el mismo instante no cambia la fila: también vale como respuesta.
	if n, _ := resultado.RowsAffected(); n == 0 {
		var igual bool
		if err = s.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM encuestas_tramite_aridos e
			JOIN ordenes_pago_aridos o ON o.id=e.orden_id WHERE o.folio=? AND e.nota=?)`, folio, e.Nota).Scan(&igual); err != nil {
			s.errorFlujo(w, err)
			return
		}
		if !igual {
			s.errorFlujo(w, conflicto("Podrás opinar cuando termines de retirar tu material"))
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]int{"encuesta": e.Nota})
}

// imagenAfiche es el QR del afiche de ventanilla: abre la explicación pública de los 5 pasos.
func (s *Servidor) imagenAfiche(w http.ResponseWriter, _ *http.Request) {
	enlace, err := s.enlacePublico("como-funciona")
	if err != nil {
		escribirError(w, http.StatusServiceUnavailable, "qr_sin_url", err.Error(), nil)
		return
	}
	imagen, err := qrcode.Encode(enlace, qrcode.Medium, 480)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(imagen)
}
