package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type datosFlow struct {
	URL           string
	Token         string
	FlowOrder     int64
	CommerceOrder string
	Status        int
	Currency      string
	Amount        json.Number
	PaymentData   struct {
		Media    string
		Amount   json.Number
		Currency string
		Date     string
	}
}

func llamarFlow(ctx context.Context, metodo, ruta string, params url.Values) (datosFlow, error) {
	var salida datosFlow
	llave, secreto := os.Getenv("FLOW_API_KEY"), os.Getenv("FLOW_SECRET_KEY")
	modo := os.Getenv("FLOW_AMBIENTE")
	if modo == "sandbox" && strings.EqualFold(os.Getenv("APP_ENV"), "production") {
		return salida, conflicto("Flow sandbox requiere una instalación de pruebas")
	}
	if llave == "" || secreto == "" || (modo != "sandbox" && modo != "produccion") {
		return salida, conflicto("El pago en línea aún no está habilitado")
	}
	host := "https://sandbox.flow.cl"
	if modo == "produccion" {
		host = "https://www.flow.cl"
	}
	params.Set("apiKey", llave)
	claves := make([]string, 0, len(params))
	for k := range params {
		claves = append(claves, k)
	}
	sort.Strings(claves)
	mac := hmac.New(sha256.New, []byte(secreto))
	for _, k := range claves {
		_, _ = io.WriteString(mac, k+params.Get(k))
	}
	params.Set("s", hex.EncodeToString(mac.Sum(nil)))
	destino := host + "/api/" + ruta
	var cuerpo io.Reader
	if metodo == "GET" {
		destino += "?" + params.Encode()
	} else {
		cuerpo = strings.NewReader(params.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, metodo, destino, cuerpo)
	if err != nil {
		return salida, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	cliente := &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cliente.Do(req)
	if err != nil {
		return salida, conflicto("Flow no respondió. Consulta el estado antes de volver a pagar.")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return salida, conflicto("Flow no pudo procesar la operación")
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&salida)
	return salida, err
}

func (s *Servidor) iniciarFlow(w http.ResponseWriter, r *http.Request) {
	if s.modoPruebas {
		s.errorFlujo(w, conflicto("El modo de pruebas permite únicamente el pago simulado"))
		return
	}
	p := perfilActual(r)
	if !slices.Contains(p.Roles, "cliente") || p.ID == 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	id, ok := idRuta(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	enlace, err := s.crearCheckoutFlow(ctx, tx, perfil{ID: p.ID, Roles: []string{"cliente"}}, id)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	escribirJSON(w, 200, map[string]string{"url": enlace})
}

func (s *Servidor) crearCheckoutFlow(ctx context.Context, tx *sql.Tx, p perfil, id int64) (string, error) {
	origen, err := url.Parse(s.origenPermitido)
	if err != nil || origen.Scheme != "https" || origen.Host == "" || origen.Path != "" || origen.RawQuery != "" || origen.Fragment != "" {
		return "", conflicto("Configura APP_BASE_URL con el dominio HTTPS de la aplicación")
	}
	o, err := leerOrden(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if err = accesoCliente(ctx, tx, p, o.cliente); err != nil {
		return "", err
	}
	var habilitada bool
	if err = tx.QueryRowContext(ctx, "SELECT activa AND admite_flow FROM cuentas_recaudadoras WHERE id=?", o.cuenta).Scan(&habilitada); err != nil {
		return "", err
	}
	saldo, err := saldoFlujo(ctx, tx, id)
	if err != nil {
		return "", err
	}
	if !habilitada || o.estado != "emitida" || saldo <= 0 {
		return "", conflicto("La orden no tiene saldo habilitado para Flow")
	}
	if os.Getenv("FLOW_AMBIENTE") != "sandbox" && os.Getenv("FLOW_AMBIENTE") != "produccion" {
		return "", conflicto("El pago por Flow aún no está habilitado")
	}
	var pendiente sql.NullString
	err = tx.QueryRowContext(ctx, "SELECT observaciones FROM pagos_aridos WHERE orden_id=? AND canal='flow' AND estado IN ('pendiente','en_revision') ORDER BY id DESC LIMIT 1", id).Scan(&pendiente)
	if err == nil {
		if pendiente.Valid && strings.HasPrefix(pendiente.String, "https://") {
			return pendiente.String, nil
		}
		return "", conflicto("Hay un cobro pendiente de revisión en Flow")
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var correo string
	if err = tx.QueryRowContext(ctx, "SELECT correo FROM usuarios WHERE id=?", p.ID).Scan(&correo); err != nil {
		return "", err
	}
	var intentos int64
	if err = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM pagos_aridos WHERE orden_id=? AND canal='flow'", id).Scan(&intentos); err != nil {
		return "", err
	}
	referencia := fmt.Sprintf("ARIDOS-%d-%d", id, intentos+1)
	base := origen.String()
	data, err := llamarFlow(ctx, "POST", "payment/create", url.Values{
		"commerceOrder": {referencia}, "subject": {fmt.Sprintf("Áridos orden %d", id)},
		"currency": {"CLP"}, "amount": {strconv.FormatInt(saldo, 10)}, "email": {correo},
		"urlConfirmation": {base + "/api/flow/confirmacion"}, "urlReturn": {base + "/api/flow/retorno"},
	})
	if err != nil {
		return "", err
	}
	u, err := url.Parse(data.URL)
	if err != nil || u.Scheme != "https" || (u.Hostname() != "flow.cl" && !strings.HasSuffix(u.Hostname(), ".flow.cl")) || data.Token == "" || data.FlowOrder <= 0 {
		return "", conflicto("Flow no entregó un enlace válido")
	}
	query := u.Query()
	query.Set("token", data.Token)
	u.RawQuery = query.Encode()
	enlace := u.String()
	pagoID, err := insertarID(ctx, tx, "INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,monto_clp,folio_cobro,orden_flow,creado_por,observaciones) VALUES(?,?,'flow',?,?,?,?,?)", id, o.cuenta, saldo, referencia, strconv.FormatInt(data.FlowOrder, 10), p.ID, enlace)
	if err != nil {
		return "", err
	}
	return enlace, auditarAccionFlujo(ctx, tx, p.ID, pagoID, "pago", "iniciar-flow", nil)
}

func (s *Servidor) confirmarFlow(w http.ResponseWriter, r *http.Request) {
	if s.modoPruebas {
		s.errorFlujo(w, conflicto("El modo de pruebas permite únicamente el pago simulado"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil || len(r.PostForm.Get("token")) < 8 || len(r.PostForm.Get("token")) > 200 {
		escribirError(w, 400, "token_invalido", "Notificación inválida", nil)
		return
	}
	ctx := r.Context()
	datos, err := llamarFlow(ctx, "GET", "payment/getStatus", url.Values{"token": {r.PostForm.Get("token")}})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if datos.FlowOrder <= 0 || datos.CommerceOrder == "" {
		escribirError(w, 400, "orden_invalida", "Flow no confirmó la orden", nil)
		return
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	err = aplicarEstadoFlow(ctx, tx, datos)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func aplicarEstadoFlow(ctx context.Context, tx *sql.Tx, d datosFlow) error {
	var id, orden, monto int64
	var estado string
	externo := strconv.FormatInt(d.FlowOrder, 10)
	err := tx.QueryRowContext(ctx, "SELECT id,orden_id,monto_clp,estado FROM pagos_aridos WHERE canal='flow' AND folio_cobro=? AND orden_flow=?", d.CommerceOrder, externo).Scan(&id, &orden, &monto, &estado)
	if err != nil {
		return err
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, "SELECT estado FROM pagos_aridos WHERE id=? FOR UPDATE", id).Scan(&estado); err != nil {
		return err
	}
	if estado == "confirmado" || estado == "anulado" {
		return nil
	}
	if d.Status == 3 || d.Status == 4 {
		_, err = tx.ExecContext(ctx, "UPDATE pagos_aridos SET estado='rechazado',observaciones=NULL WHERE id=? AND estado='pendiente'", id)
		return err
	}
	if d.Status != 2 {
		return nil
	}
	base, be := d.Amount.Float64()
	recibido, pe := d.PaymentData.Amount.Float64()
	saldo, err := saldoFlujo(ctx, tx, orden)
	if err != nil {
		return err
	}
	fecha, fe := time.ParseInLocation("2006-01-02 15:04:05", d.PaymentData.Date, time.FixedZone("Flow", 0))
	if be != nil || pe != nil || d.Currency != "CLP" || d.PaymentData.Currency != "CLP" || base != float64(monto) || recibido != float64(monto) || saldo < monto || o.estado != "emitida" || fe != nil {
		_, err = tx.ExecContext(ctx, "UPDATE pagos_aridos SET estado='en_revision',observaciones='Flow informó un pago que requiere revisión de Tesorería' WHERE id=?", id)
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE pagos_aridos SET estado='confirmado',medio=?,pagado_en=?,confirmado_en=UTC_TIMESTAMP(3),observaciones=NULL WHERE id=?", d.PaymentData.Media, fecha, id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO auditoria_aridos(origen,entidad,entidad_id,accion) VALUES('flow','pago',?,'confirmar')", id)
	return err
}

func (s *Servidor) retornoFlow(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/portal/cuenta?seccion=ordenes", http.StatusSeeOther)
}
