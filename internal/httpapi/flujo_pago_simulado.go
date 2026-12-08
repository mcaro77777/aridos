package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
)

type entradaPagoSimulado struct {
	ID  int64  `json:"id"`
	RUT string `json:"rut"`
}

type resultadoPagoSimulado struct {
	OrdenID  int64  `json:"ordenId"`
	PagoID   int64  `json:"pagoId"`
	Simulado bool   `json:"simulado"`
	Token    string `json:"token,omitempty"`
}

type estadoPagoPortal struct {
	CompraDirectaHabilitada bool   `json:"compraDirectaHabilitada"`
	PagoSimulado            bool   `json:"pagoSimulado"`
	PagoHabilitado          bool   `json:"pagoHabilitado"`
	ModoPruebas             bool   `json:"modoPruebas"`
	Motivo                  string `json:"motivo,omitempty"`
}

const mensajeCompraPresencial = "Inicia tu trámite en el MOP: te emiten el memo para pagar en el banco."

func (s *Servidor) usaPagoSimulado() bool {
	return s.compraDirecta && (s.modoPruebas || s.pagoSimulado)
}

func (s *Servidor) autorizarPagoSimulado(ctx context.Context, db consultaCompraDirecta, p perfil) error {
	if !s.compraDirecta {
		return conflicto(mensajeCompraPresencial)
	}
	if s.modoPruebas {
		return nil
	}
	if !s.pagoSimulado || p.ID <= 0 || !slices.Contains(p.Roles, "cliente") {
		return errSinPermiso
	}
	var usuario int64
	err := db.QueryRowContext(ctx, `SELECT u.id FROM usuarios u
		WHERE u.id=? AND u.activo=1 AND EXISTS(
			SELECT 1 FROM usuarios_roles ur WHERE ur.usuario_id=u.id AND ur.rol_codigo='cliente'
		) FOR SHARE OF u`, p.ID).Scan(&usuario)
	if errors.Is(err, sql.ErrNoRows) {
		return errSinPermiso
	}
	return err
}

func (s *Servidor) habilitacionCompraDirecta(ctx context.Context, p perfil) error {
	if !s.compraDirecta {
		return conflicto(mensajeCompraPresencial)
	}
	if s.modoPruebas {
		return nil
	}
	if s.pagoSimulado {
		if !s.esquemaCompraDirectaListo(ctx, true) {
			return conflicto("El pago de prueba necesita que Administración actualice la base de datos")
		}
		return s.autorizarPagoSimulado(ctx, s.db, p)
	}
	if !s.compraDirectaActiva(ctx) {
		return conflicto("El pago en línea aún no está disponible")
	}
	return nil
}

func (s *Servidor) configuracionPago(w http.ResponseWriter, r *http.Request) {
	estado := estadoPagoPortal{CompraDirectaHabilitada: s.compraDirecta, PagoSimulado: s.usaPagoSimulado(), ModoPruebas: s.modoPruebas}
	w.Header().Set("Cache-Control", "no-store")
	if !s.compraDirecta {
		escribirJSON(w, http.StatusOK, estado)
		return
	}
	err := s.habilitacionCompraDirecta(r.Context(), perfilActual(r))
	estado.PagoHabilitado = err == nil
	if s.pagoSimulado && !s.modoPruebas && err != nil {
		var regla *conflictoError
		switch {
		case errors.Is(err, errSinPermiso):
			estado.Motivo = "Inicia sesión con una cuenta cliente activa para usar la tarjeta de prueba."
		case errors.As(err, &regla):
			estado.Motivo = regla.Error()
		default:
			s.errorFlujo(w, err)
			return
		}
	}
	escribirJSON(w, http.StatusOK, estado)
}

func (s *Servidor) simularPago(w http.ResponseWriter, r *http.Request) {
	if !s.compraDirecta || !s.modoPruebas {
		escribirError(w, http.StatusNotFound, "accion_inexistente", "Acción no disponible", nil)
		return
	}
	var entrada entradaPagoSimulado
	if !leerJSON(w, r, &entrada) {
		return
	}
	entrada.RUT = strings.TrimSpace(entrada.RUT)
	if entrada.ID <= 0 || len(entrada.RUT) == 0 || len(entrada.RUT) > 24 {
		s.errorFlujo(w, conflicto("Selecciona una orden e indica el RUT para el retiro de prueba"))
		return
	}

	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	resultado, err := s.confirmarPagoSimulado(ctx, tx, perfilActual(r), entrada)
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"resultado": resultado})
}

func (s *Servidor) confirmarPagoSimulado(ctx context.Context, tx *sql.Tx, p perfil, e entradaPagoSimulado) (resultadoPagoSimulado, error) {
	resultado := resultadoPagoSimulado{OrdenID: e.ID, Simulado: true}
	o, err := leerOrden(ctx, tx, e.ID)
	if err != nil {
		return resultado, err
	}
	if o.cuentaMunicipal {
		return resultado, conflicto("El pago de este trámite se registra en Tesorería municipal")
	}
	if err := s.autorizarPagoSimulado(ctx, tx, p); err != nil {
		return resultado, err
	}
	if !s.modoPruebas && !o.cuentaSimulada {
		return resultado, conflicto("Esta orden se creó para un pago real. Inicia una compra nueva para pagar con tarjeta de prueba")
	}
	if err := accesoCliente(ctx, tx, p, o.cliente); err != nil {
		return resultado, err
	}
	return s.registrarPagoSimulado(ctx, tx, o, p.ID, e.RUT)
}

func (s *Servidor) registrarPagoSimulado(ctx context.Context, tx *sql.Tx, o ordenFlujo, usuario int64, rut string) (resultadoPagoSimulado, error) {
	resultado := resultadoPagoSimulado{OrdenID: o.id, Simulado: true}
	// El bloqueo de la orden serializa reintentos y pagos concurrentes.
	err := tx.QueryRowContext(ctx, `SELECT id FROM pagos_aridos
		WHERE orden_id=? AND canal='simulado' AND estado='confirmado' LIMIT 1`, o.id).Scan(&resultado.PagoID)
	if err == nil {
		resultado.Token, err = registrarRetiroDigital(ctx, tx, o.id, rut, true)
		return resultado, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return resultado, err
	}
	if o.estado != "emitida" || o.solicitud.Valid {
		return resultado, conflicto("La orden debe estar vigente y disponible para pagar")
	}
	var vigente, tienePagoPrevio bool
	err = tx.QueryRowContext(ctx, `SELECT vence_en IS NULL OR vence_en>=UTC_TIMESTAMP(3),
		EXISTS(SELECT 1 FROM pagos_aridos p WHERE p.orden_id=o.id AND p.estado IN ('pendiente','en_revision','confirmado'))
		FROM ordenes_pago_aridos o WHERE o.id=?`, o.id).Scan(&vigente, &tienePagoPrevio)
	if err != nil {
		return resultado, err
	}
	if !vigente || tienePagoPrevio {
		return resultado, conflicto("Usa una orden de prueba vigente sin otros pagos pendientes o confirmados")
	}
	saldo, err := saldoFlujo(ctx, tx, o.id)
	if err != nil {
		return resultado, err
	}
	if saldo != o.monto {
		return resultado, conflicto("La orden de prueba debe tener el monto completo pendiente")
	}

	resultado.PagoID, err = insertarID(ctx, tx, `INSERT INTO pagos_aridos(
		orden_id,cuenta_recaudadora_id,canal,medio,estado,monto_clp,pagado_en,confirmado_en,confirmado_por,creado_por)
		VALUES (?,?,'simulado','tarjeta_simulada','confirmado',?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),?,?)`,
		o.id, o.cuenta, o.monto, usuario, usuario)
	if err != nil {
		return resultado, err
	}
	resultado.Token, err = registrarRetiroDigital(ctx, tx, o.id, rut, true)
	if err != nil {
		return resultado, err
	}
	if err := auditarAccionFlujo(ctx, tx, usuario, resultado.PagoID, "pago", "simular-tarjeta", nil); err != nil {
		return resultado, err
	}
	return resultado, s.encolarCorreoCompra(ctx, tx, o.id)
}
