import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { estiloMaterial } from '../core/materiales';

/** Nombre del material con su color y dibujo fijos: puntitos finos para arena, piedras para grava. */
@Component({
  selector: 'app-material',
  template: `
    <span class="material" [style.--color]="estilo().color" [style.--fondo]="estilo().fondo">
      <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false">
        @switch (estilo().forma) {
          @case ('arena') { <path d="M2 20c3-7 6-10 10-10s7 3 10 10Z" /><g class="relleno"><circle cx="8" cy="17" r=".9"/><circle cx="11" cy="15" r=".9"/><circle cx="13" cy="18" r=".9"/><circle cx="15.5" cy="16" r=".9"/><circle cx="10" cy="19" r=".9"/><circle cx="17" cy="18.6" r=".9"/></g> }
          @case ('gravilla') { <g class="relleno"><circle cx="7" cy="17" r="2"/><circle cx="12" cy="18" r="2"/><circle cx="17" cy="17" r="2"/><circle cx="9.5" cy="13.5" r="2"/><circle cx="14.5" cy="13.5" r="2"/><circle cx="12" cy="9.5" r="2"/></g> }
          @case ('grava') { <g class="relleno"><ellipse cx="7.5" cy="16.5" rx="4" ry="3"/><ellipse cx="16.5" cy="16.5" rx="4" ry="3"/><ellipse cx="12" cy="10" rx="4" ry="3"/></g> }
          @default { <path class="relleno" d="M4 19h16l-3-9H7Z" /> }
        }
      </svg>
      <span class="nombre">{{ nombre() }}</span>
    </span>
  `,
  styles: [`
    :host { display: inline-flex; min-width: 0; vertical-align: middle; }
    .material { display: inline-flex; align-items: center; gap: .35rem; padding: .12rem .5rem .12rem .3rem; border-radius: 999px; background: var(--fondo); color: var(--color); font-weight: 600; line-height: 1.3; min-width: 0; }
    svg { flex: none; width: 1.15rem; height: 1.15rem; fill: none; stroke: currentColor; stroke-width: 1.4; }
    .relleno { fill: currentColor; stroke: none; }
    .nombre { color: var(--texto, #17171a); overflow-wrap: anywhere; }
    @media print { .material { -webkit-print-color-adjust: exact; print-color-adjust: exact; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MaterialComponent {
  readonly nombre = input.required<string>();
  readonly estilo = computed(() => estiloMaterial(this.nombre()));
}
