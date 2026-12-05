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
