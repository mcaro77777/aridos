import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { finalize } from 'rxjs';
import { DashboardMOP, formatoDashboard, horaRapaNui, IndicadorDashboard, laminasDashboard, recargaDashboardMs, tendenciaDashboard } from '../../core/dashboard';
import { mensajeError } from '../../core/errores';
import { IconoComponent } from '../../shared/icono.component';
import { ConfiguracionPantallaComponent } from './configuracion-pantalla.component';
import { DatosDashboardComponent } from './datos-dashboard.component';
import { GraficoDashboardComponent } from './grafico-dashboard.component';
import { TableroDashboardComponent } from './tablero-dashboard.component';

type Vista = 'indicadores' | 'datos' | 'pantalla';

/** Menú Dashboard del MOP y de Administración: los indicadores con sus gráficos, la carga de datos y el enlace del televisor. */
@Component({
  selector: 'app-dashboard',
  imports: [IconoComponent, TableroDashboardComponent, DatosDashboardComponent, ConfiguracionPantallaComponent, GraficoDashboardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="dashboard">
      <div class="barra">
        @if (soloVer()) {
          <span></span>
        } @else {
          <div class="segmentos" role="group" aria-label="Secciones del dashboard">
            <button type="button" [attr.aria-pressed]="vista() === 'indicadores'" (click)="vista.set('indicadores')">Indicadores</button>
            <button type="button" [attr.aria-pressed]="vista() === 'datos'" (click)="vista.set('datos')">Cargar datos</button>
            @if (administrar()) {
              <button type="button" [attr.aria-pressed]="vista() === 'pantalla'" (click)="vista.set('pantalla')">Pantalla</button>
            }
          </div>
        }
        @if (vista() === 'indicadores') {
          <div class="acciones">
            @if (conResumen() && !soloVer()) { <button class="boton boton--secundario" type="button" (click)="verResumen.emit()"><app-icono nombre="grafico" /> Resumen de trámites</button> }
            <a class="boton boton--secundario" href="/pantalla" target="_blank" rel="noopener">📺 Ver como televisor</a>
            <button class="boton boton--texto" type="button" (click)="cargar()" [disabled]="cargando()">Actualizar</button>
          </div>
        }
      </div>

      @switch (vista()) {
        @case ('indicadores') {
          @if (error()) {
            <p class="alerta alerta--error" role="alert">{{ error() }} <button class="boton boton--texto" type="button" (click)="cargar()">Reintentar</button></p>
          }
          @if (datos(); as d) {
            <p class="resumen texto-suave">
              Cifras de <strong>{{ d.mes }}</strong>. Las flechas comparan con {{ d.mesAnterior }}.
              Actualizado a las {{ hora(d.generadoEn) }}; se renueva solo cada 5 minutos. Toca un cuadro para ver el detalle.
            </p>
            <app-tablero-dashboard [datos]="d" [laminas]="laminas" (abrir)="detalle.set($event)" (cargarDatos)="vista.set('datos')" [puedeCargar]="!soloVer()" />
          } @else if (!error()) {
            <p class="tarjeta cargando" role="status">Calculando indicadores…</p>
          }
        }
        @case ('datos') { <app-datos-dashboard (cambio)="cargar()" /> }
        @case ('pantalla') { <app-configuracion-pantalla (cambio)="cargar()" /> }
      }
    </div>

    @if (detalle(); as ind) {
      <div class="modal-fondo" (click)="detalle.set(null)" (keydown.escape)="detalle.set(null)">
        <section class="modal" role="dialog" aria-modal="true" aria-labelledby="titulo-detalle" (click)="$event.stopPropagation()">
          <div class="modal__cabecera">
            <div>
              <h2 id="titulo-detalle">{{ ind.titulo }}</h2>
              <small class="texto-suave">{{ ind.listo ? ind.periodo : 'Falta cargar datos' }}</small>
            </div>
            <button class="cerrar-modal" type="button" (click)="detalle.set(null)" aria-label="Cerrar" autofocus><app-icono nombre="cerrar" /></button>
          </div>
          <div class="modal__cuerpo detalle">
            @if (ind.listo) {
              <p class="cifra"><strong>{{ valor(ind.valor, ind) }}</strong> <span>{{ ind.texto }}</span></p>
              @if (tendencia(ind); as t) { <p class="texto-suave">{{ t.flecha }} {{ t.texto }}</p> }
              @if (ind.grafico && (ind.grafico.tipo === 'anillo' || ind.grafico.partes.length)) {
                <app-grafico-dashboard class="grafico-detalle" [class.grafico-detalle--anillo]="ind.grafico.tipo === 'anillo'"
                  [grafico]="ind.grafico" [valor]="ind.valor" [tono]="ind.tono" modo="detalle" />
              }
              @if (ind.detalle.length) {
                <table class="tabla">
                  <tbody>
                    @for (d of ind.detalle; track $index) {
                      <tr [attr.data-tono]="d.tono || null">
                        <th scope="row">{{ d.etiqueta }}</th>
                        <td class="numero">{{ valorDetalle(d.valor, d.unidad) }}</td>
                        <td class="texto-suave">{{ d.nota }}</td>
                      </tr>
                    }
                  </tbody>
                </table>
              }
            } @else {
              @if (soloVer()) {
                <p class="alerta alerta--info">Este indicador aparece cuando Ventas (MOP) cargue sus datos.</p>
              } @else {
                <p class="alerta alerta--info">{{ ind.falta }}</p>
                <button class="boton" type="button" (click)="detalle.set(null); vista.set('datos')">Ir a cargar datos</button>
              }
            }
            <h3>¿De dónde sale esta cifra?</h3>
            <p class="texto-suave">{{ ind.calculo }}</p>
          </div>
        </section>
      </div>
    }
  `,
  styles: [`
    .dashboard { display: grid; gap: 1rem; }
    .barra { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem; }
    .segmentos { display: flex; flex-wrap: wrap; gap: .45rem; }
    .segmentos button { min-height: 44px; padding: .4rem .95rem; border: 1px solid var(--borde); border-radius: var(--radio-control); background: var(--superficie); color: var(--texto-suave); font-weight: 650; cursor: pointer; }
    .segmentos button:hover { background: var(--hover); }
    .segmentos button[aria-pressed='true'] { background: var(--primario-suave); border-color: var(--primario-borde); color: var(--primario-oscuro); }
    .resumen { margin: 0; }
    .alerta { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; }
    .modal__cabecera small { display: block; }
    .detalle { display: grid; gap: .8rem; }
    .detalle p, .detalle h3 { margin: 0; }
    .cifra { display: flex; flex-wrap: wrap; align-items: baseline; gap: .6rem; }
    .cifra strong { font-size: 2.2rem; letter-spacing: -.03em; }
    .grafico-detalle { padding: .4rem 0; }
    .grafico-detalle--anillo { width: 10rem; height: 10rem; }
    .detalle .tabla { white-space: normal; }
    .detalle .tabla th { width: 45%; color: var(--texto); font-size: .92rem; font-weight: 650; text-transform: none; letter-spacing: 0; background: none; }
    .detalle .tabla td.numero { white-space: nowrap; font-weight: 700; }
    tr[data-tono='problema'] td.numero { color: var(--peligro); }
    tr[data-tono='alerta'] td.numero { color: var(--advertencia); }
    tr[data-tono='bien'] td.numero { color: var(--exito); }
  `],
})
export class DashboardComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  /** Administración ve además la pestaña del enlace del televisor y las reglas. */
  readonly administrar = input(false);
  /** En el MOP, el Resumen de trámites se abre desde aquí. */
  readonly conResumen = input(false);
  /** Módulo Estadísticas: solo los indicadores, sin cargar datos ni configurar el televisor. */
  readonly soloVer = input(false);
  readonly verResumen = output<void>();
  readonly laminas = laminasDashboard;
  readonly vista = signal<Vista>('indicadores');
  readonly datos = signal<DashboardMOP | null>(null);
  readonly detalle = signal<IndicadorDashboard | null>(null);
  readonly cargando = signal(false);
  readonly error = signal('');

  ngOnInit(): void {
    this.cargar();
    const recarga = setInterval(() => this.cargar(), recargaDashboardMs);
    this.destruccion.onDestroy(() => clearInterval(recarga));
  }

  cargar(): void {
    this.cargando.set(true);
    this.http.get<DashboardMOP>('/api/dashboard').pipe(finalize(() => this.cargando.set(false)), takeUntilDestroyed(this.destruccion)).subscribe({
      next: (d) => {
        this.datos.set(d);
        this.error.set('');
        const abierto = this.detalle();
        if (abierto) this.detalle.set(d.indicadores.find((i) => i.clave === abierto.clave) ?? null);
      },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos calcular los indicadores.')),
    });
  }

  hora(fecha: string): string { return horaRapaNui(fecha); }
  valor(v: number | null, ind: IndicadorDashboard): string { return formatoDashboard(v, ind.unidad); }
  valorDetalle(v: number | null, unidad: IndicadorDashboard['unidad']): string { return formatoDashboard(v, unidad); }
  tendencia(ind: IndicadorDashboard) { return tendenciaDashboard(ind); }
}
