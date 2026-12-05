package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
)

type filaVentaMOP struct {
	Folio       string    `json:"folio"`
	Cliente     string    `json:"cliente"`
	MontoClp    int64     `json:"montoClp"`
	Simulado    bool      `json:"simulado"`
	Presencial  bool      `json:"presencial"`
	Estado      string    `json:"estado"`
	Planta      *string   `json:"planta"`
	PagadoEn    time.Time `json:"pagadoEn"`
	Comprobante *string   `json:"comprobante"`
	Token       *string   `json:"token,omitempty"`
}

type filaVentaConContactoMOP struct {
	filaVentaMOP
	RUT                 *string `json:"rut"`
	Celular             *string `json:"celular"`
	Correo              *string `json:"correo"`
	FechaRetiro         *string `json:"fechaRetiro"`
	CompradoM3          float64 `json:"compradoM3"`
	EntregadoM3         float64 `json:"entregadoM3"`
	PorcentajeEntregado int64   `json:"porcentajeEntregado"`
	EstadoEntrega       string  `json:"estadoEntrega"`
}

type paginaVentasMOP struct {
	Filas []filaVentaConContactoMOP `json:"filas"`
	Total int64                     `json:"total"`
}

type filtrosVentasMOP struct {
	buscar, folio, cliente, rut, celular, correo, estado, planta, fecha, fechaRetiro string
	orden, direccion, estadoEntrega, etapa                                           string
	monto, avance                                                                    *int64
	simulado                                                                         *bool
	offset, limite, materialID                                                       int64
	ampliada                                                                         bool
}

type esquemaVentasMOP struct{ directas, presenciales, rutDirecto bool }

const desdeVentasMOP = ` FROM ordenes_pago_aridos o
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
JOIN pedidos_aridos pe ON pe.id=c.pedido_id
JOIN solicitantes s ON s.id=pe.solicitante_id
JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id
LEFT JOIN retiros_aridos r ON r.id=q.retiro_id
LEFT JOIN plantas p ON p.id=q.planta_id`

const enlaceCompraDirectaVentasMOP = `
LEFT JOIN compras_directas_aridos d ON d.orden_id=o.id
LEFT JOIN usuarios comprador ON comprador.id=d.usuario_id
LEFT JOIN pagos_aridos pa ON pa.id=(SELECT p0.id FROM pagos_aridos p0
    WHERE p0.orden_id=o.id ORDER BY (p0.estado='confirmado') DESC,p0.id DESC LIMIT 1)`

const enlaceAvanceVentasMOP = `
JOIN LATERAL (SELECT COALESCE(SUM(l.cantidad_m3),0) AS m3
    FROM cotizaciones_aridos_materiales l WHERE l.cotizacion_id=o.cotizacion_id) comprados ON TRUE
JOIN LATERAL (SELECT COALESCE(SUM(a.entregado_m3),0) AS m3
    FROM reservas_aridos a WHERE a.retiro_id=q.retiro_id) entregados ON TRUE`

// Una cotización tiene una sola línea por material. El JOIN descarta las ventas
// de otros áridos y limita los volúmenes de la fila al material consultado.
const enlaceAvanceMaterialMOP = `
JOIN LATERAL (SELECT l.cantidad_m3 AS m3,l.material_id FROM cotizaciones_aridos_materiales l
    WHERE l.cotizacion_id=o.cotizacion_id AND l.material_id=?) comprados ON TRUE
JOIN LATERAL (SELECT COALESCE(SUM(a.entregado_m3),0) AS m3 FROM reservas_aridos a
    WHERE a.retiro_id=q.retiro_id AND a.material_id=comprados.material_id) entregados ON TRUE`

const avanceVentasMOP = `CASE WHEN entregados.m3<=0 OR comprados.m3<=0 THEN 0
    WHEN entregados.m3>=comprados.m3 THEN 100
    ELSE GREATEST(1,LEAST(99,ROUND(100*entregados.m3/comprados.m3,0))) END`

const estadoEntregaVentasMOP = `CASE WHEN entregados.m3<=0 OR comprados.m3<=0 THEN 'sin_entrega'
    WHEN entregados.m3>=comprados.m3 THEN 'completa' ELSE 'parcial' END`

const ordenEstadoEntregaVentasMOP = `CASE WHEN entregados.m3<=0 OR comprados.m3<=0 THEN 0
    WHEN entregados.m3>=comprados.m3 THEN 2 ELSE 1 END`

const correoPedidoVentaSQL = `CASE WHEN TRIM(pe.contacto) REGEXP '^[^[:space:]@]+@[^[:space:]@]+$' THEN TRIM(pe.contacto) END`
const celularPedidoVentaSQL = `CASE WHEN TRIM(pe.contacto) REGEXP '^[+0-9() .-]+$' AND
    CHAR_LENGTH(REGEXP_REPLACE(pe.contacto,'[^0-9]','')) BETWEEN 7 AND 15 THEN TRIM(pe.contacto) END`

const estadoVentaPresencialSQL = `CASE WHEN o.estado IN ('anulada','vencida') THEN 'anulado'
    WHEN pa.estado='confirmado' AND b.saldo_clp<>0 THEN 'en_revision'
    ELSE COALESCE(pa.estado,'pendiente') END`

func origenConsultaVentasMOP(directas bool) (desde, estado, simulado, donde string) {
	const soloVentasAnteriores = " AND NOT EXISTS(SELECT 1 FROM cuentas_recaudadoras caja WHERE caja.id=o.cuenta_recaudadora_id AND caja.codigo='" + cuentaCajaTramites + "')"
	if !directas {
		return desdeRetiroQR, estadoRetiroQR, "q.simulado", " WHERE (?=0 OR q.simulado=1)" + soloVentasAnteriores
	}
	desde = desdeVentasMOP + enlaceCompraDirectaVentasMOP
	estado = "CASE WHEN q.token IS NOT NULL THEN " + estadoRetiroQR + " ELSE " + estadoVentaPresencialSQL + " END"
	simulado = "COALESCE(q.simulado,pa.canal='simulado',0)"
	donde = " WHERE (q.token IS NOT NULL OR d.orden_id IS NOT NULL) AND (?=0 OR " + simulado + "=1)" + soloVentasAnteriores
	return
}

func (s *Servidor) listarVentasMOP(w http.ResponseWriter, r *http.Request) {
	filtros, campoInvalido := leerFiltrosVentasMOP(r.URL.Query())
	if campoInvalido != "" {
		if campoInvalido == "buscar" {
			escribirError(w, http.StatusBadRequest, "busqueda_invalida", "La búsqueda admite hasta 254 caracteres", nil)
		} else {
			escribirError(w, http.StatusBadRequest, "filtro_invalido", "Revisa el filtro de ventas «"+campoInvalido+"»", nil)
		}
		return
	}

	// En instalaciones previas, las compras con QR se pueden consultar aunque falten las tablas más nuevas.
	var datos paginaVentasMOP
	var err error
	for _, esquema := range []esquemaVentasMOP{{true, true, true}, {true, false, true}, {}} {
		datos, err = s.consultarPaginaVentasMOP(r.Context(), filtros, esquema)
		if !tablaMySQLNoExiste(err) {
			break
		}
	}
	if tablaMySQLNoExiste(err) {
		datos, err = paginaVentasMOP{Filas: []filaVentaConContactoMOP{}}, nil
	}

	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if filtros.ampliada {
		escribirJSON(w, http.StatusOK, datos)
		return
	}
	escribirJSON(w, http.StatusOK, map[string]any{"filas": datos.filasSinContacto()})
}

func (p paginaVentasMOP) filasSinContacto() []filaVentaMOP {
	filas := make([]filaVentaMOP, 0, len(p.Filas))
	for _, fila := range p.Filas {
		filas = append(filas, fila.filaVentaMOP)
	}
	return filas
}

func (s *Servidor) ventasMOP(ctx context.Context, buscar string, incluirPresenciales bool) ([]filaVentaMOP, error) {
	filtros := filtrosVentasMOP{buscar: buscar, limite: 50, orden: "fecha", direccion: "DESC"}
	datos, err := s.consultarPaginaVentasMOP(ctx, filtros, esquemaVentasMOP{incluirPresenciales, incluirPresenciales, incluirPresenciales})
	return datos.filasSinContacto(), err
}

func leerFiltrosVentasMOP(parametros url.Values) (filtrosVentasMOP, string) {
	f := filtrosVentasMOP{limite: 50, orden: "fecha", direccion: "DESC"}
	for _, campo := range []struct {
		nombre  string
		destino *string
	}{
		{"buscar", &f.buscar}, {"folio", &f.folio}, {"cliente", &f.cliente}, {"rut", &f.rut}, {"celular", &f.celular},
		{"correo", &f.correo}, {"estado", &f.estado}, {"planta", &f.planta}, {"fecha", &f.fecha}, {"fechaRetiro", &f.fechaRetiro},
		{"estadoEntrega", &f.estadoEntrega}, {"etapa", &f.etapa},
	} {
		valor := strings.TrimSpace(parametros.Get(campo.nombre))
		if utf8.RuneCountInString(valor) > 254 {
			return f, campo.nombre
		}
		*campo.destino = valor
		f.ampliada = f.ampliada || (campo.nombre != "buscar" && parametros.Has(campo.nombre))
	}

	if f.fecha != "" && !fechaValida(f.fecha) {
		return f, "fecha"
	}
	if f.fechaRetiro != "" && !fechaValida(f.fechaRetiro) {
		return f, "fechaRetiro"
	}
	if f.estadoEntrega != "" && f.estadoEntrega != "sin_entrega" && f.estadoEntrega != "parcial" && f.estadoEntrega != "completa" {
		return f, "estadoEntrega"
	}
	if f.etapa != "" && condicionEtapaResumenMOP(f.etapa, "estado", "retiro_id") == "" {
		return f, "etapa"
	}
	if parametros.Has("simulado") {
		indicador := parametros.Get("simulado")
		if indicador != "0" && indicador != "1" {
			return f, "simulado"
		}
		simulado := indicador == "1"
		f.simulado, f.ampliada = &simulado, true
	}
	for _, rango := range []struct {
		nombre         string
		destino        *int64
		minimo, maximo int64
	}{{"offset", &f.offset, 0, 1<<31 - 1}, {"limite", &f.limite, 1, 100}, {"materialId", &f.materialID, 1, 1<<63 - 1}} {
		if !parametros.Has(rango.nombre) {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(parametros.Get(rango.nombre)), 10, 64)
		if err != nil || n < rango.minimo || n > rango.maximo {
			return f, rango.nombre
		}
		*rango.destino = n
		f.ampliada = true
	}

	if monto := strings.TrimSpace(parametros.Get("monto")); monto != "" {
		limpio := strings.NewReplacer(".", "", " ", "").Replace(strings.TrimPrefix(monto, "$"))
		n, err := strconv.ParseInt(limpio, 10, 64)
		if err != nil || n < 0 {
			return f, "monto"
		}
		f.monto = &n
		f.ampliada = true
	}
	if avance := strings.TrimSpace(parametros.Get("avance")); avance != "" {
		n, err := strconv.ParseInt(avance, 10, 64)
		if err != nil || n < 0 || n > 100 {
			return f, "avance"
		}
		f.avance, f.ampliada = &n, true
	}
	if orden := strings.TrimSpace(parametros.Get("orden")); orden != "" {
		switch orden {
		case "fecha", "fechaRetiro", "folio", "cliente", "estado", "planta", "monto", "rut", "celular", "correo", "avance", "estadoEntrega":
			f.orden, f.ampliada = orden, true
		default:
			return f, "orden"
		}
	}
	if direccion := strings.ToUpper(strings.TrimSpace(parametros.Get("direccion"))); direccion != "" {
		if direccion != "ASC" && direccion != "DESC" {
			return f, "direccion"
		}
		f.direccion, f.ampliada = direccion, true
	}
	return f, ""
}

func (s *Servidor) consultarPaginaVentasMOP(ctx context.Context, f filtrosVentasMOP, esquema esquemaVentasMOP) (paginaVentasMOP, error) {
	conFechaRetiro := f.ampliada
	for {
		pagina, err := s.leerPaginaVentasMOP(ctx, f, esquema, conFechaRetiro)
		var errorMySQL *mysql.MySQLError
		switch {
		case conFechaRetiro && columnaFechaRetiroFalta(err):
			conFechaRetiro = false
		case esquema.rutDirecto && errors.As(err, &errorMySQL) && errorMySQL.Number == 1054 && strings.Contains(errorMySQL.Message, "'d.rut'"):
			esquema.rutDirecto = false
		default:
			return pagina, err
		}
	}
}

func (s *Servidor) leerPaginaVentasMOP(ctx context.Context, f filtrosVentasMOP, esquema esquemaVentasMOP, conFechaRetiro bool) (paginaVentasMOP, error) {
	desde, estado, simulado, donde := origenConsultaVentasMOP(esquema.directas)
	nombre, fecha, presencial := "s.nombre", "q.creado_en", "0"
	rut, correo, celular := "q.rut", correoPedidoVentaSQL, celularPedidoVentaSQL
	if esquema.directas {
		fecha = "COALESCE(q.creado_en,pa.pagado_en,o.emitida_en)"
		correo = "COALESCE(" + correo + ",CASE WHEN pe.origen='portal' THEN comprador.correo END)"
	}
	if esquema.rutDirecto {
		rut = "COALESCE(q.rut,d.rut)"
	}
	if esquema.presenciales {
		desde += enlaceRetiroPresencialSQL + " LEFT JOIN clientes_presenciales_aridos cp ON cp.solicitante_id=s.id AND vp.orden_id IS NOT NULL"
		nombre, presencial = nombreRetiroPresencialSQL, "vp.orden_id IS NOT NULL"
		rut = "COALESCE(" + rut + ",cp.rut)"
		correo = "COALESCE(NULLIF(vp.correo,'')," + correo + ")"
		celular = "COALESCE(NULLIF(vp.celular,'')," + celular + ")"
	}
	avance, estadoEntrega, ordenEstadoEntrega := "0", "'sin_entrega'", "0"
	comprado, entregado := "0", "0"
	var args []any
	if f.ampliada {
		if f.materialID > 0 {
			desde += enlaceAvanceMaterialMOP
			args = append(args, f.materialID)
		} else {
			desde += enlaceAvanceVentasMOP
		}
		comprado, entregado = "comprados.m3", "entregados.m3"
		avance, estadoEntrega, ordenEstadoEntrega = avanceVentasMOP, estadoEntregaVentasMOP, ordenEstadoEntregaVentasMOP
	}
	base := desde + donde
	args = append(args, s.modoPruebas)
	agregar := func(condicion string, valores ...any) {
		base += " AND " + condicion
		args = append(args, valores...)
	}
	if f.buscar != "" {
		condicion, valores := buscarTextoVentaMOP(f.buscar, nombre, rut, correo, celular, true)
		agregar(condicion, valores...)
	}
	if f.folio != "" {
		condicion, valores := condicionFolioVentasMOP(f.folio)
		agregar(condicion, valores...)
	}
	if f.cliente != "" {
		condicion, valores := buscarTextoVentaMOP(f.cliente, nombre, rut, correo, celular, false)
		agregar(condicion, valores...)
	}
	if f.rut != "" {
		if normalizado, valido := normalizarRUTRetiro(f.rut); valido {
			agregar(rut+"=?", normalizado)
		} else {
			parcial := strings.NewReplacer(".", "", "-", "", " ", "").Replace(strings.ToUpper(f.rut))
			if parcial == "" {
				agregar("FALSE")
			} else {
				agregar(mascaraVentaMOP("REPLACE("+rut+",'-','')"), comodinesVentaMOP(parcial))
			}
		}
	}
	if f.celular != "" {
		if digitos := digitosTelefonoVenta(f.celular); digitos != "" {
			if len(digitos) == 11 {
				digitos = strings.TrimPrefix(digitos, "56")
			}
			agregar(mascaraVentaMOP(celularSinFormatoSQL(celular)), comodinesVentaMOP(digitos))
		} else {
			agregar("FALSE")
		}
	}
	if f.correo != "" {
		agregar(mascaraVentaMOP(correo), comodinesVentaMOP(f.correo))
	}
	if f.estado != "" {
		agregar(estado+"=?", f.estado)
	}
	if f.etapa != "" {
		agregar(condicionEtapaResumenMOP(f.etapa, estado, "q.retiro_id"))
	}
	if f.simulado != nil {
		agregar(simulado+"=?", *f.simulado)
	}
	planta := "COALESCE(p.nombre,'Por asignar')"
	if f.planta != "" {
		agregar(mascaraVentaMOP(planta), comodinesVentaMOP(f.planta))
	}
	if f.monto != nil {
		agregar("o.monto_clp=?", *f.monto)
	}
	if f.fecha != "" {
		agregar("("+fecha+">=? AND "+fecha+"<DATE_ADD(?,INTERVAL 1 DAY))", f.fecha, f.fecha)
	}
	fechaRetiro, campoFechaRetiro, ordenFechaRetiro := "NULL", "NULL", fecha
	if conFechaRetiro {
		fechaRetiro, campoFechaRetiro = fechaRetiroSQL, "q.fecha_retiro"
		ordenFechaRetiro = campoFechaRetiro
	}
	if f.fechaRetiro != "" {
		agregar(campoFechaRetiro+"=?", f.fechaRetiro)
	}
	if f.avance != nil {
		agregar("("+avance+")=?", *f.avance)
	}
	if f.estadoEntrega != "" {
		agregar("("+estadoEntrega+")=?", f.estadoEntrega)
	}

	columnasOrdenables := map[string]string{"folio": "o.folio", "cliente": textoVentaMOP(nombre), "estado": estado, "planta": planta,
		"monto": "o.monto_clp", "fecha": fecha, "fechaRetiro": ordenFechaRetiro, "rut": rut, "celular": celularSinFormatoSQL(celular), "correo": textoVentaMOP(correo),
		"avance": avance, "estadoEntrega": ordenEstadoEntrega}
	orden := columnasOrdenables[f.orden] + " " + f.direccion
	if f.orden == "fechaRetiro" && conFechaRetiro {
		orden = "q.fecha_retiro IS NULL ASC," + orden
	}
	consulta := "SELECT o.folio," + nombre + ",o.monto_clp," + simulado + "," + presencial + "," + estado +
		",p.nombre," + fecha + ",q.comprobante_folio,q.token," + rut + "," + celular + "," + correo + "," + fechaRetiro +
		"," + comprado + "," + entregado + ",CAST(" + avance + " AS UNSIGNED)," + estadoEntrega + ",COUNT(*) OVER ()" + base +
		" ORDER BY " + orden + ",o.id DESC LIMIT ? OFFSET ?"

	// Si el conjunto cambió antes de pedir otro bloque, una página vacía aún debe informar el total.
	pagina := paginaVentasMOP{Filas: []filaVentaConContactoMOP{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return pagina, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, consulta, append(args, f.limite, f.offset)...)
	if err != nil {
		return pagina, err
	}
	defer rows.Close()
	for rows.Next() {
		var fila filaVentaConContactoMOP
		if err := rows.Scan(&fila.Folio, &fila.Cliente, &fila.MontoClp, &fila.Simulado, &fila.Presencial, &fila.Estado,
			&fila.Planta, &fila.PagadoEn, &fila.Comprobante, &fila.Token, &fila.RUT, &fila.Celular, &fila.Correo, &fila.FechaRetiro,
			&fila.CompradoM3, &fila.EntregadoM3, &fila.PorcentajeEntregado, &fila.EstadoEntrega, &pagina.Total); err != nil {
			return pagina, err
		}
		switch fila.Estado {
		case "pendiente_validacion", "autorizado", "cerrado":
		default:
			fila.Token = nil
		}
		pagina.Filas = append(pagina.Filas, fila)
	}
	if err := rows.Err(); err != nil {
		return pagina, err
	}
	if len(pagina.Filas) == 0 && f.offset > 0 {
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*)"+base, args...).Scan(&pagina.Total); err != nil {
			return pagina, err
		}
	}
	return pagina, tx.Commit()
}

func condicionFolioVentasMOP(buscar string) (string, []any) {
	if ruta, err := url.Parse(buscar); err == nil {
		if token, tienePrefijo := strings.CutPrefix(ruta.Path, "/retiro/"); tienePrefijo && tokenValidoRetiroQR(token) {
			buscar = token
		}
	}
	if tokenValidoRetiroQR(buscar) {
		return "q.token=?", []any{buscar}
	}
	valor := comodinesVentaMOP(buscar)
	return "(" + mascaraVentaMOP("o.folio") + " OR " + mascaraVentaMOP("q.comprobante_folio") + ")", []any{valor, valor}
}

func buscarTextoVentaMOP(buscar, nombre, rut, correo, celular string, incluirFolio bool) (string, []any) {
	valor := comodinesVentaMOP(buscar)
	condiciones := []string{mascaraVentaMOP(nombre), mascaraVentaMOP(correo), mascaraVentaMOP("pe.contacto")}
	args := []any{valor, valor, valor}
	if incluirFolio {
		condicion, valores := condicionFolioVentasMOP(buscar)
		if condicion == "q.token=?" {
			return condicion, valores
		}
		condiciones = append(condiciones, condicion)
		args = append(args, valores...)
	}
	if normalizado, valido := normalizarRUTRetiro(buscar); valido {
		condiciones = append(condiciones, rut+"=?")
		args = append(args, normalizado)
	}
	if telefono, alternativo := telefonosBusquedaVenta(buscar); telefono != "" {
		condiciones = append(condiciones, celularSinFormatoSQL(celular)+" IN (?,?)")
		args = append(args, telefono, alternativo)
	}
	return "(" + strings.Join(condiciones, " OR ") + ")", args
}

func mascaraVentaMOP(columna string) string {
	return textoVentaMOP(columna) + " LIKE ? ESCAPE '!'"
}

func textoVentaMOP(columna string) string {
	return "CONVERT(" + columna + " USING utf8mb4) COLLATE utf8mb4_0900_ai_ci"
}

func celularSinFormatoSQL(columna string) string {
	return "REGEXP_REPLACE(" + textoVentaMOP(columna) + ",'[^0-9]','')"
}

func comodinesVentaMOP(valor string) string {
	return "%" + escaparBusquedaFlujo.Replace(valor) + "%"
}

func digitosTelefonoVenta(buscar string) string {
	var digitos strings.Builder
	for _, c := range buscar {
		if c >= '0' && c <= '9' {
			digitos.WriteByte(byte(c))
		} else if !strings.ContainsRune("+ ().-", c) {
			return ""
		}
	}
	return digitos.String()
}

func telefonosBusquedaVenta(buscar string) (string, string) {
	telefono := digitosTelefonoVenta(buscar)
	switch {
	case len(telefono) < 7 || len(telefono) > 15:
		return "", ""
	case len(telefono) == 9:
		return telefono, "56" + telefono
	case len(telefono) == 11 && strings.HasPrefix(telefono, "56"):
		return telefono, telefono[2:]
	default:
		return telefono, telefono
	}
}
