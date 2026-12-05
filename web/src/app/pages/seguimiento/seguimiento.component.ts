import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute } from '@angular/router';
import { mensajeError } from '../../core/errores';
import { camionadas } from '../../core/materiales';
import { nombresEstadoTramite, queHacerVecino } from '../../core/tramite-municipal';
import { AyudaComponent } from '../../shared/ayuda.component';
import { MaterialComponent } from '../../shared/material.component';
import { PasosTramiteComponent } from '../../shared/pasos-tramite.component';

interface MaterialSeguimiento { material: string; cantidadM3: number; entregadoM3: number; }
interface Seguimiento {
  folio: string; estado: keyof typeof nombresEstadoTramite; creadoEn: string; total: number; giro: string; fechaPago: string;
  planta: string; ubicacion: string; fechaRetiro: string; m3PorCamion: number; materiales: MaterialSeguimiento[];
}

/** Página pública: el vecino abre el QR de su papel y ve en qué va su trámite, sin clave. */
@Component({
  selector: 'app-seguimiento',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, PasosTramiteComponent, MaterialComponent, AyudaComponent],
  template: `
    <main class="pagina">
      <header class="cabecera">
        <span class="marca" aria-hidden="true">A</span>
        <div><small>Control de Áridos · Rapa Nui</small><h1>¿En qué va mi trámite?</h1></div>
      </header>
      @if (cargando()) {
        <p class="tarjeta mensaje" role="status">Buscando tu trámite…</p>
      } @else if (error()) {
        <section class="tarjeta mensaje" role="alert">
          <h2>No pudimos mostrar tu trámite</h2>
          <p>{{ error() }}</p>
          <button class="boton" type="button" (click)="cargar()">Intentar de nuevo</button>
        </section>
      } @else if (datos(); as t) {
        <section class="tarjeta estado" [attr.data-estado]="t.estado" aria-labelledby="titulo-estado">
          <p class="folio">Folio <strong>{{ t.folio }}</strong><app-ayuda termino="folio" etiqueta="Folio" /></p>
          <h2 id="titulo-estado">{{ titulo() }}</h2>
          <div class="ahora"><small>Ahora te toca</small><p>{{ queHacer() }}</p></div>
          <app-pasos-tramite [estado]="t.estado" />
        </section>

        @if (t.materiales.length) {
          <section class="tarjeta" aria-labelledby="titulo-material">
            <h2 id="titulo-material">Tu material</h2>
            <ul class="materiales">
              @for (m of t.materiales; track m.material) {
                <li>
                  <div class="fila"><app-material [nombre]="m.material" />
                    <span><strong>{{ m.cantidadM3 | number:'1.0-3' }} m³</strong><app-ayuda termino="m3" etiqueta="m³" />
                      @if (camion(m.cantidadM3, t.m3PorCamion); as c) { <small>· más o menos {{ c }}</small> }</span></div>
                  @if (t.estado !== 'anulado') {
                    <div class="barra" role="progressbar" [attr.aria-valuenow]="porcentaje(m)" aria-valuemin="0" aria-valuemax="100"
                      [attr.aria-label]="'Retirado ' + porcentaje(m) + '%'"><span [style.width.%]="porcentaje(m)"></span></div>
                    <small class="detalle">
                      @if (m.entregadoM3 <= 0) { Todavía no retiras este material. }
                      @else if (m.entregadoM3 >= m.cantidadM3) { ✓ Ya lo retiraste todo. }
                      @else { Ya retiraste {{ m.entregadoM3 | number:'1.0-3' }} m³. Te quedan <strong>{{ m.cantidadM3 - m.entregadoM3 | number:'1.0-3' }} m³</strong>. }
                    </small>
                  }
                </li>
              }
            </ul>
          </section>
        }

        <section class="tarjeta" aria-labelledby="titulo-datos">
          <h2 id="titulo-datos">Datos del trámite</h2>
          <dl class="datos">
            <div><dt>Dónde retiras<app-ayuda termino="planta" etiqueta="Planta" /></dt><dd>{{ t.planta }}@if (t.ubicacion) { <small>{{ t.ubicacion }}</small> }</dd></div>
            @if (t.fechaRetiro) { <div><dt>Fecha de retiro acordada</dt><dd>{{ t.fechaRetiro | date:'dd/MM/yyyy':'UTC' }}</dd></div> }
            <div><dt>Total a pagar</dt><dd>{{ t.total | currency:'CLP':'symbol-narrow':'1.0-0' }}</dd></div>
            @if (t.giro) { <div><dt>Giro<app-ayuda termino="giro" etiqueta="Giro" /></dt><dd>{{ t.giro }}</dd></div> }
            @if (t.fechaPago) { <div><dt>Pagaste el</dt><dd>{{ t.fechaPago | date:'dd/MM/yyyy':'UTC' }}</dd></div> }
            <div><dt>Solicitud hecha el</dt><dd>{{ t.creadoEn | date:'dd/MM/yyyy' }}</dd></div>
          </dl>
          <p class="nota">Lleva siempre tu cédula. Si tienes dudas, acércate al MOP y muestra este folio.</p>
        </section>
        <div class="acciones solo-pantalla">
          <button class="boton boton--secundario" type="button" (click)="cargar()">Actualizar</button>
          <button class="boton boton--secundario" type="button" (click)="imprimir()">Imprimir</button>
        </div>
      }
    </main>
  `,
  styles: [`
    :host { display: block; min-height: 100vh; background: var(--fondo); }
    .pagina { display: grid; gap: .9rem; max-width: 44rem; margin: 0 auto; padding: 1rem 1rem 2.5rem; }
    .cabecera { display: flex; align-items: center; gap: .75rem; }
    .cabecera small { color: var(--texto-suave); }
    .cabecera h1 { margin: 0; font-size: 1.5rem; }
    .marca { display: grid; place-items: center; width: 2.4rem; height: 2.4rem; border-radius: 12px; background: var(--primario); color: #fff; font-weight: 800; }
    .tarjeta { display: grid; gap: .75rem; padding: 1rem 1.1rem; border: 1px solid var(--borde); border-radius: var(--radio); background: var(--superficie); box-shadow: var(--sombra); }
    .tarjeta h2 { margin: 0; font-size: 1.15rem; }
    .mensaje { text-align: center; }
    .folio { margin: 0; color: var(--texto-suave); }
    .estado h2 { font-size: 1.45rem; }
    .ahora { padding: .85rem 1rem; border-radius: var(--radio-control); background: var(--primario-suave); border: 1px solid var(--primario-borde); }
    .ahora small { display: block; font-weight: 700; color: var(--primario); text-transform: uppercase; letter-spacing: .04em; font-size: .75rem; }
    .ahora p { margin: .2rem 0 0; font-size: 1.15rem; font-weight: 600; line-height: 1.45; }
    .estado[data-estado='entregado'] .ahora { background: var(--exito-suave); border-color: var(--exito-suave); }
    .estado[data-estado='entregado'] .ahora small { color: var(--exito); }
    .estado[data-estado='anulado'] .ahora { background: var(--peligro-suave); border-color: var(--peligro-suave); }
    .estado[data-estado='anulado'] .ahora small { color: var(--peligro); }
    .materiales { display: grid; gap: .9rem; margin: 0; padding: 0; list-style: none; }
    .fila { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .4rem; }
    .fila small { color: var(--texto-suave); }
    .barra { height: .7rem; margin-top: .4rem; border-radius: 999px; background: var(--campo); overflow: hidden; }
    .barra span { display: block; height: 100%; background: var(--exito); border-radius: inherit; }
    .detalle { display: block; margin-top: .3rem; color: var(--texto-suave); }
    .datos { display: grid; grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr)); gap: .65rem 1rem; margin: 0; }
    .datos dt { color: var(--texto-suave); font-size: .85rem; }
    .datos dd { margin: .1rem 0 0; font-weight: 600; }
    .datos dd small { display: block; font-weight: 400; color: var(--texto-suave); }
    .nota { margin: 0; color: var(--texto-suave); }
    .acciones { display: flex; gap: .6rem; justify-content: center; }
    .boton { min-height: 44px; }
    @media print { .solo-pantalla { display: none !important; } .tarjeta { box-shadow: none; } :host { background: #fff; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SeguimientoComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly destruccion = inject(DestroyRef);
  readonly datos = signal<Seguimiento | null>(null);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly titulo = computed(() => {
    const t = this.datos();
    if (!t) return '';
    if (t.estado === 'entregado') return 'Trámite terminado';
    if (t.estado === 'anulado') return 'Trámite anulado';
    if (t.estado === 'autorizado') return '¡Ya puedes retirar tu material!';
    return nombresEstadoTramite[t.estado] ?? 'Trámite en curso';
  });
  readonly queHacer = computed(() => {
    const t = this.datos();
    return t ? queHacerVecino(t.estado, t.total, t.planta) : '';
  });

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    const clave = this.ruta.snapshot.paramMap.get('clave') ?? '';
    this.cargando.set(true);
    this.error.set('');
    this.http.get<Seguimiento>('/api/seguimiento/' + encodeURIComponent(clave)).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => { this.datos.set(datos); this.cargando.set(false); },
      error: (err) => {
        this.cargando.set(false);
        this.error.set(mensajeError(err, 'Revisa tu conexión a internet e inténtalo de nuevo.'));
      },
    });
  }

  camion(m3: number, porCamion: number): string { return camionadas(m3, porCamion); }

  porcentaje(m: MaterialSeguimiento): number {
    return m.cantidadM3 > 0 ? Math.min(100, Math.round((m.entregadoM3 / m.cantidadM3) * 100)) : 0;
  }

  imprimir(): void { window.print(); }
}
