package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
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

const desdeVentasMOP = ` FROM ordenes_pago_aridos o
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
JOIN pedidos_aridos pe ON pe.id=c.pedido_id
JOIN solicitantes s ON s.id=pe.solicitante_id
JOIN vista_saldo_cobro_aridos b ON b.orden_id=o.id
LEFT JOIN control_retiros_aridos q ON q.orden_id=o.id
LEFT JOIN retiros_aridos r ON r.id=q.retiro_id
LEFT JOIN plantas p ON p.id=q.planta_id` + enlaceRetiroPresencialSQL + `
LEFT JOIN compras_directas_aridos d ON d.orden_id=o.id
LEFT JOIN pagos_aridos pa ON pa.id=(SELECT p0.id FROM pagos_aridos p0
    WHERE p0.orden_id=o.id ORDER BY (p0.estado='confirmado') DESC,p0.id DESC LIMIT 1)`

const estadoVentaPresencialSQL = `CASE WHEN o.estado IN ('anulada','vencida') THEN 'anulado'
    WHEN pa.estado='confirmado' AND b.saldo_clp<>0 THEN 'en_revision'
    ELSE COALESCE(pa.estado,'pendiente') END`

func (s *Servidor) listarVentasMOP(w http.ResponseWriter, r *http.Request) {
	buscar := strings.TrimSpace(r.URL.Query().Get("buscar"))
	if utf8.RuneCountInString(buscar) > 254 {
		escribirError(w, http.StatusBadRequest, "busqueda_invalida", "La búsqueda admite hasta 254 caracteres", nil)
		return
	}
	filas, err := s.ventasMOP(r.Context(), buscar, true)
	if tablaMySQLNoExiste(err) {
		filas, err = s.ventasMOP(r.Context(), buscar, false)
	}
	if tablaMySQLNoExiste(err) {
		filas, err = []filaVentaMOP{}, nil
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, map[string]any{"filas": filas})
}

func (s *Servidor) ventasMOP(ctx context.Context, buscar string, incluirPresenciales bool) ([]filaVentaMOP, error) {
	desde, nombre := desdeRetiroQR, "s.nombre"
	fecha, simulado, presencial, estado := "q.creado_en", "q.simulado", "0", estadoRetiroQR
	donde := " WHERE (?=0 OR q.simulado=1)"
	if incluirPresenciales {
		desde, nombre = desdeVentasMOP, nombreRetiroPresencialSQL
		fecha = "COALESCE(q.creado_en,pa.pagado_en,o.emitida_en)"
		simulado, presencial = "COALESCE(q.simulado,pa.canal='simulado',0)", "vp.orden_id IS NOT NULL"
		estado = "CASE WHEN q.token IS NOT NULL THEN " + estadoRetiroQR + " ELSE " + estadoVentaPresencialSQL + " END"
		donde = " WHERE (q.token IS NOT NULL OR d.orden_id IS NOT NULL) AND (?=0 OR " + simulado + "=1)"
	}
	filtro, valores := filtroVentasMOP(buscar, nombre, incluirPresenciales)
	consulta := "SELECT o.folio," + nombre + ",o.monto_clp," + simulado + "," + presencial + "," + estado +
		",p.nombre," + fecha + ",q.comprobante_folio,q.token" + desde + donde + filtro +
		" ORDER BY " + fecha + " DESC,o.id DESC LIMIT 50"
	args := append([]any{s.modoPruebas}, valores...)
	rows, err := s.db.QueryContext(ctx, consulta, args...)
	var errorMySQL *mysql.MySQLError
	if errors.As(err, &errorMySQL) && errorMySQL.Number == 1054 && strings.Contains(errorMySQL.Message, "'d.rut'") {
		// Las instalaciones anteriores solo guardaban el RUT al confirmar el pago.
		rows, err = s.db.QueryContext(ctx, strings.Replace(consulta, "COALESCE(q.rut,d.rut)", "q.rut", 1), args...)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	filas := []filaVentaMOP{}
	for rows.Next() {
		var fila filaVentaMOP
		if err := rows.Scan(&fila.Folio, &fila.Cliente, &fila.MontoClp, &fila.Simulado, &fila.Presencial, &fila.Estado,
			&fila.Planta, &fila.PagadoEn, &fila.Comprobante, &fila.Token); err != nil {
			return nil, err
		}
		switch fila.Estado {
		case "pendiente_validacion", "autorizado", "cerrado":
		default:
			fila.Token = nil
		}
		filas = append(filas, fila)
	}
	return filas, rows.Err()
}

func filtroVentasMOP(buscar, nombre string, incluirPresenciales bool) (string, []any) {
	if buscar == "" {
		return "", nil
	}
	if ruta, err := url.Parse(buscar); err == nil {
		if token, tienePrefijo := strings.CutPrefix(ruta.Path, "/retiro/"); tienePrefijo && tokenValidoRetiroQR(token) {
			buscar = token
		}
	}
	if tokenValidoRetiroQR(buscar) {
		return " AND q.token=?", []any{buscar}
	}
	valor := "%" + escaparBusquedaFlujo.Replace(buscar) + "%"
	condiciones := []string{"o.folio LIKE ? ESCAPE '!'", "q.comprobante_folio LIKE ? ESCAPE '!'",
		"CONVERT(" + nombre + " USING utf8mb4) COLLATE utf8mb4_0900_ai_ci LIKE ? ESCAPE '!'", "pe.contacto LIKE ? ESCAPE '!'"}
	args := []any{valor, valor, valor, valor}
	if incluirPresenciales {
		condiciones = append(condiciones, "vp.correo LIKE ? ESCAPE '!'")
		args = append(args, valor)
	}
	if rut, valido := normalizarRUTRetiro(buscar); valido {
		columna := "q.rut"
		if incluirPresenciales {
			columna = "COALESCE(q.rut,d.rut)"
		}
		condiciones = append(condiciones, columna+"=?")
		args = append(args, rut)
	}
	if celular, alternativo := telefonosBusquedaVenta(buscar); celular != "" {
		condiciones = append(condiciones, "(pe.contacto REGEXP '^[+0-9() .-]+$' AND REGEXP_REPLACE(pe.contacto,'[^0-9]','') IN (?,?))")
		args = append(args, celular, alternativo)
		if incluirPresenciales {
			condiciones = append(condiciones, "REGEXP_REPLACE(vp.celular,'[^0-9]','') IN (?,?)")
			args = append(args, celular, alternativo)
		}
	}
	return " AND (" + strings.Join(condiciones, " OR ") + ")", args
}

func telefonosBusquedaVenta(buscar string) (string, string) {
	var digitos strings.Builder
	for _, c := range buscar {
		if c >= '0' && c <= '9' {
			digitos.WriteByte(byte(c))
		} else if !strings.ContainsRune("+ ().-", c) {
			return "", ""
		}
	}
	telefono := digitos.String()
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
