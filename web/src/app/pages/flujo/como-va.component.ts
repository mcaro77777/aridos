import { DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';

type Etapa = { clave: string; paso: string; casos: number; promedioDias: number | null; detenidos: number };
type Tiempos = { desde: string; etapas: Etapa[]; encuestas: Record<'1' | '2' | '3', number>; conEncuesta: boolean };

const dibujos: Record<string, string> = { memo_emitido: '🏦', pendiente_giro: '🏛️', pendiente_pago: '💵', pendiente_visacion: '🧾', autorizado: '🚚' };

/** Administración: cuánto se demora cada paso y dónde se quedan esperando los vecinos. */
@Component({
  selector: 'app-como-va',
  imports: [DatePipe, DecimalPipe, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="tarjeta tarjeta__contenido como-va" [attr.aria-busy]="cargando()" aria-labelledby="titulo-como-va">
      <header class="cabecera">
        <div>
          <h2 id="titulo-como-va">¿Dónde se traban los trámites?</h2>
          @if (datos(); as d) { <p class="suave">Trámites creados desde el {{ d.desde | date:'dd/MM/yyyy' }} (últimos 90 días).</p> }
        </div>
        <div class="acciones">
          <a class="boton boton--secundario" routerLink="/como-funciona" target="_blank" rel="noopener">🖨️ Afiche para ventanilla</a>
          <button class="boton boton--texto" type="button" (click)="cargar()" [disabled]="cargando()">Actualizar</button>
        </div>
      </header>
      @if (error()) {
        <p class="alerta alerta--error" role="alert">{{ error() }} <button class="boton boton--texto" type="button" (click)="cargar()">Reintentar</button></p>
      } @else if (cargando() && !datos()) {
        <p role="status">Calculando tiempos…</p>
      } @else if (datos(); as d) {
        @if (masLento(); as lento) {
          <p class="destacado">🐢 El paso más lento es <strong>{{ lento.paso }}</strong>: toma {{ dias(lento.promedioDias) }} en promedio.</p>
        } @else if (hayMedidas()) {
          <p class="destacado destacado--bien">👍 Todos los pasos toman menos de 1 día en promedio.</p>
        } @else {
          <p class="suave">Todavía no hay trámites suficientes para calcular tiempos.</p>
        }
        <ol class="etapas">
          @for (e of d.etapas; track e.clave) {
            <li [class.lenta]="e.clave === masLento()?.clave">
              <span class="dibujo" aria-hidden="true">{{ dibujo(e.clave) }}</span>
              <div class="paso">
                <strong>{{ e.paso }}</strong>
                <small>{{ e.casos === 1 ? '1 trámite medido' : (e.casos | number) + ' trámites medidos' }}</small>
              </div>
              <div class="cifra"><strong>{{ e.promedioDias === null ? '—' : dias(e.promedioDias) }}</strong><small>en promedio</small></div>
              <div class="cifra" [class.espera]="e.detenidos > 0"><strong>{{ e.detenidos | number }}</strong><small>esperando ahora</small></div>
            </li>
          }
        </ol>
        <section class="encuesta" aria-labelledby="titulo-encuesta">
          <h3 id="titulo-encuesta">¿Cómo les fue a los vecinos?</h3>
          @if (!d.conEncuesta) {
            <p class="suave">Para ver las caritas, aplica la migración de la encuesta (documentacion/migracion_encuesta_tramite_aridos.sql).</p>
          } @else if (totalEncuestas() === 0) {
            <p class="suave">Aún nadie responde. La pregunta llega en el correo de la entrega final.</p>
          } @else {
            <div class="caritas">
              <div><span aria-hidden="true">😀</span><strong>{{ d.encuestas['3'] }}</strong><small>Bien</small></div>
              <div><span aria-hidden="true">😐</span><strong>{{ d.encuestas['2'] }}</strong><small>Más o menos</small></div>
              <div><span aria-hidden="true">🙁</span><strong>{{ d.encuestas['1'] }}</strong><small>Mal</small></div>
            </div>
          }
        </section>
      }
    </section>
  `,
  styles: [`
    .como-va { display: grid; gap: 1rem; }
    .cabecera { display: flex; flex-wrap: wrap; align-items: start; justify-content: space-between; gap: .75rem; }
    .cabecera h2 { margin: 0; }
    .acciones { display: flex; flex-wrap: wrap; gap: .5rem; }
    .suave { margin: .2rem 0 0; color: var(--texto-suave); }
    .destacado { margin: 0; padding: .7rem .9rem; border-radius: 12px; background: #fff7ed; border: 1px solid #f59e0b; font-size: 1.05rem; }
    .etapas { display: grid; gap: .5rem; margin: 0; padding: 0; list-style: none; }
    .etapas li { display: grid; grid-template-columns: auto 1fr 11rem 8rem; align-items: center; gap: .8rem; padding: .7rem .9rem; border: 1px solid var(--borde); border-radius: 12px; }
    .destacado--bien { background: #ecfdf5; border-color: #10b981; }
    .etapas li.lenta { border: 2px solid #f59e0b; background: #fffbeb; }
    .dibujo { font-size: 1.9rem; line-height: 1; }
    .paso small, .cifra small { display: block; color: var(--texto-suave); }
    .cifra { text-align: right; }
    .cifra strong { font-size: 1.3rem; white-space: nowrap; }
    .cifra.espera strong { color: #b45309; }
    .encuesta h3 { margin: 0 0 .5rem; }
    .caritas { display: flex; flex-wrap: wrap; gap: .6rem; }
    .caritas div { display: grid; justify-items: center; min-width: 6.5rem; padding: .6rem .9rem; border: 1px solid var(--borde); border-radius: 12px; }
    .caritas span { font-size: 2rem; line-height: 1; }
    .caritas strong { font-size: 1.4rem; }
    .caritas small { color: var(--texto-suave); }
    @media (max-width: 640px) {
      .etapas li { grid-template-columns: auto 1fr 1fr; }
      .etapas .paso { grid-column: 2 / -1; }
      .etapas .dibujo { grid-row: span 2; }
      .etapas .cifra { text-align: left; }
    }
  `],
})
export class ComoVaComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  readonly datos = signal<Tiempos | null>(null);
  readonly cargando = signal(false);
  readonly error = signal('');
  private readonly medidas = computed(() => (this.datos()?.etapas ?? []).filter((e) => e.promedioDias !== null && e.casos > 0));
  readonly hayMedidas = computed(() => this.medidas().length > 0);
  /** El paso más lento, solo si toma 1 día o más: bajo eso no vale la pena alarmar. */
  readonly masLento = computed(() => {
    const lento = this.medidas().reduce<Etapa | null>((max, e) => !max || (e.promedioDias ?? 0) > (max.promedioDias ?? 0) ? e : max, null);
    return lento && (lento.promedioDias ?? 0) >= 1 ? lento : null;
  });
  readonly totalEncuestas = computed(() => {
    const e = this.datos()?.encuestas;
    return e ? e['1'] + e['2'] + e['3'] : 0;
  });

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    this.cargando.set(true);
    this.error.set('');
    this.http.get<Tiempos>('/api/tramites-municipales/tiempos').pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (d) => this.datos.set(d),
      error: (err) => this.error.set(mensajeError(err, 'No pudimos calcular los tiempos.')),
    });
  }

  dibujo(clave: string): string { return dibujos[clave] ?? '•'; }

  dias(valor: number | null): string {
    if (valor === null) return '—';
    if (valor < 1) return 'menos de 1 día';
    const texto = valor.toLocaleString('es-CL', { maximumFractionDigits: 1 });
    return valor === 1 ? '1 día' : `${texto} días`;
  }
}
