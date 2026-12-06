package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	medioTarjetaVenta       = "tarjeta"
	medioTransferenciaVenta = "transferencia"
)

type entradaVentaPresencial struct {
	entradaCompraDirecta
	Nombre     string `json:"nombre"`
	Apellido   string `json:"apellido"`
	Celular    string `json:"celular"`
	Correo     string `json:"correo"`
	Medio      string `json:"medio"`
	Cuenta     int64  `json:"cuenta"`
	Referencia string `json:"referencia"`
	Fecha      string `json:"fecha"`
}

type resultadoVentaPresencial struct {
	resultadoCompraDirecta
	Medio string `json:"medio"`
}

type cuentaVentaPresencial struct {
	ID           int64  `json:"id"`
	Codigo       string `json:"codigo"`
	Titular      string `json:"titular"`
	RutTitular   string `json:"rutTitular"`
	Banco        string `json:"banco"`
	TipoCuenta   string `json:"tipoCuenta"`
	NumeroCuenta string `json:"numeroCuenta"`
}

func (s *Servidor) registrarRutasVentaPresencial(mux *http.ServeMux) {
	registrar := func(ruta string, handler http.HandlerFunc) {
		mux.Handle(ruta, s.autenticar(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := perfilActual(r)
			if p.ID <= 0 || !p.permite("mop") {
				s.errorFlujo(w, errSinPermiso)
				return
			}
			handler(w, r)
		})))
	}
	registrar("GET /api/mop/ventas/configuracion", s.configuracionVentaPresencial)
	registrar("GET /api/mop/resumen", s.resumenVentasMOP)
	registrar("GET /api/mop/ventas", s.listarVentasMOP)
	registrar("GET /api/mop/ventas/{folio}", s.consultarVentaPresencial)
	registrar("POST /api/mop/ventas", s.crearVentaPresencial)
}

func medioTarjetaFlowPresencial() string {
	valor := strings.TrimSpace(os.Getenv("ARIDOS_FLOW_MEDIO_TARJETA"))
	id, err := strconv.ParseInt(valor, 10, 32)
	if err != nil || id <= 0 || id == 9 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}

func (s *Servidor) esquemaVentaPresencialListo(ctx context.Context) bool {
	if !s.esquemaCompraDirectaListo(ctx, s.usaPagoSimulado()) {
		return false
	}
	var lista bool
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*)=2 FROM information_schema.tables WHERE table_schema=DATABASE()
		AND table_name IN ('ventas_presenciales_aridos','clientes_presenciales_aridos')`).Scan(&lista)
	return err == nil && lista
}

func (s *Servidor) tarjetaPresencialDisponible(ctx context.Context, medioFlow string) (bool, string) {
	if s.usaPagoSimulado() {
		return true, ""
	}
	if medioFlow == "" {
		return false, "Falta configurar el medio de tarjeta Webpay en Flow."
	}
	if !s.compraDirectaActiva(ctx) {
		return false, "El pago con tarjeta aún no está disponible. Revisa la configuración del servicio."
	}
	return true, ""
}

func (s *Servidor) configuracionVentaPresencial(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	respuesta := struct {
		CompraDirectaHabilitada bool                    `json:"compraDirectaHabilitada"`
		TarjetaHabilitada       bool                    `json:"tarjetaHabilitada"`
		TarjetaSimulada         bool                    `json:"tarjetaSimulada"`
		TarjetasMotivo          string                  `json:"tarjetasMotivo,omitempty"`
		Cuentas                 []cuentaVentaPresencial `json:"cuentas"`
	}{CompraDirectaHabilitada: s.compraDirecta, TarjetaSimulada: s.usaPagoSimulado(), Cuentas: []cuentaVentaPresencial{}}
	w.Header().Set("Cache-Control", "no-store")
	if !s.compraDirecta {
		escribirJSON(w, http.StatusOK, respuesta)
		return
	}
	if !s.esquemaVentaPresencialListo(ctx) {
		respuesta.TarjetasMotivo = "Administración debe aplicar la actualización de venta presencial."
	} else {
		respuesta.TarjetaHabilitada, respuesta.TarjetasMotivo = s.tarjetaPresencialDisponible(ctx, medioTarjetaFlowPresencial())
		if !s.modoPruebas {
			cuentas, err := s.cuentasPresenciales(ctx)
			if err != nil {
				s.errorFlujo(w, err)
				return
			}
			respuesta.Cuentas = cuentas
		}
	}
	escribirJSON(w, http.StatusOK, respuesta)
}

func (s *Servidor) cuentasPresenciales(ctx context.Context) ([]cuentaVentaPresencial, error) {
	cuentas := []cuentaVentaPresencial{}
	rows, err := s.db.QueryContext(ctx, `SELECT id,codigo,titular,COALESCE(rut_titular,''),banco,tipo_cuenta,numero_cuenta
		FROM cuentas_recaudadoras WHERE activa=1 AND codigo<>? ORDER BY titular,banco,codigo`, codigoCuentaCompraPrueba)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cuenta cuentaVentaPresencial
		if err := rows.Scan(&cuenta.ID, &cuenta.Codigo, &cuenta.Titular, &cuenta.RutTitular, &cuenta.Banco, &cuenta.TipoCuenta, &cuenta.NumeroCuenta); err != nil {
			return nil, err
		}
		cuentas = append(cuentas, cuenta)
	}
	return cuentas, rows.Err()
}

func normalizarVentaPresencial(e *entradaVentaPresencial) error {
	if err := normalizarCompraDirecta(&e.entradaCompraDirecta); err != nil {
		return err
	}
	e.Nombre = strings.Join(strings.Fields(e.Nombre), " ")
	e.Apellido = strings.Join(strings.Fields(e.Apellido), " ")
	e.Correo = strings.ToLower(strings.TrimSpace(e.Correo))
	if !nombrePersonaValido(e.Nombre, 120) || !nombrePersonaValido(e.Apellido, 120) {
		return conflicto("Escribe el nombre y el apellido del cliente solo con letras")
	}
	if !correoValido(e.Correo) {
		return conflicto("Escribe un correo válido para enviar el comprobante")
	}
	celular, ok := normalizarCelular(e.Celular)
	if !ok {
		return conflicto("El celular debe tener 9 dígitos, por ejemplo 912345678")
	}
	e.Celular = celular
	switch e.Medio {
	case medioTarjetaVenta:
		e.Cuenta, e.Fecha, e.Referencia = 0, "", ""
	case medioTransferenciaVenta:
		e.Referencia = strings.TrimSpace(e.Referencia)
		if e.Cuenta <= 0 || !fechaValida(e.Fecha) || validarLargo("Referencia", e.Referencia, 1, 100) != nil ||
			strings.ContainsFunc(e.Referencia, unicode.IsControl) {
			return conflicto("Selecciona la cuenta municipal e indica la fecha y la referencia de transferencia")
		}
		if hoy, err := fechaMinimaRetiroQR(time.Now()); err == nil && e.Fecha > hoy {
			return conflicto("La fecha de la transferencia no puede ser posterior a hoy")
		}
	default:
		return conflicto("Selecciona tarjeta o transferencia bancaria")
	}
	return nil
}

func (s *Servidor) crearVentaPresencial(w http.ResponseWriter, r *http.Request) {
	if !s.compraDirecta {
		s.errorFlujo(w, conflicto(mensajeCompraPresencial))
		return
	}
	p := perfilActual(r)
	ctx := r.Context()
	var entrada entradaVentaPresencial
	if !leerJSON(w, r, &entrada) {
		return
	}
	if err := normalizarVentaPresencial(&entrada); err != nil {
		s.errorFlujo(w, err)
		return
	}
	if !s.esquemaVentaPresencialListo(ctx) {
		s.errorFlujo(w, conflicto("Administración debe aplicar la actualización de venta presencial"))
		return
	}
	medioFlow := medioTarjetaFlowPresencial()
	var errorHabilitacion error
	if entrada.Medio == medioTarjetaVenta {
		if disponible, motivo := s.tarjetaPresencialDisponible(ctx, medioFlow); !disponible {
			errorHabilitacion = conflicto(motivo)
		}
	} else if s.modoPruebas {
		errorHabilitacion = conflicto("La transferencia bancaria no está habilitada en el entorno de pruebas aislado")
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	resultado, err := s.registrarVentaPresencial(ctx, tx, p, entrada, errorHabilitacion)
	if err == nil {
		err = tx.Commit()
	}
	if err == nil && resultado.Medio == medioTarjetaVenta && !resultado.Simulado && resultado.PagoID == 0 && errorHabilitacion == nil {
		resultado.resultadoCompraDirecta, err = s.iniciarPagoCompraFlow(ctx, p, resultado.OrdenID, llamarFlow, false, medioFlow)
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"resultado": resultado})
}

func (s *Servidor) registrarVentaPresencial(ctx context.Context, tx *sql.Tx, p perfil, e entradaVentaPresencial, errorHabilitacion error) (resultadoVentaPresencial, error) {
	var resultado resultadoVentaPresencial
	cuerpo, err := json.Marshal(e)
	if err != nil {
		return resultado, err
	}
	orden, err := bloquearOperacionCompra(ctx, tx, p.ID, e.entradaCompraDirecta, sha256.Sum256(cuerpo))
	if err != nil {
		return resultado, err
	}
	if !orden.Valid {
		if errorHabilitacion != nil {
			return resultado, errorHabilitacion
		}
		orden.Int64, err = s.crearOrdenPresencial(ctx, tx, p, e)
		if err != nil {
			return resultado, err
		}
	}
	return leerVentaPresencial(ctx, tx, "o.id", orden.Int64, s.modoPruebas)
}

func (s *Servidor) crearOrdenPresencial(ctx context.Context, tx *sql.Tx, p perfil, e entradaVentaPresencial) (int64, error) {
	lineas, err := valorarCompraDirecta(ctx, tx, e.entradaCompraDirecta)
	if err != nil {
		return 0, err
	}
	var cuenta int64
	simulada := e.Medio == medioTarjetaVenta && s.usaPagoSimulado()
	switch {
	case simulada:
		cuenta, err = obtenerCuentaCompraPrueba(ctx, tx)
	case e.Medio == medioTarjetaVenta:
		cuenta, err = obtenerCuentaCompraFlow(ctx, tx)
	default:
		err = tx.QueryRowContext(ctx, `SELECT id FROM cuentas_recaudadoras
			WHERE id=? AND activa=1 AND codigo<>? FOR SHARE`, e.Cuenta, codigoCuentaCompraPrueba).Scan(&cuenta)
		if errors.Is(err, sql.ErrNoRows) {
			err = conflicto("Selecciona una cuenta recaudadora municipal activa")
		}
	}
	if err != nil {
		return 0, err
	}
	cliente, err := solicitantePresencialPorRUT(ctx, tx, e.RUT, e.Nombre+" "+e.Apellido)
	if err != nil {
		return 0, err
	}
	const nota = "Compra presencial en el MOP"
	pedido, err := registrarPedidoFlujo(ctx, tx, p.ID, "ventanilla", entradaFlujo{Cliente: cliente, Referencia: e.Correo, Lineas: lineas, Nota: nota})
	if err != nil {
		return 0, err
	}
	orden, err := emitirCompraDirecta(ctx, tx, p, pedido, lineas, cuenta, nota, simulada, true)
	if err != nil {
		return 0, err
	}
	if err := vincularOperacionCompra(ctx, tx, p.ID, e.Operacion, orden); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ventas_presenciales_aridos(orden_id,nombre,apellido,celular,correo,medio)
		VALUES(?,?,?,?,?,?)`, orden, e.Nombre, e.Apellido, e.Celular, e.Correo, e.Medio); err != nil {
		return 0, err
	}
	if err := auditarAccionFlujo(ctx, tx, p.ID, orden, "venta_presencial", "registrar-venta-presencial", nil); err != nil {
		return 0, err
	}
	if simulada {
		o, err := leerOrden(ctx, tx, orden)
		if err != nil {
			return 0, err
		}
		_, err = s.registrarPagoSimulado(ctx, tx, o, p.ID, e.RUT)
		return orden, err
	}
	if e.Medio == medioTransferenciaVenta {
		pago, err := insertarID(ctx, tx, `INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,medio,estado,monto_clp,pagado_en,creado_por,observaciones)
			VALUES(?,?,'banco','transferencia','en_revision',?,?,?,?)`, orden, cuenta, e.Total, e.Fecha, p.ID, e.Referencia)
		if err != nil {
			return 0, err
		}
		return orden, auditarAccionFlujo(ctx, tx, p.ID, pago, "pago", "informar-transferencia", nil)
	}
	return orden, nil
}

func solicitantePresencialPorRUT(ctx context.Context, tx *sql.Tx, rut, nombre string) (int64, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO clientes_presenciales_aridos(rut) VALUES(?)
		ON DUPLICATE KEY UPDATE rut=clientes_presenciales_aridos.rut`, rut); err != nil {
		return 0, err
	}
	var id sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT solicitante_id FROM clientes_presenciales_aridos WHERE rut=? FOR UPDATE`, rut).Scan(&id); err != nil {
		return 0, err
	}
	if id.Valid {
		return id.Int64, nil
	}
	cliente, err := insertarID(ctx, tx, `INSERT INTO solicitantes(nombre,tipo) VALUES(?,'persona')`, nombre)
	if err != nil {
		return 0, err
	}
	return cliente, cambioRequerido(tx.ExecContext(ctx, `UPDATE clientes_presenciales_aridos SET solicitante_id=? WHERE rut=?`, cliente, rut))
}

func (s *Servidor) registrarRetiroTransferenciaPresencial(ctx context.Context, tx *sql.Tx, orden int64) error {
	var rut string
	err := tx.QueryRowContext(ctx, `SELECT cd.rut FROM ventas_presenciales_aridos v
		JOIN compras_directas_aridos cd ON cd.orden_id=v.orden_id WHERE v.orden_id=? AND v.medio='transferencia'`, orden).Scan(&rut)
	if errors.Is(err, sql.ErrNoRows) || tablaMySQLNoExiste(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = registrarRetiroDigital(ctx, tx, orden, rut, false); err != nil {
		return err
	}
	return s.encolarCorreoCompra(ctx, tx, orden)
}

func leerVentaPresencial(ctx context.Context, db consultaCompraDirecta, columna string, clave any, modoPruebas bool) (resultadoVentaPresencial, error) {
	var venta resultadoVentaPresencial
	var enlace, token sql.NullString
	err := db.QueryRowContext(ctx, `SELECT o.id,o.folio,o.monto_clp,v.medio,COALESCE(pa.id,0),`+estadoVentaPresencialSQL+`,
		COALESCE(pa.canal='simulado',0),CASE WHEN pa.canal='flow' AND o.estado='emitida' AND o.solicitud_id IS NULL THEN pa.observaciones END,
		CASE WHEN b.saldo_clp=0 AND o.estado NOT IN ('anulada','vencida') AND COALESCE(r.estado,'')<>'revocado' THEN q.token END
		FROM ventas_presenciales_aridos v JOIN ordenes_pago_aridos o ON o.id=v.orden_id
		JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
		LEFT JOIN pagos_aridos pa ON pa.id=(SELECT p.id FROM pagos_aridos p WHERE p.orden_id=o.id ORDER BY (p.estado='confirmado') DESC,p.id DESC LIMIT 1)
		LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id LEFT JOIN retiros_aridos r ON r.id=q.retiro_id
		WHERE `+columna+`=? AND (?=0 OR pa.canal='simulado')`, clave, modoPruebas).
		Scan(&venta.OrdenID, &venta.Folio, &venta.Total, &venta.Medio, &venta.PagoID, &venta.Estado, &venta.Simulado, &enlace, &token)
	if err != nil {
		return venta, err
	}
	if venta.Estado == "pendiente" && enlace.Valid && enlaceCheckoutFlowValido(enlace.String) {
		venta.URLPago = enlace.String
	}
	if venta.Estado == "confirmado" {
		venta.Token = token.String
	}
	return venta, nil
}

func (s *Servidor) consultarVentaPresencial(w http.ResponseWriter, r *http.Request) {
	folio := strings.TrimSpace(r.PathValue("folio"))
	if !strings.HasPrefix(folio, "AR-") || len(folio) > 64 {
		s.errorFlujo(w, sql.ErrNoRows)
		return
	}
	resultado, err := leerVentaPresencial(r.Context(), s.db, "o.folio", folio, s.modoPruebas)
	if !s.compraDirecta {
		resultado.URLPago = ""
	}
	if tablaMySQLNoExiste(err) {
		err = sql.ErrNoRows
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"resultado": resultado})
}
