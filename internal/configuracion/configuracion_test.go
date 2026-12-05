package configuracion

import "testing"

func TestCargarMinimo(t *testing.T) {
	t.Setenv("ARIDOS_COMPRA_DIRECTA", "")
	t.Setenv("ARIDOS_MODO_PRUEBAS", "")
	t.Setenv("ARIDOS_PAGO_SIMULADO", "")
	t.Setenv("DATABASE_DSN", "usuario:clave@tcp(mysql:3306)/gestion_aridos")
	t.Setenv("APP_ADMIN_USER", "admin")
	t.Setenv("APP_ADMIN_PASSWORD", "una-clave-muy-segura")
	t.Setenv("APP_AUTH_SECRET", "01234567890123456789012345678901")
	c, err := Cargar()
	if err != nil {
		t.Fatal(err)
	}
	if c.CompraDirecta || c.Puerto != "8080" || c.DirectorioCliente != "ClientApp" || c.DuracionSesion.Hours() != 12 {
		t.Fatalf("valores predeterminados inesperados: %+v", c)
	}
}

func TestModoPruebasSeAislaEnSuBaseDeDatos(t *testing.T) {
	t.Setenv("ARIDOS_PAGO_SIMULADO", "")
	casos := []struct {
		modo, esquema string
		enPruebas     bool
		esperarError  bool
	}{
		{modo: "0", esquema: "gestion_aridos"},
		{modo: "1", esquema: "gestion_aridos_pruebas", enPruebas: true},
		{modo: "1", esquema: "gestion_aridos", esperarError: true},
		{modo: "0", esquema: "gestion_aridos_pruebas", esperarError: true},
		{modo: "1", esquema: "gestion_aridos_pruebas_copia", esperarError: true},
		{modo: "si", esquema: "gestion_aridos_pruebas", esperarError: true},
	}
	for _, caso := range casos {
		t.Run(caso.modo+"/"+caso.esquema, func(t *testing.T) {
			t.Setenv("ARIDOS_MODO_PRUEBAS", caso.modo)
			cfg := Configuracion{DSN: "usuario:clave@tcp(mysql:3306)/" + caso.esquema}
			err := cfg.configurarModoPruebas()
			if (err != nil) != caso.esperarError || (err == nil && cfg.ModoPruebas != caso.enPruebas) {
				t.Fatalf("modo de pruebas %t, error %v", cfg.ModoPruebas, err)
			}
		})
	}
}

func TestPagoSimuladoEnEsquemaOperativo(t *testing.T) {
	t.Setenv("ARIDOS_MODO_PRUEBAS", "0")
	t.Setenv("ARIDOS_PAGO_SIMULADO", "1")
	cfg := Configuracion{DSN: "usuario:clave@tcp(mysql:3306)/gestion_aridos"}
	if err := cfg.configurarModoPruebas(); err != nil || !cfg.PagoSimulado || cfg.ModoPruebas {
		t.Fatalf("la simulación de tarjeta debe mantener el esquema operativo: %v", err)
	}
	t.Setenv("ARIDOS_PAGO_SIMULADO", "2")
	if err := cfg.configurarModoPruebas(); err == nil {
		t.Fatal("la variable de simulación debe usar 0 o 1")
	}
}

func TestCargarRechazaSecretosDebiles(t *testing.T) {
	t.Setenv("DATABASE_DSN", "usuario:clave@tcp(mysql:3306)/gestion_aridos")
	t.Setenv("APP_ADMIN_USER", "admin")
	t.Setenv("APP_ADMIN_PASSWORD", "corta")
	t.Setenv("APP_AUTH_SECRET", "tambien-corto")
	if _, err := Cargar(); err == nil {
		t.Fatal("se esperaba error de validacion")
	}
}
