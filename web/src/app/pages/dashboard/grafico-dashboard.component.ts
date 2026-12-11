import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { DetalleDashboard, formatoDashboard, GraficoDashboard, UnidadDashboard } from '../../core/dashboard';

/**
 * Dibujo de un cuadro del dashboard, hecho con SVG y CSS (sin librerías ni imágenes).
 * Cada parte lleva su nombre y su cifra escritos al lado, para que el color nunca sea la única pista.
 */
@Component({
  selector: 'app-grafico-dashboard',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @let g = grafico();
    @switch (g.tipo) {
      @case ('anillo') {
        <svg class="anillo" viewBox="0 0 120 120" role="img" [attr.aria-label]="textoAnillo()">
          <title>{{ textoAnillo() }}</title>
          <circle class="anillo__pista" cx="60" cy="60" r="50" />
          @if (arco() > 0) {
            <circle class="anillo__arco" [attr.data-tono]="tono() || null" cx="60" cy="60" r="50" transform="rotate(-90 60 60)"
              [attr.stroke-dasharray]="arco() + ' 400'" />
          }
          <text class="anillo__cifra" x="60" y="62" text-anchor="middle" dominant-baseline="middle">{{ numeroAnillo() }}<tspan dx="2" class="anillo__unidad">%</tspan></text>
        </svg>
      }
      @case ('pasos') {
        <div class="pasos" role="list">
          @for (p of g.partes; track $index; let i = $index, ultimo = $last) {
            <div class="tramo" role="listitem" [class.tramo--ultimo]="ultimo" [style.flex-grow]="pesoTramo(p)" [attr.data-tono]="p.tono || null"
              [title]="p.etiqueta + ': ' + diasTramo(p) + (p.nota ? ' · ' + p.nota : '')">
              <span class="tramo__hitos"><span>{{ hito(i) }}</span>@if (ultimo) { <span>{{ hito(i + 1) }}</span> }</span>
              <span class="tramo__linea" aria-hidden="true"><i></i></span>
              <strong class="tramo__dias">{{ diasTramo(p) }}</strong>
              <span class="tramo__nombre">{{ p.etiqueta }}</span>
              @if (p.nota) { <small class="tramo__nota">{{ p.nota }}</small> }
            </div>
          }
        </div>
      }
      @case ('barras') {
        <div class="barras" role="list">
          @for (p of g.partes; track $index) {
            <div class="barra" role="listitem" [title]="p.etiqueta + ': ' + texto(p) + (p.nota ? ' · ' + p.nota : '')">
              <span class="barra__etiqueta">{{ p.etiqueta }}</span>
              <span class="barra__pista" aria-hidden="true"><i [style.width.%]="anchoBarra(p)" [attr.data-tono]="p.tono || null"></i></span>
              <span class="barra__valor">{{ texto(p) }}</span>
            </div>
          }
        </div>
      }
      @case ('columnas') {
        <div class="columnas" role="list">
          @for (p of g.partes; track $index; let ultimo = $last) {
            <div class="columna" role="listitem" [class.columna--actual]="ultimo" [title]="p.etiqueta + ': ' + texto(p)">
              <span class="columna__valor">{{ texto(p) }}</span>
              <span class="columna__pista" aria-hidden="true"><i [style.height.%]="altoColumna(p)"></i></span>
              <span class="columna__mes">{{ p.etiqueta }}</span>
            </div>
          }
        </div>
      }
      @case ('apilada') {
        <div class="apilada">
          <div class="apilada__barra" aria-hidden="true">
            @for (p of g.partes; track $index) {
              @if ((p.valor ?? 0) > 0) { <i [style.flex-grow]="p.valor" [attr.data-tono]="p.tono || null" [title]="p.etiqueta + ': ' + texto(p)"></i> }
            }
          </div>
          <ul class="leyenda">
            @for (p of g.partes; track $index) {
              <li><i [attr.data-tono]="p.tono || null" aria-hidden="true"></i>{{ p.etiqueta }} <b>{{ texto(p) }}</b></li>
            }
          </ul>
        </div>
      }
    }
  `,
  styles: [`
    :host {
      --g-primario: #6a61e8; --g-pista: #ecebf2; --g-bien: #1f9d6b; --g-alerta: #d98a1c; --g-problema: #c2455a;
      --g-texto: var(--texto); --g-suave: var(--texto-suave); --g-fondo: var(--superficie);
      display: block; min-width: 0; color: var(--g-texto);
    }
    :host(.tv) { --g-primario: #8b85ff; --g-pista: #2a3243; --g-bien: #34d399; --g-alerta: #fbbf24; --g-problema: #f87171; --g-texto: #f3f5fa; --g-suave: #aeb6c8; --g-fondo: #161c29; }
    [data-tono='bien'] { --g-color: var(--g-bien); }
    [data-tono='alerta'] { --g-color: var(--g-alerta); }
    [data-tono='problema'] { --g-color: var(--g-problema); }

    /* Anillo */
    .anillo { display: block; width: 100%; height: 100%; max-height: 8.5rem; overflow: visible; }
    .anillo__pista { fill: none; stroke: var(--g-pista); stroke-width: 14; }
    .anillo__arco { fill: none; stroke: var(--g-color, var(--g-primario)); stroke-width: 14; stroke-linecap: round; }
    .anillo__cifra { fill: var(--g-texto); font-size: 30px; font-weight: 800; letter-spacing: -.03em; font-variant-numeric: tabular-nums; }
    .anillo__unidad { fill: var(--g-suave); font-size: 16px; font-weight: 700; }
    :host(.tv) .anillo { max-height: none; }

    /* Pasos del trámite */
    .pasos { display: flex; gap: 0; padding-top: .2rem; }
    .tramo { display: flex; min-width: 0; flex-basis: 0; flex-direction: column; gap: .15rem; }
    .tramo__hitos { display: flex; justify-content: space-between; gap: .4rem; color: var(--g-suave); font-size: .78rem; font-weight: 700; white-space: nowrap; }
    .tramo:not(.tramo--ultimo) .tramo__hitos span { overflow: hidden; text-overflow: ellipsis; }
    .tramo__linea { position: relative; display: block; height: 18px; margin: .1rem 0 .15rem; }
    .tramo__linea i { position: absolute; top: 6px; left: 0; right: 2px; height: 6px; border-radius: 3px; background: var(--g-color, var(--g-primario)); }
    .tramo__linea::before, .tramo--ultimo .tramo__linea::after {
      content: ''; position: absolute; z-index: 1; top: 1px; width: 16px; height: 16px; box-sizing: border-box;
      border: 3px solid var(--g-texto); border-radius: 50%; background: var(--g-fondo);
    }
    .tramo__linea::before { left: 0; }
    .tramo--ultimo .tramo__linea::after { right: 0; }
    .tramo__dias { font-size: 1.15rem; font-weight: 800; line-height: 1.1; font-variant-numeric: tabular-nums; }
    .tramo[data-tono='alerta'] .tramo__dias { color: var(--advertencia); }
    .tramo__nombre { font-size: .85rem; font-weight: 650; line-height: 1.2; }
    .tramo__nota { color: var(--g-suave); font-size: .78rem; }
    .tramo__dias, .tramo__nombre, .tramo__nota { padding: 0 .8rem 0 .15rem; }

    /* Barras horizontales */
    .barras { display: grid; grid-template-columns: minmax(0, max-content) minmax(3rem, 1fr) max-content; align-items: center; gap: .45rem .6rem; }
    .barra { display: contents; }
    .barra__etiqueta { overflow: hidden; font-size: .85rem; font-weight: 650; text-overflow: ellipsis; white-space: nowrap; }
    .barra__pista { display: block; height: 12px; border-radius: 6px; background: var(--g-pista); overflow: hidden; }
    .barra__pista i { display: block; height: 100%; border-radius: 6px; background: var(--g-color, var(--g-primario)); }
    .barra__valor { font-size: .85rem; font-weight: 750; text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }

    /* Columnas por mes */
    .columnas { display: flex; align-items: stretch; gap: 4px; height: 5.2rem; }
    .columna { display: flex; min-width: 0; flex: 1 1 0; flex-direction: column; align-items: center; gap: 2px; }
    .columna__valor { color: var(--g-suave); font-size: .72rem; font-weight: 700; font-variant-numeric: tabular-nums; }
    .columna__pista { position: relative; display: block; width: 100%; max-width: 2.2rem; flex: 1; }
    .columna__pista i { position: absolute; bottom: 0; left: 0; right: 0; min-height: 2px; border-radius: 4px 4px 0 0; background: color-mix(in srgb, var(--g-primario) 45%, transparent); }
    .columna--actual .columna__pista i { background: var(--g-primario); }
    .columna--actual .columna__valor { color: var(--g-texto); }
    .columna__mes { color: var(--g-suave); font-size: .72rem; }
    .columna--actual .columna__mes { color: var(--g-texto); font-weight: 750; }

    /* Barra apilada */
    .apilada { display: grid; gap: .5rem; }
    .apilada__barra { display: flex; gap: 2px; height: 16px; border-radius: 8px; background: var(--g-pista); overflow: hidden; }
    .apilada__barra i { flex-basis: 0; min-width: 4px; background: var(--g-color, var(--g-primario)); }
    .leyenda { display: flex; flex-wrap: wrap; gap: .25rem .9rem; margin: 0; padding: 0; list-style: none; font-size: .85rem; }
    .leyenda li { display: inline-flex; align-items: center; gap: .35rem; }
    .leyenda i { width: 10px; height: 10px; border-radius: 3px; background: var(--g-color, var(--g-primario)); }
    .leyenda b { font-variant-numeric: tabular-nums; }

    /* Televisor: todo crece con el alto de la pantalla; --tv-escala agranda los gráficos cuando la lámina tiene pocos cuadros. */
    :host(.tv) { --e: var(--tv-escala, 1); }
    :host(.tv) .tramo__hitos { font-size: calc(max(12px, 1.8vh) * var(--e)); }
    :host(.tv) .tramo__linea { height: calc(2.4vh * var(--e)); }
    :host(.tv) .tramo__linea i { top: calc(.8vh * var(--e)); height: calc(.8vh * var(--e)); border-radius: .4vh; }
    :host(.tv) .tramo__linea::before, :host(.tv) .tramo--ultimo .tramo__linea::after { width: calc(2.4vh * var(--e)); height: calc(2.4vh * var(--e)); border-width: .4vh; top: 0; }
    :host(.tv) .tramo__dias { font-size: calc(max(17px, 2.9vh) * var(--e)); }
    :host(.tv) .tramo[data-tono='alerta'] .tramo__dias { color: #fcd34d; }
    :host(.tv) .tramo__nombre { font-size: calc(max(13px, 1.9vh) * var(--e)); }
    :host(.tv) .tramo__nota { font-size: calc(max(12px, 1.7vh) * var(--e)); }
    :host(.tv) .barras { gap: calc(.9vh * var(--e)) 1.2vh; }
    :host(.tv) .barra__etiqueta, :host(.tv) .barra__valor { font-size: calc(max(13px, 2vh) * var(--e)); }
    :host(.tv) .barra__pista { height: calc(1.6vh * var(--e)); border-radius: 1vh; }
    :host(.tv) .barra__pista i { border-radius: 1vh; }
    :host(.tv) .columnas { height: 100%; min-height: 7vh; gap: .6vh; }
    :host(.tv) .columna__valor, :host(.tv) .columna__mes { font-size: calc(max(11px, 1.6vh) * var(--e)); }
    :host(.tv) .columna__pista { max-width: 5vh; }
    :host(.tv) .apilada { gap: 1vh; }
    :host(.tv) .apilada__barra { height: calc(2.4vh * var(--e)); border-radius: 1.2vh; }
    :host(.tv) .leyenda { gap: .4vh 2vh; font-size: calc(max(13px, 2vh) * var(--e)); }
    :host(.tv) .leyenda i { width: 1.5vh; height: 1.5vh; }

    /* Detalle: un poco más grande que en el cuadro. */
    :host(.detalle) .anillo { max-height: 10rem; }
    :host(.detalle) .columnas { height: 7rem; }
  `],
  host: { '[class.tv]': "modo() === 'tv'", '[class.detalle]': "modo() === 'detalle'" },
})
export class GraficoDashboardComponent {
  readonly grafico = input.required<GraficoDashboard>();
  /** Cifra del cuadro: el anillo la usa como porcentaje. */
  readonly valor = input<number | null>(null);
  readonly tono = input<string | undefined>('');
  readonly modo = input<'menu' | 'tv' | 'detalle'>('menu');

  private readonly circunferencia = 2 * Math.PI * 50;
  readonly arco = computed(() => {
    const v = this.valor();
    return v === null ? 0 : (Math.min(Math.max(v, 0), 100) / 100) * this.circunferencia;
  });
  readonly numeroAnillo = computed(() => {
    const v = this.valor();
    return v === null ? '—' : new Intl.NumberFormat('es-CL', { maximumFractionDigits: v >= 10 ? 0 : 1 }).format(v);
  });
  readonly textoAnillo = computed(() => (this.valor() === null ? 'Sin datos todavía' : `${this.numeroAnillo()} %`));

  /** Escala de las barras: el máximo que manda el servidor o la parte más grande. */
  private readonly maximo = computed(() => {
    const g = this.grafico();
    return g.maximo ?? Math.max(0, ...g.partes.map((p) => p.valor ?? 0));
  });

  texto(p: DetalleDashboard): string {
    if (p.valor === null) return p.unidad === 'dias' ? 'sin salidas' : '—';
    return formatoDashboard(p.valor, p.unidad as UnidadDashboard);
  }

  anchoBarra(p: DetalleDashboard): number {
    const max = this.maximo();
    if (p.valor === null || p.valor <= 0 || max <= 0) return 0;
    return Math.min(100, Math.max(2, (p.valor / max) * 100));
  }

  altoColumna(p: DetalleDashboard): number {
    const max = this.maximo();
    return max <= 0 || !p.valor ? 0 : (p.valor / max) * 100;
  }

  hito(i: number): string { return this.grafico().hitos?.[i] ?? ''; }

  diasTramo(p: DetalleDashboard): string { return p.valor === null ? 'sin datos' : formatoDashboard(p.valor, 'dias'); }

  /** Ancho de cada tramo según sus días, sin que el corto se vuelva ilegible. */
  pesoTramo(p: DetalleDashboard): number {
    const total = this.grafico().partes.reduce((s, x) => s + (x.valor ?? 0), 0);
    if (total <= 0) return 1;
    return Math.max(p.valor ?? 0, total * 0.6);
  }
}
