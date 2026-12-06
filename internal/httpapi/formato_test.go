package httpapi

import "testing"

func TestFormatos(t *testing.T) {
	for entrada, esperado := range map[string]string{"912345678": "912345678", "+56 9 1234 5678": "912345678", "(32) 210-0000": "322100000", "56912345678": "912345678"} {
		if c, ok := normalizarCelular(entrada); !ok || c != esperado {
			t.Errorf("celular %q → %q %v", entrada, c, ok)
		}
	}
	for _, malo := range []string{"", "12345678", "9123456789", "9123A5678", "+1 912345678"} {
		if _, ok := normalizarCelular(malo); ok {
			t.Errorf("celular %q no debía aceptarse", malo)
		}
	}
	for _, bueno := range []string{"Ana", "María José", "O'Higgins", "Tuki-Pakarati", "Hotu ʻIti", "J. Pérez"} {
		if !nombrePersonaValido(bueno, 120) {
			t.Errorf("nombre %q debía aceptarse", bueno)
		}
	}
	for _, malo := range []string{"", "Ana2", "Ana!", "123", "-", "Ana\tPérez"} {
		if nombrePersonaValido(malo, 120) {
			t.Errorf("nombre %q no debía aceptarse", malo)
		}
	}
	for _, bueno := range []string{"G-2026-1001", "1234", "CAJA 5002", "N.º 45/2026"} {
		if !numeroDocumentoValido(bueno, 100) {
			t.Errorf("documento %q debía aceptarse", bueno)
		}
	}
	for _, malo := range []string{"", "sin numero", "G-1<script>", "C&12"} {
		if numeroDocumentoValido(malo, 100) {
			t.Errorf("documento %q no debía aceptarse", malo)
		}
	}
	for entrada, esperado := range map[string]string{"bbbb12": "BBBB12", "AB-12-34": "AB1234", "ab 1234": "AB1234", "ABC12": "ABC12"} {
		if p, ok := normalizarPatente(entrada); !ok || p != esperado {
			t.Errorf("patente %q → %q %v", entrada, p, ok)
		}
	}
	for _, malo := range []string{"ABCDEF", "123456", "AB12345", "AB-1", "AB12Ñ4"} {
		if _, ok := normalizarPatente(malo); ok {
			t.Errorf("patente %q no debía aceptarse", malo)
		}
	}
	for correo, valido := range map[string]bool{"ana@gmail.com": true, "a.b@municipio.cl": true, "ana@gmail": false, "ana@gmail.": false, "ana@gmail.c": false, "ana@@x.cl": false, "ana@x..cl": false, "ana@x.c0m": false} {
		if correoValido(correo) != valido {
			t.Errorf("correo %q: se esperaba %v", correo, valido)
		}
	}
}
