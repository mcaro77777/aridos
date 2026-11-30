package httpapi

import (
	"context"
	"net/http"
	"slices"
)

func (s *Servidor) registrarRutasPortal(mux *http.ServeMux) {
	const base = "/api/portal/flujo/"
	registrar := func(metodo, ruta string, handler http.HandlerFunc) {
		mux.Handle(metodo+" "+base+ruta, s.autenticar(s.soloClientePortal(handler)))
	}
	registrarConsultas := func(sufijo string, recursos ...string) {
		for _, recurso := range recursos {
			registrar("GET", recurso+sufijo, func(w http.ResponseWriter, r *http.Request) {
				r.SetPathValue("recurso", recurso)
				s.listarFlujo(w, r)
			})
		}
	}
	registrarConsultas("", "clientes", "materiales", "disponibilidad", "historico-cliente", "pedidos", "cotizaciones", "ordenes", "pagos", "viajes")
	registrarConsultas("/{id}", "pedido-lineas", "cotizacion-lineas", "orden-materiales")
	for _, accion := range []string{"pedido", "aceptar", "rechazar", "informar-pago"} {
		registrar("POST", accion, func(w http.ResponseWriter, r *http.Request) {
			r.SetPathValue("accion", accion)
			s.ejecutarFlujo(w, r)
		})
	}
	registrar("GET", "comprobantes/{id}", s.comprobantesPago)
	registrar("GET", "archivo/{id}", s.descargarComprobante)
	registrar("POST", "comprobantes/{id}", s.adjuntarComprobante)
	registrar("POST", "flow/{id}", s.iniciarFlow)
	registrar("GET", "configuracion-pago", s.configuracionPago)
	registrar("GET", "mis-compras", s.listarComprasDelPortal)
	registrar("GET", "perfil-compra", s.perfilCompraDelPortal)
	registrar("POST", "simular-pago", s.simularPago)
	registrar("POST", "comprar", s.comprarDirecto)
}

func (s *Servidor) soloClientePortal(siguiente http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := perfilActual(r)
		if p.ID == 0 || !slices.Contains(p.Roles, "cliente") {
			s.errorFlujo(w, errSinPermiso)
			return
		}
		p.Roles = []string{"cliente"}
		ctx := context.WithValue(r.Context(), clavePerfil, p)
		siguiente(w, r.WithContext(ctx))
	}
}
