import { ChangeDetectionStrategy, Component, computed, ElementRef, inject, input, signal } from '@angular/core';
import { glosario, TerminoGlosario } from '../core/glosario';

let siguienteId = 0;

/** Botón «?» que explica una palabra difícil en una frase. Se cierra con Esc o al tocar fuera. */
@Component({
  selector: 'app-ayuda',
  template: `
    <button type="button" class="ayuda" [attr.aria-expanded]="abierta()" [attr.aria-controls]="id"
      [attr.aria-label]="'¿Qué es ' + (etiqueta() || 'esto') + '?'" (click)="alternar($event)">?</button>
    @if (abierta()) {
      <span class="burbuja" [id]="id" role="note">
        @if (etiqueta()) { <strong>{{ etiqueta() }}:</strong> }
        {{ texto() }}
      </span>
    }
  `,
  host: {
    '(document:click)': 'cerrarFuera($event)',
    '(document:keydown.escape)': 'abierta.set(false)',
  },
  styles: [`
    :host { position: relative; display: inline-block; vertical-align: middle; margin-left: .25rem; }
    .ayuda { width: 1.25rem; height: 1.25rem; padding: 0; border: 1px solid var(--primario-borde, #c9c4ff); border-radius: 50%;
      background: var(--primario-suave, #eeecff); color: var(--primario, #4b3fd6); font: 700 .75rem/1 inherit; cursor: help; }
    .ayuda:focus-visible { outline: 2px solid var(--primario, #4b3fd6); outline-offset: 2px; }
    .burbuja { position: absolute; z-index: 30; top: calc(100% + .35rem); left: 50%; transform: translateX(-50%);
      width: max-content; max-width: min(18rem, 80vw); padding: .6rem .75rem; border-radius: 8px; background: #22213a; color: #fff;
      font-size: .85rem; font-weight: 400; line-height: 1.4; text-align: left; white-space: normal; box-shadow: 0 6px 18px rgb(0 0 0 / .2); }
    @media print { :host { display: none; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AyudaComponent {
  private readonly elemento = inject(ElementRef<HTMLElement>);
  readonly termino = input.required<TerminoGlosario>();
  /** Palabra que se muestra en negrita al inicio de la explicación. */
  readonly etiqueta = input('');
  readonly texto = computed(() => glosario[this.termino()]);
  readonly abierta = signal(false);
  readonly id = `ayuda-${++siguienteId}`;

  alternar(evento: Event): void {
    evento.preventDefault();
    evento.stopPropagation();
    this.abierta.update((v) => !v);
  }

  cerrarFuera(evento: Event): void {
    if (this.abierta() && !this.elemento.nativeElement.contains(evento.target as Node)) this.abierta.set(false);
  }
}
