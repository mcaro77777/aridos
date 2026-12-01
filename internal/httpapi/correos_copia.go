package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
)

type configuracionCopiasCompra struct {
	Correos    []string `json:"correos"`
	Origen     string   `json:"origen"`
	Disponible bool     `json:"disponible"`
}

type consultaCopiasCorreo interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Servidor) registrarRutasCorreosCopia(mux *http.ServeMux) {
	mux.Handle("GET /api/administracion/correos-copia", s.autenticar(http.HandlerFunc(s.listarCorreosCopia)))
	mux.Handle("PUT /api/administracion/correos-copia", s.autenticar(http.HandlerFunc(s.actualizarCorreosCopia)))
}

func normalizarCorreosCopia(direcciones []string) ([]string, error) {
	correos := make([]string, 0, len(direcciones))
	vistos := make(map[string]bool, len(direcciones))
	for _, direccion := range direcciones {
		correo := strings.ToLower(strings.TrimSpace(direccion))
		if !correoValido(correo) {
			return nil, errors.New("Revisa las direcciones de correo")
		}
		if !vistos[correo] {
			correos = append(correos, correo)
			vistos[correo] = true
		}
	}
	return correos, nil
}

func leerCopiasAdministrativas(ctx context.Context, db consultaCopiasCorreo, bloquear bool) (correos []string, disponible bool, err error) {
	consulta := "SELECT correos FROM configuracion_correo_compra_aridos WHERE id=1"
	if bloquear {
		consulta += " FOR UPDATE"
	}
	var guardados sql.NullString
	err = db.QueryRowContext(ctx, consulta).Scan(&guardados)
	if tablaMySQLNoExiste(err) || errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil || !guardados.Valid {
		return nil, err == nil, err
	}
	err = json.Unmarshal([]byte(guardados.String), &correos)
	return correos, true, err
}

func mostrarCopiasCompra(correos []string, disponible bool) configuracionCopiasCompra {
	if correos != nil {
		return configuracionCopiasCompra{Correos: correos, Origen: "administracion", Disponible: disponible}
	}
	correos, _ = cargarCopiasCompra()
	if correos == nil {
		correos = []string{}
	}
	return configuracionCopiasCompra{Correos: correos, Origen: "entorno", Disponible: disponible}
}

func (s *Servidor) copiasActivasCorreoCompra(ctx context.Context) ([]string, error) {
	correos, _, err := leerCopiasAdministrativas(ctx, s.db, false)
	if err != nil {
		return nil, err
	}
	if correos != nil {
		return normalizarCorreosCopia(correos)
	}
	return cargarCopiasCompra()
}

func (s *Servidor) listarCorreosCopia(w http.ResponseWriter, r *http.Request) {
	if !perfilActual(r).permite() {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	correos, disponible, err := leerCopiasAdministrativas(r.Context(), s.db, false)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, mostrarCopiasCompra(correos, disponible))
}

func (s *Servidor) actualizarCorreosCopia(w http.ResponseWriter, r *http.Request) {
	p := perfilActual(r)
	if !p.permite() || p.ID <= 0 {
		s.errorFlujo(w, errSinPermiso)
		return
	}
	var entrada struct {
		Correos    []string `json:"correos"`
		Anteriores []string `json:"anteriores"`
	}
	if !leerJSON(w, r, &entrada) {
		return
	}
	correos, err := normalizarCorreosCopia(entrada.Correos)
	if err != nil || entrada.Correos == nil || entrada.Anteriores == nil {
		escribirError(w, http.StatusBadRequest, "correos_invalidos", "Revisa los correos e indica la lista anterior", nil)
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	defer tx.Rollback()
	guardados, disponible, err := leerCopiasAdministrativas(ctx, tx, true)
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	if !disponible {
		s.errorFlujo(w, conflicto("Aplica la migración de correos en copia para guardar esta configuración"))
		return
	}
	actual := mostrarCopiasCompra(guardados, true)
	if !slices.Equal(entrada.Anteriores, actual.Correos) {
		s.errorFlujo(w, conflicto("La lista cambió. Actualiza y vuelve a revisar los correos."))
		return
	}
	if guardados == nil || !slices.Equal(correos, guardados) {
		err = guardarCopiasCompra(ctx, tx, p.ID, actual, correos)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		s.errorFlujo(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	escribirJSON(w, http.StatusOK, mostrarCopiasCompra(correos, true))
}

func guardarCopiasCompra(ctx context.Context, tx *sql.Tx, actor int64, actual configuracionCopiasCompra, nuevos []string) error {
	correos, err := json.Marshal(nuevos)
	if err != nil {
		return err
	}
	detalle, err := json.Marshal(map[string]any{
		"origen_anterior": actual.Origen, "anteriores": actual.Correos, "nuevos": nuevos,
	})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE configuracion_correo_compra_aridos SET correos=? WHERE id=1", string(correos)); err != nil {
		return err
	}
	return auditarAccionFlujo(ctx, tx, actor, 1, "correo_compra", "actualizar-correos-copia", string(detalle))
}
