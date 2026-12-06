package httpapi

import (
	"strings"
	"unicode"
)

// Reglas de formato compartidas por todas las oficinas. La web aplica las mismas
// reglas al escribir; aquí se repiten porque el servidor no confía en la pantalla.

// normalizarCelular deja el celular en 9 dígitos (por ejemplo 912345678).
// Acepta que lo escriban con +56, espacios, guiones o paréntesis.
func normalizarCelular(valor string) (string, bool) {
	limpio := strings.Map(func(c rune) rune {
		switch c {
		case ' ', '-', '(', ')', '.', '+':
			return -1
		}
		return c
	}, strings.TrimSpace(valor))
	if len(limpio) == 11 && strings.HasPrefix(limpio, "56") {
		limpio = limpio[2:]
	}
	if len(limpio) != 9 || strings.ContainsFunc(limpio, func(c rune) bool { return c < '0' || c > '9' }) {
		return "", false
	}
	return limpio, true
}

// nombrePersonaValido acepta letras (con tildes, ñ y el ʻeta rapanui), espacios,
// apóstrofos, puntos y guiones. No acepta números ni símbolos.
func nombrePersonaValido(valor string, maximo int) bool {
	if validarLargo("Nombre", valor, 1, maximo) != nil || !strings.ContainsFunc(valor, unicode.IsLetter) {
		return false
	}
	return !strings.ContainsFunc(valor, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.Is(unicode.Mn, c) && !strings.ContainsRune(" '’ʻ‘.-", c)
	})
}

// numeroDocumentoValido es para el giro y el comprobante de Caja: letras, números,
// espacios y los separadores - / . #, con al menos un número.
func numeroDocumentoValido(valor string, maximo int) bool {
	if validarLargo("Número", valor, 1, maximo) != nil || !strings.ContainsFunc(valor, unicode.IsDigit) {
		return false
	}
	return !strings.ContainsFunc(valor, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune(" -/.#", c)
	})
}

// normalizarPatente deja la patente en mayúsculas, sin espacios ni guiones,
// con 5 o 6 letras y números (por ejemplo BBBB12 o AB1234).
func normalizarPatente(valor string) (string, bool) {
	limpio := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", ".", "", "·", "").Replace(strings.TrimSpace(valor)))
	if len(limpio) < 5 || len(limpio) > 6 {
		return "", false
	}
	letras, digitos := false, false
	for _, c := range limpio {
		switch {
		case c >= 'A' && c <= 'Z':
			letras = true
		case c >= '0' && c <= '9':
			digitos = true
		default:
			return "", false
		}
	}
	return limpio, letras && digitos
}
