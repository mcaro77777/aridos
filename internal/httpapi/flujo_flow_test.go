package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type transporteFlowPrueba func(*http.Request) (*http.Response, error)

func (f transporteFlowPrueba) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestFlowConsultaSandboxFirmada(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("FLOW_AMBIENTE", "sandbox")
	t.Setenv("FLOW_API_KEY", "llave-qa")
	t.Setenv("FLOW_SECRET_KEY", "secreto-qa")
	previo := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previo })
	http.DefaultTransport = transporteFlowPrueba(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Host != "sandbox.flow.cl" || r.URL.Path != "/api/payment/getStatus" {
			t.Fatalf("Petición inesperada: %s %s", r.Method, r.URL)
		}
		mac := hmac.New(sha256.New, []byte("secreto-qa"))
		_, _ = io.WriteString(mac, "apiKeyllave-qatokentoken-qa")
		if r.URL.Query().Get("s") != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("Firma Flow incorrecta")
		}
		return &http.Response{
			StatusCode: 200,
			Body:       io.NopCloser(strings.NewReader("{\"flowOrder\":9,\"commerceOrder\":\"QA\",\"status\":2,\"amount\":1000,\"currency\":\"CLP\",\"paymentData\":{\"amount\":1000,\"currency\":\"CLP\",\"media\":\"webpay\"}}")),
		}, nil
	})
	r, err := llamarFlow(context.Background(), http.MethodGet, "payment/getStatus", map[string][]string{"token": {"token-qa"}})
	if err != nil || r.Status != 2 || r.FlowOrder != 9 || r.PaymentData.Media != "webpay" {
		t.Fatalf("Respuesta inesperada: %+v (%v)", r, err)
	}
}

func TestFlowSandboxBloqueadoEnProduccion(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("FLOW_AMBIENTE", "sandbox")
	t.Setenv("FLOW_API_KEY", "llave-qa")
	t.Setenv("FLOW_SECRET_KEY", "secreto-qa")
	if _, err := llamarFlow(context.Background(), http.MethodGet, "payment/getStatus", nil); err == nil {
		t.Fatal("Se aceptó Flow sandbox con configuración de producción")
	}
}

func TestRetornoFlowAbreComprasDelPortal(t *testing.T) {
	for _, caso := range []struct{ query, esperado string }{
		{"", "/portal/cuenta?seccion=mis-compras"},
		{"?folio=AR-123", "/portal/cuenta?folio=AR-123&seccion=mis-compras"},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/flow/retorno"+caso.query, nil)
		(&Servidor{}).retornoFlow(w, r)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != caso.esperado {
			t.Fatalf("Retorno inesperado: estado %d, destino %q", w.Code, w.Header().Get("Location"))
		}
	}
}
