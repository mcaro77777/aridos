package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
)

type consultaCompraDirecta interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type clienteFlow func(context.Context, string, string, url.Values) (datosFlow, error)

type intentoCompraFlow struct {
	folio    string
	correo   string
	cotizado int64
}

func obtenerCuentaCompraFlow(ctx context.Context, db consultaCompraDirecta) (int64, error) {
	consulta := "SELECT COALESCE(MIN(id),0),COUNT(*) FROM cuentas_recaudadoras WHERE activa=1 AND admite_flow=1 AND codigo<>?"
	argumentos := []any{codigoCuentaCompraPrueba}
	if codigo := strings.TrimSpace(os.Getenv("ARIDOS_CUENTA_FLOW")); codigo != "" {
		consulta += " AND codigo=?"
		argumentos = append(argumentos, codigo)
	}
	var id, cantidad int64
	if err := db.QueryRowContext(ctx, consulta, argumentos...).Scan(&id, &cantidad); err != nil {
		return 0, err
	}
	if cantidad != 1 {
		return 0, conflicto("El comercio debe configurar una cuenta recaudadora habilitada para el pago en línea")
	}
	return id, nil
}

func (s *Servidor) compraDirectaActiva(ctx context.Context) bool {
	if !s.compraDirecta || s.usaPagoSimulado() || !flowConfigurado() {
		return false
	}
	if _, err := s.origenCheckoutFlow(); err != nil {
		return false
	}
	if _, err := cargarCorreoCompraProduccion(); err != nil {
		return false
	}
	if _, err := obtenerCuentaCompraFlow(ctx, s.db); err != nil {
		return false
	}
	return s.esquemaCompraDirectaListo(ctx, false)
}

// Las compras pagadas dependen del RUT persistido, la ficha QR y la cola de correo.
func (s *Servidor) esquemaCompraDirectaListo(ctx context.Context, simulado bool) bool {
	consulta := `SELECT
		EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='compras_directas_aridos' AND column_name='rut')
		AND (SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE() AND table_name IN ('control_retiros_aridos','correos_compra_aridos','entregas_retiro_qr_aridos'))=3`
	if simulado {
		consulta += `
		AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='pagos_aridos' AND column_name='canal' AND LOCATE('''simulado''',column_type)>0)`
	}
	var esquemaListo bool
	err := s.db.QueryRowContext(ctx, consulta).Scan(&esquemaListo)
	return err == nil && esquemaListo
}

func erroresCompraDirectaNoAplicable(err error) bool {
	var mysqlErr *mysql.MySQLError
	return errors.Is(err, sql.ErrNoRows) || tablaMySQLNoExiste(err) || errors.As(err, &mysqlErr) && mysqlErr.Number == 1054
}

func esCompraDirecta(ctx context.Context, db consultaCompraDirecta, ordenID int64) (bool, error) {
	var directa bool
	err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM compras_directas_aridos WHERE orden_id=?)`, ordenID).Scan(&directa)
	if tablaMySQLNoExiste(err) {
		return false, nil
	}
	return directa, err
}

func leerResultadoCompraFlow(ctx context.Context, db consultaCompraDirecta, p perfil, ordenID int64) (resultadoCompraDirecta, error) {
	resultado := resultadoCompraDirecta{resultadoPagoSimulado: resultadoPagoSimulado{OrdenID: ordenID}}
	var enlace, token sql.NullString
	err := db.QueryRowContext(ctx, `SELECT o.folio,o.monto_clp,COALESCE(pa.id,0),COALESCE(pa.estado,'pendiente'),
		CASE WHEN o.estado='emitida' AND o.solicitud_id IS NULL THEN pa.observaciones END,qr.token
		FROM compras_directas_aridos cd JOIN ordenes_pago_aridos o ON o.id=cd.orden_id
		LEFT JOIN pagos_aridos pa ON pa.id=(SELECT pago.id FROM pagos_aridos pago WHERE pago.orden_id=o.id AND pago.canal='flow'
			ORDER BY (pago.estado='confirmado') DESC,pago.id DESC LIMIT 1)
		LEFT JOIN control_retiros_aridos qr ON qr.orden_id=o.id AND qr.simulado=0 WHERE cd.orden_id=? AND cd.usuario_id=?`, ordenID, p.ID).
		Scan(&resultado.Folio, &resultado.Total, &resultado.PagoID, &resultado.Estado, &enlace, &token)
	if err != nil {
		return resultado, err
	}
	if resultado.Estado == "pendiente" && enlace.Valid && enlaceCheckoutFlowValido(enlace.String) {
		resultado.URLPago = enlace.String
	}
	if resultado.Estado == "confirmado" {
		resultado.Token = token.String
	}
	return resultado, nil
}

func (s *Servidor) reservarIntentoCompraFlow(ctx context.Context, p perfil, ordenID int64, reintentar bool, tarjeta string) (resultadoCompraDirecta, *intentoCompraFlow, error) {
	var resultado resultadoCompraDirecta
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return resultado, nil, err
	}
	defer tx.Rollback()
	o, err := leerOrden(ctx, tx, ordenID)
	if err != nil {
		return resultado, nil, err
	}
	if o.cuentaSimulada {
		return resultado, nil, conflicto("Esta orden corresponde a un pago de prueba")
	}
	intento := &intentoCompraFlow{}
	if tarjeta != "" {
		if !p.permite("mop") {
			return resultado, nil, errSinPermiso
		}
		err = tx.QueryRowContext(ctx, `SELECT correo FROM ventas_presenciales_aridos WHERE orden_id=? AND medio='tarjeta'`, ordenID).Scan(&intento.correo)
	} else {
		err = accesoCliente(ctx, tx, p, o.cliente)
	}
	if err != nil {
		return resultado, nil, err
	}
	resultado, err = leerResultadoCompraFlow(ctx, tx, p, ordenID)
	if err != nil {
		return resultado, nil, err
	}
	if resultado.PagoID > 0 && !(reintentar && resultado.Estado == "rechazado") {
		return resultado, nil, nil
	}
	if !flowConfigurado() {
		return resultado, nil, conflicto("El pago en línea aún no está disponible")
	}
	if _, err = cargarCorreoCompraProduccion(); err != nil {
		return resultado, nil, conflicto("El pago en línea aún no está disponible")
	}
	var habilitada bool
	if err = tx.QueryRowContext(ctx, "SELECT activa AND admite_flow FROM cuentas_recaudadoras WHERE id=?", o.cuenta).Scan(&habilitada); err != nil {
		return resultado, nil, err
	}
	saldo, err := saldoFlujo(ctx, tx, ordenID)
	if err != nil {
		return resultado, nil, err
	}
	if !habilitada || o.estado != "emitida" || o.solicitud.Valid || saldo != o.monto {
		return resultado, nil, conflicto("La compra ya no está habilitada para iniciar el pago en línea")
	}
	var otroPago bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pagos_aridos WHERE orden_id=? AND estado IN ('pendiente','en_revision','confirmado'))`, ordenID).Scan(&otroPago); err != nil {
		return resultado, nil, err
	}
	if otroPago {
		return resultado, nil, conflicto("La compra ya tiene un pago que se está procesando")
	}
	intento.cotizado = saldo
	if tarjeta == "" {
		if err = tx.QueryRowContext(ctx, `SELECT correo FROM usuarios WHERE id=? AND activo=1`, p.ID).Scan(&intento.correo); err != nil {
			return resultado, nil, err
		}
	}
	if !correoValido(intento.correo) {
		return resultado, nil, conflicto("Se necesita un correo válido para recibir el comprobante")
	}
	intento.folio, err = folioFlujo("ARIDOS")
	if err != nil {
		return resultado, nil, err
	}
	resultado.PagoID, err = insertarID(ctx, tx, `INSERT INTO pagos_aridos(orden_id,cuenta_recaudadora_id,canal,monto_clp,folio_cobro,creado_por)
		VALUES(?,?,'flow',?,?,?)`, ordenID, o.cuenta, saldo, intento.folio, p.ID)
	if err == nil {
		err = auditarAccionFlujo(ctx, tx, p.ID, resultado.PagoID, "pago", "iniciar-flow", nil)
	}
	if err == nil {
		err = tx.Commit()
	}
	resultado.Estado = "pendiente"
	return resultado, intento, err
}

func (s *Servidor) iniciarPagoCompraDirecta(ctx context.Context, p perfil, ordenID int64, llamar clienteFlow, reintentar bool) (resultadoCompraDirecta, error) {
	return s.iniciarPagoCompraFlow(ctx, p, ordenID, llamar, reintentar, "")
}

func (s *Servidor) iniciarPagoCompraFlow(ctx context.Context, p perfil, ordenID int64, llamar clienteFlow, reintentar bool, tarjeta string) (resultadoCompraDirecta, error) {
	if s.usaPagoSimulado() {
		return resultadoCompraDirecta{}, conflicto("La compra en línea usa actualmente la tarjeta de prueba")
	}
	origen, err := s.origenCheckoutFlow()
	if err != nil {
		return resultadoCompraDirecta{}, err
	}
	resultado, intento, err := s.reservarIntentoCompraFlow(ctx, p, ordenID, reintentar, tarjeta)
	if err != nil || intento == nil {
		return resultado, err
	}
	// La referencia se confirma en MySQL antes de invocar al proveedor. Si se pierde
	// la respuesta, un reintento no crea otra orden de cobro para esa compra.
	retorno := origen.JoinPath("api", "flow", "retorno")
	datosRetorno := url.Values{"folio": {resultado.Folio}}
	if tarjeta != "" {
		datosRetorno.Set("venta", "mop")
	}
	retorno.RawQuery = datosRetorno.Encode()
	parametros := url.Values{
		"commerceOrder": {intento.folio}, "subject": {"Compra de áridos " + resultado.Folio},
		"currency": {"CLP"}, "amount": {strconv.FormatInt(intento.cotizado, 10)}, "email": {intento.correo},
		"urlConfirmation": {origen.JoinPath("api", "flow", "confirmacion").String()}, "urlReturn": {retorno.String()},
	}
	if tarjeta != "" {
		parametros.Set("paymentMethod", tarjeta)
	}
	datos, err := llamar(ctx, "POST", "payment/create", parametros)
	if err != nil {
		s.registrarErrorInicioFlow(resultado.PagoID, err)
		return resultado, nil
	}
	enlace, err := prepararEnlaceFlow(datos)
	if err != nil {
		s.registrarErrorInicioFlow(resultado.PagoID, err)
		return resultado, nil
	}
	externo := strconv.FormatInt(datos.FlowOrder, 10)
	if _, err = s.db.ExecContext(ctx, `UPDATE pagos_aridos SET orden_flow=?,observaciones=IF(estado='pendiente',?,observaciones)
		WHERE id=? AND (orden_flow IS NULL OR orden_flow=?)`, externo, enlace, resultado.PagoID, externo); err != nil {
		s.registrarErrorInicioFlow(resultado.PagoID, err)
		return resultado, nil
	}
	return leerResultadoCompraFlow(ctx, s.db, p, ordenID)
}

func (s *Servidor) registrarErrorInicioFlow(pagoID int64, err error) {
	if s.logger != nil {
		s.logger.Warn("Estado del inicio de pago pendiente de verificar", "pagoId", pagoID, "tipoError", fmt.Sprintf("%T", err))
	}
}
