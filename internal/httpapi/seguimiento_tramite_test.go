package httpapi

import (
	"strings"
	"testing"
	"time"

	"aridos/internal/seguridad"
)

func TestCamionadas(t *testing.T) {
	casos := map[float64]string{0: "", 1: "menos de medio camión", 3.5: "medio camión", 7: "1 camión", 10: "1 camión y medio", 14: "2 camiones", 17.5: "2 camiones y medio"}
	for m3, esperado := range casos {
		if obtenido := camionadas(m3); obtenido != esperado {
			t.Errorf("camionadas(%v) = %q, se esperaba %q", m3, obtenido, esperado)
		}
	}
}

func TestClaveSeguimiento(t *testing.T) {
	gestor, err := seguridad.NuevoGestor([]byte("0123456789abcdef0123456789abcdef"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	s := &Servidor{sesiones: gestor, origenPermitido: "https://aridos.example.test"}
	clave := s.claveSeguimiento("MOP-abc123")
	if folio, ok := s.folioDeClave(clave); !ok || folio != "MOP-abc123" {
		t.Fatalf("clave válida rechazada: %s", clave)
	}
	for _, falsa := range []string{"MOP-abc123", "MOP-abc124" + clave[len("MOP-abc123"):], clave[:len(clave)-1] + "x", ""} {
		if _, ok := s.folioDeClave(falsa); ok {
			t.Fatalf("clave falsa aceptada: %s", falsa)
		}
	}
	enlace, err := s.enlaceSeguimiento("MOP-abc123")
	if err != nil || !strings.HasPrefix(enlace, "https://aridos.example.test/seguimiento/MOP-abc123-") {
		t.Fatalf("enlace: %s %v", enlace, err)
	}
}

func TestCuerpoAvisoTramite(t *testing.T) {
	tramite := tramiteMunicipal{Folio: "MOP-1", Cliente: "Ana Pérez", Total: 70000, Giro: "G-9", Planta: "Chancadora", Ubicacion: "Camino a Vaitea",
		Materiales: []materialMunicipal{{Nombre: "Arena", Cantidad: 10, Entregado: 3}}}
	for tipo, esperado := range map[string][]string{
		avisoRegistrado: {"Hola Ana", "Atención municipal", "$70.000", "10 m³", "1 camión y medio"},
		avisoGirado:     {"G-9", "Caja municipal"},
		avisoAutorizado: {"Chancadora (Camino a Vaitea)", "7 m³"},
		avisoEntrega:    {"Todavía te queda", "7 m³"},
	} {
		asunto, texto, pagina := cuerpoAvisoTramite(tramite, tipo, "https://x/seguimiento/MOP-1.abc")
		for _, frase := range esperado {
			if !strings.Contains(texto, frase) || !strings.Contains(pagina, "https://x/seguimiento/MOP-1.abc") {
				t.Errorf("%s: falta %q en %s", tipo, frase, texto)
			}
		}
		if !strings.Contains(asunto, "MOP-1") {
			t.Errorf("%s: asunto sin folio: %s", tipo, asunto)
		}
	}
	tramite.Materiales[0].Entregado = 10
	if _, texto, _ := cuerpoAvisoTramite(tramite, avisoEntrega, "https://x"); !strings.Contains(texto, "Retiraste todo") {
		t.Errorf("entrega completa: %s", texto)
	}
	if _, _, pagina := cuerpoAvisoTramite(tramiteMunicipal{Cliente: "<script>", Folio: "F"}, avisoAnulado, "https://x"); strings.Contains(pagina, "<script>") {
		t.Error("el aviso debe escapar el HTML")
	}
}

func TestQueLlevar(t *testing.T) {
	casos := map[string][]string{
		"pendiente_giro":     {"🪪", "📄 La autorización del MOP"},
		"pendiente_pago":     {"🪪", "📄 El giro", "💵 $70.000 para pagar"},
		"pendiente_visacion": {"🪪", "🧾 El comprobante de Caja"},
		"autorizado":         {"🪪", "📄 El comprobante de retiro", "🚚"},
		"parcial":            {"🪪", "🚚"},
	}
	for estado, esperado := range casos {
		lista := strings.Join(queLlevar(estado, 70000), "|")
		for _, frase := range esperado {
			if !strings.Contains(lista, frase) {
				t.Errorf("%s: falta %q en %s", estado, frase, lista)
			}
		}
	}
	for _, estado := range []string{"entregado", "anulado", ""} {
		if lista := queLlevar(estado, 1); len(lista) != 0 {
			t.Errorf("%s no debería pedir nada: %v", estado, lista)
		}
	}
}

func TestAvisoRecordatorioYEncuesta(t *testing.T) {
	tramite := tramiteMunicipal{Folio: "MOP-2", Cliente: "Ana Pérez", Total: 70000, Estado: "pendiente_pago", DiasSinMovimiento: 8}
	_, texto, pagina := cuerpoAvisoTramite(tramite, avisoRecordatorio, "https://x/seguimiento/MOP-2-abc")
	for _, frase := range []string{"¿Necesitas ayuda", "hace 8 días", "Caja municipal", "Qué llevar", "💵 $70.000 para pagar"} {
		if !strings.Contains(texto, frase) {
			t.Errorf("recordatorio: falta %q en %s", frase, texto)
		}
	}
	if strings.Contains(pagina, "?nota=") {
		t.Error("el recordatorio no debe traer la encuesta")
	}
	tramite.Estado = "entregado"
	tramite.Materiales = []materialMunicipal{{Nombre: "Arena", Cantidad: 5, Entregado: 5}}
	_, texto, pagina = cuerpoAvisoTramite(tramite, avisoEntrega, "https://x/seguimiento/MOP-2-abc")
	for nota := 1; nota <= 3; nota++ {
		destino := "https://x/seguimiento/MOP-2-abc?nota=" + string(rune('0'+nota))
		if !strings.Contains(texto, destino) || !strings.Contains(pagina, destino) {
			t.Errorf("falta la carita %d: %s", nota, texto)
		}
	}
	if strings.Contains(texto, "Qué llevar") {
		t.Error("con el trámite terminado no hay nada que llevar")
	}
	tramite.Estado = "anulado"
	if _, texto, _ = cuerpoAvisoTramite(tramite, avisoAnulado, "https://x"); strings.Contains(texto, "Qué llevar") {
		t.Error("un trámite anulado no debe pedir cosas")
	}
}

func TestLimitesDiaRapaNui(t *testing.T) {
	desde, hasta, err := limitesDiaRapaNui("2026-07-15")
	if err != nil {
		t.Fatal(err)
	}
	// En julio Rapa Nui está en UTC-6: el día parte a las 06:00 UTC.
	if desde.Format(time.RFC3339) != "2026-07-15T06:00:00Z" || hasta.Sub(desde) != 24*time.Hour {
		t.Errorf("límites inesperados: %s – %s", desde, hasta)
	}
	if _, _, err = limitesDiaRapaNui("15/07/2026"); err == nil {
		t.Error("una fecha mal escrita debe rechazarse")
	}
}
