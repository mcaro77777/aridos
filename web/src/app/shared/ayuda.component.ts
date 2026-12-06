import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, Injector, input, signal, viewChild } from '@angular/core';
import { glosario, TerminoGlosario } from '../core/glosario';

let siguienteId = 0;
/** Solo una ayuda abierta a la vez: al abrir otra, la anterior se cierra. */
const abiertaAhora = signal<string | null>(null);
const MARGEN = 8;

/** Ancho y alto de lo que realmente se ve (en celulares puede ser menor que la página). */
function pantalla(): { ancho: number; alto: number } {
  const v = window.visualViewport;
  return {
    ancho: Math.min(v?.width ?? window.innerWidth, document.documentElement.clientWidth || window.innerWidth),
    alto: v?.height ?? window.innerHeight,
  };
}

/**
 * Botón «?» que explica una palabra difícil en una frase. Se cierra con Esc, al tocar fuera o sobre ella,
 * al desplazar la página o al abrir otra ayuda. La burbuja se ubica sobre la pantalla
 * (posición fija) para que ninguna tabla o tarjeta la corte, y se acomoda al espacio libre:
 * debajo del «?» si cabe, si no arriba, y nunca fuera de los bordes.
 */
@Component({
  selector: 'app-ayuda',
  template: `
    <button type="button" class="ayuda" [attr.aria-expanded]="abierta()" [attr.aria-controls]="id"
      [attr.aria-label]="'¿Qué es ' + (etiqueta() || 'esto') + '?'" (click)="alternar($event)">?</button>
    @if (abierta()) {
      <span #burbuja class="burbuja" [id]="id" role="note" (click)="cerrar()" [style.top.px]="posicion().top" [style.left.px]="posicion().left"
        [style.max-width.px]="posicion().ancho" [style.visibility]="posicion().lista ? 'visible' : 'hidden'">
        @if (etiqueta()) { <strong>{{ etiqueta() }}:</strong> }
        {{ texto() }}
      </span>
    }
  `,
  host: {
    '(document:click)': 'cerrarFuera($event)',
    '(document:keydown.escape)': 'cerrar()',
    '(window:resize)': 'cerrar()',
  },
  styles: [`
    :host { position: relative; display: inline-block; vertical-align: middle; margin-left: .25rem; }
    .ayuda { width: 1.25rem; height: 1.25rem; padding: 0; border: 1px solid var(--primario-borde, #c9c4ff); border-radius: 50%;
      background: var(--primario-suave, #eeecff); color: var(--primario, #4b3fd6); font: 700 .75rem/1 inherit; cursor: help; }
    .ayuda:focus-visible { outline: 2px solid var(--primario, #4b3fd6); outline-offset: 2px; }
    .burbuja { position: fixed; z-index: 1000; top: 0; left: 0;
      width: max-content; max-width: 18rem; padding: .6rem .75rem; border-radius: 8px; background: #22213a; color: #fff;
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
  readonly id = `ayuda-${++siguienteId}`;
  readonly abierta = computed(() => abiertaAhora() === this.id);
  readonly posicion = signal({ top: 0, left: 0, ancho: 288, lista: false });
  private readonly burbuja = viewChild<ElementRef<HTMLElement>>('burbuja');
  private readonly inyector = inject(Injector);

  constructor() {
    // La página se desplaza dentro de contenedores, no solo en la ventana: se escucha en captura.
    const alDesplazar = () => this.cerrar();
    document.addEventListener('scroll', alDesplazar, true);
    inject(DestroyRef).onDestroy(() => document.removeEventListener('scroll', alDesplazar, true));
  }

  alternar(evento: Event): void {
    evento.preventDefault();
    evento.stopPropagation();
    if (this.abierta()) { this.cerrar(); return; }
    const boton = (evento.currentTarget as HTMLElement).getBoundingClientRect();
    const ancho = Math.min(288, pantalla().ancho - MARGEN * 2);
    this.posicion.set({ top: boton.bottom + 6, left: MARGEN, ancho, lista: false });
    abiertaAhora.set(this.id);
    // Ya dibujada, se mide la burbuja y se acomoda dentro de la pantalla.
    afterNextRender(() => {
      const caja = this.burbuja()?.nativeElement.getBoundingClientRect();
      if (!caja) return;
      const centro = boton.left + boton.width / 2;
      const { ancho: anchoPantalla, alto: altoPantalla } = pantalla();
      const left = Math.max(MARGEN, Math.min(centro - caja.width / 2, anchoPantalla - caja.width - MARGEN));
      const cabeAbajo = boton.bottom + 6 + caja.height <= altoPantalla - MARGEN;
      const top = cabeAbajo ? boton.bottom + 6 : Math.max(MARGEN, boton.top - 6 - caja.height);
      this.posicion.set({ top, left, ancho, lista: true });
    }, { injector: this.inyector });
  }

  cerrar(): void {
    if (this.abierta()) abiertaAhora.set(null);
  }

  cerrarFuera(evento: Event): void {
    if (this.abierta() && !this.elemento.nativeElement.contains(evento.target as Node)) this.cerrar();
  }
}
