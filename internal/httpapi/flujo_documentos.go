package httpapi

import (
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var claveDocumento = regexp.MustCompile("^[A-Za-z0-9_-]{43}$")

func directorioDocumentos() string {
	return strings.TrimSpace(os.Getenv("ARIDOS_DOCUMENTOS_DIR"))
}

func (s *Servidor) adjuntarComprobante(w http.ResponseWriter, r *http.Request) {
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	p := perfilActual(r)
	if p.ID == 0 || !p.permite("cliente", "tesoreria") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	dir := directorioDocumentos()
	if dir == "" {
		s.errorFlujo(w, conflicto("La carga digital de comprobantes aún no está habilitada"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	datos, err := io.ReadAll(r.Body)
	if err != nil || len(datos) == 0 {
		escribirError(w, 400, "archivo_invalido", "Adjunta un archivo de hasta 5 MiB", nil)
		return
	}
	tipo := http.DetectContentType(datos)
	extension := map[string]string{"application/pdf": ".pdf", "image/png": ".png", "image/jpeg": ".jpg"}[tipo]
	if extension == "" {
		escribirError(w, 400, "archivo_invalido", "Solo se admite PDF, PNG o JPG", nil)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	var cliente int64
	var estado string
	err = tx.QueryRowContext(ctx, "SELECT p.solicitante_id,pa.estado FROM pagos_aridos pa JOIN ordenes_pago_aridos o ON o.id=pa.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos p ON p.id=c.pedido_id WHERE pa.id=? AND pa.canal='banco' FOR UPDATE OF pa", id).Scan(&cliente, &estado)
	if err == nil {
		err = accesoCliente(ctx, tx, p, cliente, "tesoreria")
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if estado != "en_revision" {
		s.errorFlujo(w, conflicto("El pago debe estar en revisión"))
		return
	}
	key, err := tokenAleatorio()
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	ruta := filepath.Join(dir, key)
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	exito := false
	defer func() {
		if !exito {
			_ = os.Remove(ruta)
		}
	}()
	_, err = f.Write(datos)
	cerrar := f.Close()
	if err == nil {
		err = cerrar
	}
	var doc int64
	if err == nil {
		doc, err = insertarID(ctx, tx, "INSERT INTO documentos_aridos(pago_id,tipo,clave_archivo,nombre_archivo,tipo_mime,visible_cliente,creado_por) VALUES(?,'comprobante',?,?,?,1,?)", id, key, "comprobante"+extension, tipo, p.ID)
	}
	if err == nil {
		err = auditarAccionFlujo(ctx, tx, p.ID, doc, "documento", "adjuntar-comprobante", nil)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	exito = true
	escribirJSON(w, 201, map[string]int64{"id": doc})
}

func (s *Servidor) comprobantesPago(w http.ResponseWriter, r *http.Request) {
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	p := perfilActual(r)
	if !p.permite("cliente", "tesoreria", "mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	q := "SELECT d.id,d.nombre_archivo,d.creado_en FROM documentos_aridos d JOIN pagos_aridos pa ON pa.id=d.pago_id JOIN ordenes_pago_aridos o ON o.id=pa.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos pe ON pe.id=c.pedido_id WHERE pa.id=? AND d.tipo='comprobante'"
	args := []any{id}
	if !p.permite("tesoreria", "mop") {
		q += " AND d.visible_cliente=1 AND EXISTS(SELECT 1 FROM usuarios_solicitantes us WHERE us.usuario_id=? AND us.solicitante_id=pe.solicitante_id)"
		args = append(args, p.ID)
	}
	rows, err := s.db.QueryContext(r.Context(), q, args...)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer rows.Close()
	cs := []string{"id", "nombre_archivo", "creado_en"}
	datos, err := leerFilasFlujo(rows, cs)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, 200, map[string]any{"columnas": cs, "filas": datos, "permiteCarga": directorioDocumentos() != "" && p.permite("cliente", "tesoreria")})
}

func (s *Servidor) descargarComprobante(w http.ResponseWriter, r *http.Request) {
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	p := perfilActual(r)
	if !p.permite("cliente", "tesoreria", "mop") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	dir := directorioDocumentos()
	if dir == "" {
		http.NotFound(w, r)
		return
	}
	q := "SELECT d.clave_archivo,d.nombre_archivo,d.tipo_mime FROM documentos_aridos d JOIN pagos_aridos pa ON pa.id=d.pago_id JOIN ordenes_pago_aridos o ON o.id=pa.orden_id JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id JOIN pedidos_aridos pe ON pe.id=c.pedido_id WHERE d.id=? AND d.tipo='comprobante'"
	args := []any{id}
	if !p.permite("tesoreria", "mop") {
		q += " AND d.visible_cliente=1 AND EXISTS(SELECT 1 FROM usuarios_solicitantes us WHERE us.usuario_id=? AND us.solicitante_id=pe.solicitante_id)"
		args = append(args, p.ID)
	}
	var clave, nombre, tipo string
	err := s.db.QueryRowContext(r.Context(), q, args...).Scan(&clave, &nombre, &tipo)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if !claveDocumento.MatchString(clave) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Type", tipo)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": nombre}))
	http.ServeFile(w, r, filepath.Join(dir, clave))
}
