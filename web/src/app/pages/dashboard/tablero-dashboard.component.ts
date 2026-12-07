import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { DashboardMOP, IndicadorDashboard, LaminaDashboard, partesCifra, tendenciaDashboard } from '../../core/dashboard';

/**
 * Cuadros del dashboard. En el televisor («tv») muestra una lámina con letra grande y fondo oscuro;
 * en el menú muestra todas las láminas y cada cuadro abre su detalle.
 */
@Component({
  selector: 'app-tablero-dashboard',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (lamina of laminasVisibles(); track lamina.titulo) {
      <section class="lamina" [attr.aria-label]="lamina.titulo">
        @if (modo() === 'menu') { <h3 class="lamina__titulo">{{ lamina.titulo }}</h3> }
        <div class="cuadros">
          @for (ind of indicadoresDe(lamina); track ind.clave) {
            @let cifra = partes(ind);
            @let tendencia = tendenciaDe(ind);
            <button type="button" class="cuadro" [class.cuadro--falta]="!ind.listo" [attr.data-tono]="ind.listo ? (ind.tono || null) : null"
              [disabled]="modo() === 'tv'" (click)="abrir.emit(ind)"
              [attr.aria-label]="ind.titulo + ': ' + (ind.listo ? cifra.numero + ' ' + cifra.unidad + '. ' + ind.texto : 'falta cargar datos')">
              <span class="cuadro__titulo">{{ ind.titulo }}</span>
              @if (ind.listo) {
                <span class="cuadro__cifra"><strong>{{ cifra.numero }}</strong>@if (cifra.unidad) {<small>{{ cifra.unidad }}</small>}</span>
                <span class="cuadro__texto">{{ ind.texto }}</span>
                <span class="cuadro__pie">
                  @if (tendencia) {
                    <span class="tendencia"><b aria-hidden="true">{{ tendencia.flecha }}</b> {{ tendencia.texto }}</span>
                  }
                  <span>{{ ind.periodo }}</span>
                </span>
              } @else {
                <span class="cuadro__cifra cuadro__cifra--falta"><strong>Falta cargar datos</strong></span>
                <span class="cuadro__texto">{{ modo() === 'tv' ? 'Se mostrará cuando se ingresen en el sistema.' : ind.falta }}</span>
              }
            </button>
          }
        </div>
      </section>
    }
  `,
  styles: [`
    :host { display: grid; gap: 1.4rem; }
    .lamina { display: grid; gap: .7rem; }
    .lamina__titulo { margin: 0; color: var(--texto-suave); font-size: .9rem; font-weight: 750; letter-spacing: .04em; text-transform: uppercase; }
    .cuadros { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: .9rem; }
    .cuadro {
      position: relative; display: flex; min-width: 0; min-height: 11rem; flex-direction: column; gap: .3rem;
      padding: 1rem 1.1rem 1rem 1.25rem; overflow: hidden;
      border: 1px solid var(--borde); border-radius: 16px; background: var(--superficie); color: var(--texto);
      text-align: left; font: inherit; cursor: pointer; box-shadow: var(--sombra);
    }
    .cuadro::before { content: ''; position: absolute; inset: 0 auto 0 0; width: 5px; background: var(--borde); }
    .cuadro:hover:not(:disabled) { border-color: var(--primario-borde); background: var(--hover); }
    .cuadro[data-tono='bien']::before { background: var(--exito); }
    .cuadro[data-tono='alerta']::before { background: #d98a1c; }
    .cuadro[data-tono='problema']::before { background: var(--peligro); }
    .cuadro--falta { border: 2px dashed #d98a1c; background: var(--advertencia-suave); box-shadow: none; }
    .cuadro--falta::before { display: none; }
    .cuadro__titulo { font-weight: 750; font-size: 1rem; line-height: 1.25; }
    .cuadro__cifra { display: flex; align-items: baseline; gap: .35rem; margin-top: .15rem; line-height: 1; white-space: nowrap; }
    .cuadro__cifra strong { font-size: 2.6rem; font-weight: 800; letter-spacing: -.03em; font-variant-numeric: tabular-nums; }
    .cuadro__cifra small { color: var(--texto-suave); font-size: 1.2rem; font-weight: 700; }
    .cuadro[data-tono='problema'] .cuadro__cifra strong { color: var(--peligro); }
    .cuadro[data-tono='alerta'] .cuadro__cifra strong { color: var(--advertencia); }
    .cuadro__cifra--falta strong { color: var(--advertencia); font-size: 1.35rem; letter-spacing: 0; white-space: normal; }
    .cuadro__texto { color: var(--texto-suave); font-size: .92rem; line-height: 1.35; }
    .cuadro__pie { display: grid; margin-top: auto; padding-top: .3rem; color: var(--texto-suave); font-size: .82rem; }
    .tendencia b { color: var(--texto); }
    @media (max-width: 1100px) { .cuadros { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    @media (max-width: 640px) { .cuadros { grid-template-columns: 1fr; } .cuadro { min-height: 0; } }

    /* Televisor: se lee a 4 o 5 metros. Las medidas siguen al alto de la pantalla. */
    :host(.tv) { height: 100%; }
    :host(.tv) .lamina { height: 100%; }
    :host(.tv) .cuadros { height: 100%; grid-template-columns: repeat(3, minmax(0, 1fr)); grid-template-rows: repeat(2, minmax(0, 1fr)); gap: 1.6vh; }
    :host(.tv) .cuadro {
      min-height: 0; gap: .8vh; padding: 2.4vh 2.2vh 2.2vh 3vh; border: 1px solid #2c3446; border-radius: 2vh;
      background: #161c29; color: #f3f5fa; box-shadow: none; cursor: default;
    }
    :host(.tv) .cuadro::before { width: .9vh; background: #3a4560; }
    :host(.tv) .cuadro[data-tono='bien']::before { background: #34d399; }
    :host(.tv) .cuadro[data-tono='alerta']::before { background: #fbbf24; }
    :host(.tv) .cuadro[data-tono='problema']::before { background: #f87171; }
    :host(.tv) .cuadro--falta { border: .35vh dashed #fbbf24; background: #1d1a12; }
    :host(.tv) .cuadro__titulo { font-size: max(28px, 3.6vh); }
    :host(.tv) .cuadro__cifra { margin-top: .6vh; }
    :host(.tv) .cuadro__cifra strong { font-size: max(72px, 10vh); }
    :host(.tv) .cuadro__cifra small { color: #aeb6c8; font-size: max(32px, 4.4vh); }
    :host(.tv) .cuadro[data-tono='problema'] .cuadro__cifra strong { color: #fca5a5; }
    :host(.tv) .cuadro[data-tono='alerta'] .cuadro__cifra strong { color: #fcd34d; }
    :host(.tv) .cuadro[data-tono='bien'] .cuadro__cifra strong { color: #a7f3d0; }
    :host(.tv) .cuadro__cifra--falta strong { color: #fcd34d; font-size: max(40px, 5.6vh); }
    :host(.tv) .cuadro__texto { color: #c9d0de; font-size: max(22px, 2.8vh); }
    :host(.tv) .cuadro__pie { color: #aeb6c8; font-size: max(20px, 2.5vh); }
    :host(.tv) .tendencia b { color: #f3f5fa; }
  `],
  host: { '[class.tv]': "modo() === 'tv'" },
})
export class TableroDashboardComponent {
  readonly datos = input.required<DashboardMOP>();
  readonly laminas = input.required<readonly LaminaDashboard[]>();
  readonly modo = input<'tv' | 'menu'>('menu');
  readonly abrir = output<IndicadorDashboard>();

  readonly laminasVisibles = computed(() => this.laminas());
  private readonly porClave = computed(() => new Map(this.datos().indicadores.map((ind) => [ind.clave, ind])));

  indicadoresDe(lamina: LaminaDashboard): IndicadorDashboard[] {
    return lamina.claves.flatMap((clave) => this.porClave().get(clave) ?? []);
  }

  partes(ind: IndicadorDashboard) { return partesCifra(ind.valor, ind.unidad); }

  tendenciaDe(ind: IndicadorDashboard) { return tendenciaDashboard(ind); }
}
