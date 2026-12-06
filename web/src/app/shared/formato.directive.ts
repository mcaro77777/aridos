import { Directive, ElementRef, HostListener, inject, input } from '@angular/core';

/**
 * Qué se puede escribir en cada tipo de campo. La misma regla se revisa en el servidor.
 * - celular: 9 dígitos. Si pegan «+56 9 1234 5678» queda 912345678.
 * - entero: solo dígitos (montos en pesos, años, porcentajes).
 * - decimal: dígitos y una coma o punto (m³, hasta 3 decimales).
 * - rut: dígitos, puntos, guion y K.
 * - nombre: letras (con tildes, ñ y ʻeta), espacios, apóstrofo, punto y guion. Sin números.
 * - patente: letras y números, en mayúsculas.
 * - documento: letras, números, espacios y - / . # º (giro, comprobante de Caja, memo).
 */
export type Formato = 'celular' | 'entero' | 'decimal' | 'rut' | 'nombre' | 'patente' | 'documento';

const permitidos: Record<Formato, RegExp> = {
  celular: /[0-9]/u,
  entero: /[0-9]/u,
  decimal: /[0-9.,]/u,
  rut: /[0-9.\-kK]/u,
  nombre: /[\p{L}\p{M} '’ʻ‘.\-]/u,
  patente: /[A-Za-z0-9 \-]/u,
  documento: /[\p{L}0-9 \-\/.#º]/u,
};

/** Deja solo los caracteres permitidos. En el celular quita el +56 y corta en 9 dígitos. */
export function limpiarFormato(formato: Formato, texto: string): string {
  let limpio = [...texto].filter((c) => permitidos[formato].test(c)).join('');
  if (formato === 'celular') {
    if (limpio.length === 11 && limpio.startsWith('56')) limpio = limpio.slice(2);
    limpio = limpio.slice(0, 9);
  }
  if (formato === 'patente') limpio = limpio.toUpperCase();
  return limpio;
}

/** Celular de 9 dígitos, aceptando que lo escriban con +56, espacios o guiones. */
export function celularValido(valor: string): boolean {
  return valor.trim() === '' || /^[0-9]{9}$/.test(limpiarFormato('celular', valor));
}

/** Nombre o apellido: al menos una letra y sin números ni símbolos. */
export function nombreValido(valor: string): boolean {
  const v = valor.trim();
  return v !== '' && /\p{L}/u.test(v) && [...v].every((c) => permitidos.nombre.test(c));
}

/** Correo con dominio completo, por ejemplo nombre@gmail.com. */
export function correoValido(valor: string): boolean {
  return /^[^@\s]+@[^@\s.]+(\.[^@\s.]+)*\.\p{L}{2,}$/u.test(valor.trim());
}

/**
 * Impide escribir o pegar caracteres que no corresponden al campo, en vez de
 * esperar al botón Guardar para avisar. Funciona con ngModel y formularios reactivos,
 * porque el texto corregido entra como una escritura normal.
 */
@Directive({ selector: 'input[appFormato]' })
export class FormatoDirective {
  /** Sin formato (null) el campo queda libre: sirve para formularios armados por datos. */
  readonly appFormato = input<Formato | null>(null);
  private readonly campo = inject<ElementRef<HTMLInputElement>>(ElementRef).nativeElement;

  @HostListener('beforeinput', ['$event'])
  alEscribir(evento: InputEvent): void {
    const texto = evento.data ?? evento.dataTransfer?.getData('text/plain') ?? null;
    if (texto === null || !evento.inputType.startsWith('insert')) return;
    const formato = this.appFormato();
    if (!formato) return;
    const limpio = limpiarFormato(formato, texto);
    const pegado = evento.inputType === 'insertFromPaste' || evento.inputType === 'insertFromDrop';
    if (limpio === texto && !(formato === 'celular' && pegado)) return;
    evento.preventDefault();
    if (!limpio || this.campo.type === 'number') return;
    // Se inserta lo que sí vale (por ejemplo el celular pegado con +56).
    const inicio = this.campo.selectionStart ?? this.campo.value.length;
    const fin = this.campo.selectionEnd ?? inicio;
    let nuevo = this.campo.value.slice(0, inicio) + limpio + this.campo.value.slice(fin);
    if (formato === 'celular') nuevo = limpiarFormato('celular', nuevo);
    const maximo = this.campo.maxLength > 0 ? this.campo.maxLength : Infinity;
    if (nuevo.length > maximo) return;
    this.campo.value = nuevo;
    const cursor = Math.min(nuevo.length, inicio + limpio.length);
    this.campo.setSelectionRange(cursor, cursor);
    this.campo.dispatchEvent(new Event('input', { bubbles: true }));
  }

  /** Los campos numéricos del navegador aceptan «e», «+» y «-»: aquí no. */
  @HostListener('keydown', ['$event'])
  alPresionar(evento: KeyboardEvent): void {
    if (this.campo.type === 'number' && ['e', 'E', '+', '-'].includes(evento.key)) evento.preventDefault();
    if (this.campo.type === 'number' && this.appFormato() === 'entero' && (evento.key === '.' || evento.key === ',')) evento.preventDefault();
  }
}
