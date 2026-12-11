import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
import { DashboardMOP, IndicadorDashboard, LaminaDashboard, partesCifra, tendenciaDashboard } from '../../core/dashboard';
import { GraficoDashboardComponent } from './grafico-dashboard.component';

/**
 * Cuadros del dashboard. En el televisor («tv») muestra una lámina con letra grande y fondo oscuro;
 * en el menú muestra todas las láminas y cada cuadro abre su detalle. Solo se dibujan los cuadros con datos:
 * los que esperan datos cargados a mano van, en el menú, a una franja aparte.
 */
@Component({
  selector: 'app-tablero-dashboard',
  imports: [GraficoDashboardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @for (lamina of laminasConCuadros(); track lamina.titulo) {
      @let cuadros = indicadoresDe(lamina);
      <section class="lamina" [attr.aria-label]="lamina.titulo">
        @if (modo() === 'menu') { <h3 class="lamina__titulo">{{ lamina.titulo }}</h3> }
        <div class="cuadros" [attr.data-cantidad]="cuadros.length">
          @for (ind of cuadros; track ind.clave) {
            @let cifra = partes(ind);
            @let tendencia = tendenciaDe(ind);
            @let grafico = ind.grafico;
            <button type="button" class="cuadro" [attr.data-tono]="ind.tono || null"
              [disabled]="modo() === 'tv'" (click)="abrir.emit(ind)"
              [attr.aria-label]="ind.titulo + ' ' + cifra.numero + ' ' + cifra.unidad + '. ' + ind.texto">
              <span class="cuadro__titulo">{{ ind.titulo }}</span>
              @if (grafico?.tipo === 'anillo' && grafico) {
                <span class="cuadro__anillo">
                  <app-grafico-dashboard class="cuadro__circulo" [grafico]="grafico" [valor]="ind.valor" [tono]="ind.tono" [modo]="modoGrafico()" />
                  <span class="cuadro__texto">{{ ind.texto }}</span>
                </span>
              } @else {
                <span class="cuadro__cifra"><strong>{{ cifra.numero }}</strong>@if (cifra.unidad) {<small>{{ cifra.unidad }}</small>}</span>
                <span class="cuadro__texto">{{ ind.texto }}</span>
                @if (grafico && grafico.partes.length) {
                  <app-grafico-dashboard class="cuadro__grafico" [grafico]="grafico" [valor]="ind.valor" [tono]="ind.tono" [modo]="modoGrafico()" />
                }
              }
              <span class="cuadro__pie">
                @if (tendencia) {
                  <span class="tendencia"><b aria-hidden="true">{{ tendencia.flecha }}</b> {{ tendencia.texto }}</span>
                }
                <span>{{ ind.periodo }}</span>
              </span>
            </button>
          }
        </div>
      </section>
    }
    @if (modo() === 'menu' && pendientes().length) {
      <section class="pendientes" aria-labelledby="titulo-pendientes">
        <div class="pendientes__texto">
          <strong id="titulo-pendientes">Esperan datos que se cargan a mano ({{ pendientes().length }})</strong>
          <span class="texto-suave">{{ puedeCargar() ? 'Aparecen en el tablero apenas se ingresan. Toca uno para ver qué falta.' : 'Aparecen en el tablero cuando Ventas (MOP) cargue sus datos.' }}</span>
        </div>
        <div class="pendientes__lista">
          @for (ind of pendientes(); track ind.clave) {
            <button type="button" class="pendiente" (click)="abrir.emit(ind)">{{ ind.titulo }}</button>
          }
        </div>
        @if (puedeCargar()) { <button type="button" class="boton boton--secundario" (click)="cargarDatos.emit()">Cargar datos</button> }
      </section>
    }
  `,
  styles: [`
    :host { display: grid; gap: 1.4rem; }
    .lamina { display: grid; gap: .7rem; }
    .lamina__titulo { margin: 0; color: var(--texto-suave); font-size: .9rem; font-weight: 750; letter-spacing: .04em; text-transform: uppercase; }
    .cuadros { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: .9rem; }
    .cuadro {
      position: relative; display: flex; min-width: 0; min-height: 13rem; flex-direction: column; gap: .4rem;
      padding: 1rem 1.1rem 1rem 1.25rem; overflow: hidden;
      border: 1px solid var(--borde); border-radius: 16px; background: var(--superficie); color: var(--texto);
      text-align: left; font: inherit; cursor: pointer; box-shadow: var(--sombra);
    }
    .cuadro::before { content: ''; position: absolute; inset: 0 auto 0 0; width: 5px; background: var(--borde); }
    .cuadro:hover:not(:disabled) { border-color: var(--primario-borde); background: var(--hover); }
    .cuadro[data-tono='bien']::before { background: var(--exito); }
    .cuadro[data-tono='alerta']::before { background: #d98a1c; }
    .cuadro[data-tono='problema']::before { background: var(--peligro); }
    .cuadro__titulo { font-weight: 750; font-size: 1.02rem; line-height: 1.25; }
    .cuadro__cifra { display: flex; align-items: baseline; gap: .35rem; margin-top: .1rem; line-height: 1; white-space: nowrap; }
    .cuadro__cifra strong { font-size: 2.4rem; font-weight: 800; letter-spacing: -.03em; font-variant-numeric: tabular-nums; }
    .cuadro__cifra small { color: var(--texto-suave); font-size: 1.15rem; font-weight: 700; }
    .cuadro[data-tono='problema'] .cuadro__cifra strong { color: var(--peligro); }
    .cuadro[data-tono='alerta'] .cuadro__cifra strong { color: var(--advertencia); }
    .cuadro__texto { color: var(--texto-suave); font-size: .92rem; line-height: 1.35; }
    .cuadro__grafico { margin-top: .35rem; }
    .cuadro__anillo { display: grid; grid-template-columns: 8rem 1fr; align-items: center; gap: 1rem; margin-top: .2rem; }
    .cuadro__circulo { width: 8rem; height: 8rem; }
    .cuadro__anillo .cuadro__texto { color: var(--texto); font-size: 1rem; font-weight: 600; }
    .cuadro__pie { display: grid; gap: .1rem; margin-top: auto; padding-top: .3rem; color: var(--texto-suave); font-size: .82rem; }
    .tendencia b { color: var(--texto); }
    .pendientes {
      display: flex; flex-wrap: wrap; align-items: center; gap: .7rem 1.2rem; padding: .85rem 1.1rem;
      border: 1px dashed #d98a1c; border-radius: 14px; background: var(--advertencia-suave);
    }
    .pendientes__texto { display: grid; gap: .1rem; flex: 1 1 18rem; }
    .pendientes__texto span { font-size: .88rem; }
    .pendientes__lista { display: flex; flex-wrap: wrap; gap: .4rem; flex: 2 1 22rem; }
    .pendiente {
      min-height: 36px; padding: .3rem .75rem; border: 1px solid var(--borde); border-radius: 999px;
      background: var(--superficie); color: var(--texto); font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer;
    }
    .pendiente:hover { border-color: var(--primario-borde); background: var(--hover); }
    @media (max-width: 1100px) { .cuadros { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
    @media (max-width: 640px) { .cuadros { grid-template-columns: 1fr; } .cuadro { min-height: 0; } }

    /* Televisor: se lee a 4 o 5 metros. Las medidas siguen al alto de la pantalla y la grilla se ajusta a los cuadros que hay. */
    :host(.tv) { height: 100%; min-height: 0; grid-template-rows: minmax(0, 1fr); }
    :host(.tv) .lamina { height: 100%; min-height: 0; grid-template-rows: minmax(0, 1fr); }
    :host(.tv) .cuadros { height: 100%; grid-template-columns: repeat(3, minmax(0, 1fr)); grid-template-rows: repeat(2, minmax(0, 1fr)); gap: 1.6vh; }
    :host(.tv) .cuadros[data-cantidad='1'] { grid-template-columns: minmax(0, 1fr); grid-template-rows: minmax(0, 1fr); }
    :host(.tv) .cuadros[data-cantidad='2'] { grid-template-columns: repeat(2, minmax(0, 1fr)); grid-template-rows: minmax(0, 1fr); }
    :host(.tv) .cuadros[data-cantidad='3'] { grid-template-rows: minmax(0, 1fr); }
    :host(.tv) .cuadros[data-cantidad='4'] { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    :host(.tv) .cuadro {
      min-height: 0; gap: .5vh; padding: 1.8vh 2.2vh 1.6vh 3vh; overflow: hidden; border: 1px solid #2c3446; border-radius: 2vh;
      background: #161c29; color: #f3f5fa; box-shadow: none; cursor: default;
    }
    :host(.tv) .cuadro::before { width: .9vh; background: #3a4560; }
    :host(.tv) .cuadro[data-tono='bien']::before { background: #34d399; }
    :host(.tv) .cuadro[data-tono='alerta']::before { background: #fbbf24; }
    :host(.tv) .cuadro[data-tono='problema']::before { background: #f87171; }
    :host(.tv) .cuadro__titulo { font-size: max(18px, 2.9vh); line-height: 1.15; }
    :host(.tv) .cuadro__cifra { margin-top: .4vh; }
    :host(.tv) .cuadro__cifra strong { font-size: max(34px, 6.2vh); }
    :host(.tv) .cuadro__cifra small { color: #aeb6c8; font-size: max(18px, 3vh); }
    :host(.tv) .cuadro[data-tono='problema'] .cuadro__cifra strong { color: #fca5a5; }
    :host(.tv) .cuadro[data-tono='alerta'] .cuadro__cifra strong { color: #fcd34d; }
    :host(.tv) .cuadro[data-tono='bien'] .cuadro__cifra strong { color: #a7f3d0; }
    :host(.tv) .cuadro__texto { color: #c9d0de; font-size: max(15px, 2.2vh); line-height: 1.3; }
    :host(.tv) .cuadro__grafico { flex: 1 1 auto; min-height: 0; margin-top: .6vh; }
    :host(.tv) .cuadro__anillo { flex: 1 1 auto; min-height: 0; grid-template-columns: auto 1fr; gap: 2.4vh; }
    :host(.tv) .cuadro__circulo { width: auto; height: 100%; max-height: 22vh; aspect-ratio: 1; }
    :host(.tv) .cuadro__anillo .cuadro__texto { color: #f3f5fa; font-size: max(17px, 2.8vh); }
        :host(.tv) .cuadros[data-cantidad='1'] app-grafico-dashboard, :host(.tv) .cuadros[data-cantidad='2'] app-grafico-dashboard { --tv-escala: 1.5; }
    :host(.tv) .cuadro__pie { display: flex; flex-wrap: wrap; gap: 0 1.6vh; color: #aeb6c8; font-size: max(13px, 1.9vh); }
    :host(.tv) .tendencia b { color: #f3f5fa; }
  `],
  host: { '[class.tv]': "modo() === 'tv'" },
})
export class TableroDashboardComponent {
  readonly datos = input.required<DashboardMOP>();
  readonly laminas = input.required<readonly LaminaDashboard[]>();
  readonly modo = input<'tv' | 'menu'>('menu');
  readonly abrir = output<IndicadorDashboard>();
  readonly cargarDatos = output<void>();
  readonly puedeCargar = input(true);

  private readonly porClave = computed(() => new Map(this.datos().indicadores.map((ind) => [ind.clave, ind])));
  readonly laminasConCuadros = computed(() => this.laminas().filter((l) => this.indicadoresDe(l).length > 0));
  readonly pendientes = computed(() => this.datos().indicadores.filter((ind) => !ind.listo));
  readonly modoGrafico = computed(() => (this.modo() === 'tv' ? 'tv' : 'menu'));

  indicadoresDe(lamina: LaminaDashboard): IndicadorDashboard[] {
    return lamina.claves.flatMap((clave) => {
      const ind = this.porClave().get(clave);
      return ind?.listo ? [ind] : [];
    });
  }

  partes(ind: IndicadorDashboard) { return partesCifra(ind.valor, ind.unidad); }

  tendenciaDe(ind: IndicadorDashboard) { return tendenciaDashboard(ind); }
}
