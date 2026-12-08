import { ChangeDetectionStrategy, Component, computed, input, model, output, signal } from '@angular/core';
import { normalizarRut } from './compra-directa.component';

export type ClienteTramite = { rut: string; nombre: string; apellido: string; celular: string; correo: string };

const maximoSugerencias = 50;

/** Quita tildes, puntos y guiones para comparar lo escrito con el RUT y el nombre. */
function plano(texto: string): string {
  return texto.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim();
}

/** Campo RUT con lista desplegable: busca entre los clientes ya atendidos por RUT o por nombre. */
@Component({
  selector: 'app-buscador-cliente',
  template: `
    <div class="combo">
      <input #campo type="text" role="combobox" autocomplete="off" spellcheck="false" maxlength="60"
        [attr.aria-expanded]="abierto()" aria-autocomplete="list" [attr.aria-controls]="idLista"
        [attr.aria-activedescendant]="abierto() && sugerencias().length ? idLista + '-' + activo() : null"
        [attr.aria-invalid]="invalido() ? 'true' : null" [attr.aria-labelledby]="etiqueta() || null" [disabled]="deshabilitado()"
        [placeholder]="clientes().length ? 'Busca por RUT o nombre' : '13701161-1'" [value]="valor()"
        (input)="escribir(campo.value)" (focus)="abrir()" (click)="abrir()" (blur)="cerrar()" (keydown)="teclear($event)" />
      <button type="button" class="flecha" tabindex="-1" [attr.aria-label]="abierto() ? 'Cerrar la lista de clientes' : 'Ver la lista de clientes'"
        [disabled]="deshabilitado()" (mousedown)="$event.preventDefault(); alternar(campo)">▾</button>
      @if (abierto()) {
        <ul class="lista" role="listbox" [id]="idLista">
          @if (!clientes().length) { <li class="nuevo" aria-disabled="true">Aún no hay clientes guardados. Escribe el RUT del cliente nuevo.</li> }
          @else if (!sugerencias().length && !nuevo()) { <li class="nuevo" aria-disabled="true">Ningún cliente coincide. Si es nuevo, escribe su RUT completo.</li> }
          @for (c of sugerencias(); track c.rut; let i = $index) {
            <li role="option" [id]="idLista + '-' + i" [class.activo]="i === activo()" [attr.aria-selected]="i === activo()"
              (mousedown)="$event.preventDefault(); elegir(c)" (mouseenter)="activo.set(i)">
              <strong>{{ c.rut }}</strong><span>{{ c.nombre }} {{ c.apellido }}</span>
            </li>
          }
          @if (nuevo()) { <li class="nuevo" aria-disabled="true">Cliente nuevo: {{ nuevo() }}. Completa sus datos.</li> }
        </ul>
      }
    </div>
  `,
  styles: `
    :host { display: block; }
    .combo { position: relative; }
    .combo input:not([type=checkbox]) { box-sizing: border-box; width: 100%; min-height: 2.55rem; padding-right: 2.4rem; }
    .flecha { position: absolute; top: 0; right: 0; bottom: 0; width: 2.4rem; border: 0; background: none; color: var(--texto-suave); font-size: 1.1rem; cursor: pointer; }
    .lista { position: absolute; z-index: 20; top: calc(100% + .25rem); left: 0; min-width: 100%; width: max-content; max-width: min(28rem, 90vw);
      max-height: 18rem; overflow: auto; margin: 0; padding: .25rem; list-style: none; background: var(--superficie);
      border: 1px solid var(--borde); border-radius: var(--radio-control); box-shadow: 0 8px 24px rgb(0 0 0 / .12); }
    li { display: grid; gap: .1rem; padding: .45rem .6rem; border-radius: calc(var(--radio-control) - 2px); cursor: pointer; }
    li span { color: var(--texto-suave); font-size: .9rem; }
    li.activo { background: var(--primario-suave); }
    li.nuevo { cursor: default; color: var(--texto-suave); font-size: .9rem; }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BuscadorClienteComponent {
  private static siguiente = 0;
  readonly idLista = `clientes-${BuscadorClienteComponent.siguiente++}`;
  readonly clientes = input<ClienteTramite[]>([]);
  readonly invalido = input(false);
  /** Id del texto que nombra el campo. */
  readonly etiqueta = input('');
  readonly deshabilitado = input(false);
  /** Lo que está escrito en el campo; al elegir un cliente queda su RUT. */
  readonly valor = model('');
  readonly elegido = output<ClienteTramite>();
  readonly abierto = signal(false);
  readonly activo = signal(0);

  readonly sugerencias = computed(() => {
    const texto = plano(this.valor());
    if (!texto) return this.clientes().slice(0, maximoSugerencias);
    const cifras = texto.replace(/[.\s-]/g, '');
    const palabras = texto.split(/\s+/);
    return this.clientes().filter((c) => {
      if (/^\d+k?$/.test(cifras) && c.rut.replace('-', '').toLowerCase().startsWith(cifras)) return true;
      const nombre = plano(`${c.nombre} ${c.apellido}`);
      return palabras.every((p) => nombre.includes(p));
    }).slice(0, maximoSugerencias);
  });

  /** RUT válido que no está en la lista: se atiende como cliente nuevo. */
  readonly nuevo = computed(() => {
    const rut = normalizarRut(this.valor());
    return rut && !this.clientes().some((c) => c.rut === rut) ? rut : '';
  });

  escribir(texto: string): void {
    this.valor.set(texto);
    this.activo.set(0);
    this.abierto.set(true);
  }

  abrir(): void { this.abierto.set(true); }

  alternar(campo: HTMLInputElement): void {
    if (this.abierto()) { this.abierto.set(false); return; }
    campo.focus();
    this.abierto.set(true);
  }

  cerrar(): void { this.abierto.set(false); }

  elegir(c: ClienteTramite): void {
    this.valor.set(c.rut);
    this.abierto.set(false);
    this.elegido.emit(c);
  }

  teclear(e: KeyboardEvent): void {
    const total = this.sugerencias().length;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!this.abierto()) { this.abierto.set(true); return; }
      if (total) this.activo.update((i) => (i + (e.key === 'ArrowDown' ? 1 : total - 1)) % total);
    } else if (e.key === 'Enter' && this.abierto() && total) {
      e.preventDefault();
      this.elegir(this.sugerencias()[Math.min(this.activo(), total - 1)]);
    } else if (e.key === 'Escape' && this.abierto()) {
      e.preventDefault();
      this.abierto.set(false);
    }
  }
}
