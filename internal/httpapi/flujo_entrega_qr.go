package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

type entradaEntregaRetiroQR struct {
	RUT                 string `json:"rut"`
	IdentidadVerificada bool   `json:"identidadVerificada"`
	FolioComprobante    string `json:"folioComprobante"`
	Operacion           string `json:"operacion"`
	Fecha               string `json:"fecha"`
	Chofer              int64  `json:"chofer"`
	Vehiculo            int64  `json:"vehiculo"`
	// Conductor y Patente permiten anotar lo que indica el cliente cuando aún no está en el catálogo.
	Conductor              string       `json:"conductor"`
	Patente                string       `json:"patente"`
	Lineas                 []lineaFlujo `json:"lineas"`
	ReferenciaContingencia string       `json:"referenciaContingencia"`
}

func (s *Servidor) entregarRetiroQR(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite("operador_chancadora") {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	if p.ID == 0 {
		s.errorFlujo(w, conflicto("Ingresa con una cuenta individual para registrar la entrega"))
		return
	}
	var datos entradaEntregaRetiroQR
	if !leerJSON(w, r, &datos) {
		return
	}
	token := r.PathValue("token")
	if !tokenValidoRetiroQR(token) {
		s.errorFlujo(w, sql.ErrNoRows)
		return
	}
	if err := s.registrarEntregaRetiroQR(r.Context(), p, token, datos); err != nil {
		s.errorFlujo(w, err)
		return
	}
	s.obtenerRetiroQR(w, r)
}

func accesoPlantaEntregaQR(ctx context.Context, tx *sql.Tx, p perfil, planta int64) error {
	if p.ID <= 0 || !p.permite("operador_chancadora") {
		return errSinPermiso
	}
	if !p.permite() {
		return accesoPlanta(ctx, tx, p, planta)
	}
	var activa bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM plantas WHERE id=? AND activa=1)", planta).Scan(&activa)
	if err == nil && !activa {
		return errSinPermiso
	}
	return err
}

// validarFechaCargaQR exige una fecha de carga entre la emisión del comprobante de retiro y hoy, en hora de Rapa Nui.
func validarFechaCargaQR(fecha string, emitido sql.NullTime, ahora time.Time) error {
	hoy, err := fechaMinimaRetiroQR(ahora)
	if err != nil {
		return err
	}
	if fecha > hoy {
		return conflicto("La fecha de carga no puede ser posterior a hoy en Rapa Nui")
	}
	if emitido.Valid {
		desde, err := fechaMinimaRetiroQR(emitido.Time)
		if err != nil {
			return err
		}
		if fecha < desde {
			return conflicto("La fecha de carga no puede ser anterior a la emisión del comprobante de retiro (" + fechaLegible(desde) + ")")
		}
	}
	return nil
}

func (s *Servidor) registrarEntregaRetiroQR(ctx context.Context, p perfil, token string, datos entradaEntregaRetiroQR) error {
	rut, valido := normalizarRUTRetiro(datos.RUT)
	datos.FolioComprobante = strings.TrimSpace(datos.FolioComprobante)
	if !datos.IdentidadVerificada || !valido || datos.FolioComprobante == "" || len(datos.FolioComprobante) > 32 {
		return conflicto("Coteja la cédula y el folio del CIM timbrado o del comprobante de retiro")
	}
	datos.Conductor = strings.Join(strings.Fields(datos.Conductor), " ")
	patente, patenteOK := normalizarPatente(datos.Patente)
	if strings.TrimSpace(datos.Patente) == "" {
		patenteOK = true
	}
	datos.Patente = patente
	if datos.Chofer > 0 {
		datos.Conductor = ""
	}
	if datos.Vehiculo > 0 {
		datos.Patente = ""
	}
	if datos.Vehiculo <= 0 && !patenteOK {
		return conflicto("Escribe la patente con 5 o 6 letras y números, por ejemplo BBBB12 o AB1234")
	}
	if !fechaValida(datos.Fecha) || (datos.Chofer <= 0 && datos.Conductor == "") || (datos.Vehiculo <= 0 && datos.Patente == "") {
		return conflicto("Indica fecha efectiva, conductor y patente")
	}
	if datos.Conductor != "" && (!textoTramiteValido(datos.Conductor, 255) || strings.ContainsAny(datos.Conductor, "<>")) {
		return conflicto("Escribe el nombre del conductor")
	}
	if err := validarLineasFlujo(datos.Lineas, false); err != nil {
		return err
	}
	datos.Operacion = strings.ToLower(strings.TrimSpace(datos.Operacion))
	operacion, err := hex.DecodeString(strings.ReplaceAll(datos.Operacion, "-", ""))
	if err != nil || len(datos.Operacion) != 36 || len(operacion) != 16 ||
		datos.Operacion[8] != '-' || datos.Operacion[13] != '-' || datos.Operacion[18] != '-' || datos.Operacion[23] != '-' {
		return conflicto("La pantalla quedó desactualizada. Cierra esta ventana, vuelve a abrir el retiro y registra la carga de nuevo")
	}
	datos.ReferenciaContingencia = strings.ToUpper(strings.TrimSpace(datos.ReferenciaContingencia))
	if validarLargo("Referencia de contingencia", datos.ReferenciaContingencia, 0, 80) != nil {
		return conflicto("Indica una referencia de contingencia de hasta 80 caracteres")
	}
	// El orden de envío de los materiales no cambia la identidad de una misma entrega.
	sort.Slice(datos.Lineas, func(i, j int) bool { return datos.Lineas[i].Material < datos.Lineas[j].Material })
	for i := range datos.Lineas {
		datos.Lineas[i].Precio = 0
	}
	claveCarga, err := json.Marshal(struct {
		Fecha        string
		Chofer       int64
		Vehiculo     int64
		Lineas       []lineaFlujo
		Contingencia string
		Conductor    string `json:",omitempty"`
		Patente      string `json:",omitempty"`
	}{datos.Fecha, datos.Chofer, datos.Vehiculo, datos.Lineas, datos.ReferenciaContingencia, strings.ToUpper(datos.Conductor), datos.Patente})
	if err != nil {
		return err
	}
	huella := sha256.Sum256(claveCarga)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var orden int64
	var retiro, planta sql.NullInt64
	var folio sql.NullString
	var emitido sql.NullTime
	var rutComprador string
	var simulado bool
	if err = tx.QueryRowContext(ctx, `SELECT orden_id,retiro_id,planta_id,comprobante_folio,emitido_en,rut,simulado
		FROM control_retiros_aridos q WHERE q.token=? AND `+modoRetiroQR, token, s.modoPruebas).
		Scan(&orden, &retiro, &planta, &folio, &emitido, &rutComprador, &simulado); err != nil {
		if tablaMySQLNoExiste(err) {
			return sql.ErrNoRows
		}
		return err
	}
	if !retiro.Valid || !planta.Valid || !folio.Valid {
		return conflicto("Este retiro todavía no tiene comprobante timbrado del MOP. No cargues material: envía al vecino al MOP")
	}
	if err = accesoPlantaEntregaQR(ctx, tx, p, planta.Int64); err != nil {
		return err
	}
	if err = comprobarPlantaActiva(ctx, tx, planta.Int64); err != nil {
		return err
	}
	var cim string
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(t.cim),'') FROM tramites_municipales_aridos t WHERE t.orden_id=?`, orden).Scan(&cim); err != nil && !columnaMySQLNoExiste(err) {
		return err
	}
	folioValido := strings.EqualFold(datos.FolioComprobante, folio.String) || (cim != "" && strings.EqualFold(datos.FolioComprobante, cim))
	if rut != rutComprador || !folioValido {
		return conflicto("El RUT o el folio no coinciden con el comprobante de retiro. Revisa la cédula y el papel timbrado; si no coinciden, no cargues")
	}
	o, err := leerOrden(ctx, tx, orden)
	if err != nil {
		return err
	}
	// Una carga en contingencia o de una venta anterior puede traspasar una fecha previa;
	// en un trámite municipal la carga ocurre después de emitir el comprobante de retiro.
	if !o.cuentaMunicipal || datos.ReferenciaContingencia != "" {
		emitido = sql.NullTime{}
	}
	if err = validarFechaCargaQR(datos.Fecha, emitido, time.Now()); err != nil {
		return err
	}
	var referencia any
	if datos.ReferenciaContingencia != "" {
		referencia = datos.ReferenciaContingencia
	}
	rows, err := tx.QueryContext(ctx, `SELECT retiro_id,huella FROM entregas_retiro_qr_aridos
		WHERE (retiro_id=? AND operacion=?) OR (planta_id=? AND referencia_contingencia=?)`,
		retiro.Int64, datos.Operacion, planta.Int64, referencia)
	if err != nil {
		return err
	}
	yaRegistrado := false
	for rows.Next() {
		var retiroAnterior int64
		var huellaAnterior []byte
		if err = rows.Scan(&retiroAnterior, &huellaAnterior); err != nil {
			rows.Close()
			return err
		}
		if retiroAnterior != retiro.Int64 || string(huellaAnterior) != string(huella[:]) {
			rows.Close()
			return conflicto("Ese registro de entrega ya se usó. Revisa el historial de la planta.")
		}
		yaRegistrado = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if yaRegistrado {
		return tx.Commit()
	}
	if err = comprobarPagoRetiroQR(ctx, tx, orden, o.monto, simulado); err != nil {
		return err
	}
	nota := "Entrega con comprobante " + folio.String
	accion := "entregar"
	if datos.ReferenciaContingencia != "" {
		nota += " · Registro en contingencia: " + datos.ReferenciaContingencia
		accion = "entregar_contingencia"
	}
	viaje, err := coordinarViajeAutorizadoFlujo(ctx, tx, p, entradaFlujo{
		ID: retiro.Int64, Planta: planta.Int64, Fecha: datos.Fecha, Nota: nota,
	})
	if err != nil {
		return err
	}
	if datos.Chofer <= 0 {
		if datos.Chofer, err = choferPorNombre(ctx, tx, datos.Conductor); err != nil {
			return err
		}
	}
	if datos.Vehiculo <= 0 {
		if datos.Vehiculo, err = vehiculoPorPatente(ctx, tx, datos.Patente); err != nil {
			return err
		}
	}
	if _, err = despacharViajeFlujo(ctx, tx, p, entradaFlujo{
		ID: viaje, Fecha: datos.Fecha, Chofer: datos.Chofer, Vehiculo: datos.Vehiculo, Lineas: datos.Lineas, Nota: nota,
	}, true); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO entregas_retiro_qr_aridos
		(retiro_id,operacion,planta_id,viaje_id,referencia_contingencia,huella) VALUES(?,?,?,?,?,?)`,
		retiro.Int64, datos.Operacion, planta.Int64, viaje, referencia, huella[:]); err != nil {
		if duplicadoRegistro(err) {
			return conflicto("La referencia de contingencia ya está registrada en esta planta")
		}
		return err
	}
	if err = auditarAccionFlujo(ctx, tx, p.ID, viaje, "retiro_qr", accion, nil); err != nil {
		return err
	}
	if err = encolarAvisoEntrega(ctx, tx, retiro.Int64, viaje); err != nil {
		return err
	}
	return tx.Commit()
}

// choferPorNombre usa el conductor activo con ese nombre o lo agrega al catálogo.
func choferPorNombre(ctx context.Context, tx *sql.Tx, nombre string) (int64, error) {
	var id int64
	var activo bool
	err := tx.QueryRowContext(ctx, `SELECT id,activo FROM choferes WHERE nombre=? ORDER BY activo DESC,id LIMIT 1 FOR UPDATE`, nombre).Scan(&id, &activo)
	if err == nil {
		if !activo {
			return 0, conflicto("El conductor " + nombre + " está desactivado en el catálogo. Pide a Administración que lo reactive")
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	return insertarID(ctx, tx, `INSERT INTO choferes(nombre) VALUES(?)`, nombre)
}

// vehiculoPorPatente usa el vehículo activo con esa patente o lo agrega al catálogo.
func vehiculoPorPatente(ctx context.Context, tx *sql.Tx, patente string) (int64, error) {
	var id int64
	var activo bool
	err := tx.QueryRowContext(ctx, `SELECT id,activo FROM vehiculos WHERE patente_normalizada=? FOR UPDATE`, patente).Scan(&id, &activo)
	if err == nil {
		if !activo {
			return 0, conflicto("La patente " + patente + " está desactivada en el catálogo. Pide a Administración que la reactive")
		}
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	id, err = insertarID(ctx, tx, `INSERT INTO vehiculos(patente,descripcion) VALUES(?,'Registrado en planta al retirar')`, patente)
	if duplicadoRegistro(err) {
		return 0, conflicto("Otra persona registró la misma patente al mismo tiempo. Vuelve a intentar")
	}
	return id, err
}
