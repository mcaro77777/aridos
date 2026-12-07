import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { camionadas } from '../../core/materiales';
import { nombresEstadoTramite, queHacerVecino, saldoEnPalabras, TramiteMunicipal } from '../../core/tramite-municipal';
import { AyudaComponent } from '../../shared/ayuda.component';
import { MaterialComponent } from '../../shared/material.component';
import { PasosTramiteComponent } from '../../shared/pasos-tramite.component';

@Component({
  selector: 'app-mis-tramites',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, PasosTramiteComponent, MaterialComponent, AyudaComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host, .tramites { display: grid; gap: .75rem; }
    header, .resumen { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .6rem; }
    h2, h3, p { margin: 0; } h2 { font-size: 1.15rem; } h3 { font-size: 1rem; }
    article { display: grid; gap: .55rem; } details summary { cursor: pointer; font-weight: 600; }
    .materiales { padding-inline-start: 1.25rem; display: grid; gap: .35rem; } .fecha { color: var(--texto-suave); }
    .ahora { padding: .7rem .9rem; border-radius: var(--radio-control); background: var(--primario-suave); font-weight: 600; font-size: 1.05rem; }
    .ahora small { display: block; color: var(--primario); font-size: .72rem; text-transform: uppercase; letter-spacing: .04em; }
  `,
  template: `
    <header>
      <h2>Solicitudes en el MOP</h2>
      <button type="button" class="boton boton--secundario" (click)="cargar()" [disabled]="cargando()">Actualizar</button>
    </header>
    @if (error()) { <div class="alerta alerta--error" role="alert">{{ error() }}</div> }
    @if (cargando() && !tramites().length) {
      <p role="status">Buscando tus trámites…</p>
    } @else if (!tramites().length && !error()) {
      <p class="tarjeta tarjeta__contenido">Aún no hay solicitudes vinculadas a tu cuenta. Puedes solicitar áridos con tu cédula en el MOP. Si ya tienes un folio, preséntalo en Atención municipal para revisar la vinculación.</p>
    }
    <div class="tramites" [attr.aria-busy]="cargando()">
      @for (tramite of tramites(); track tramite.folio) {
        <article class="tarjeta tarjeta__contenido">
          <div class="resumen">
            <h3>{{ tramite.folio }}</h3>
            <strong class="insignia">{{ estados[tramite.estado] }}</strong>
          </div>
          <app-pasos-tramite [estado]="tramite.estado" [modalidad]="tramite.modalidad" />
          <p class="ahora"><small>Ahora te toca</small>{{ vecino(tramite) }}</p>
          @if (tramite.estado === 'autorizado' || tramite.estado === 'parcial') {
            <p>Tu material te espera en {{ tramite.planta }}. {{ saldo(tramite) }}</p>
          }
          <p class="fecha">{{ tramite.creadoEn | date:'dd/MM/yyyy' }} · {{ tramite.planta }}</p>
          <details>
            <summary>Ver material y documentos</summary>
            <ul class="materiales">
              @for (linea of tramite.materiales; track linea.materialId) {
                <li><app-material [nombre]="linea.material" /> · {{ linea.cantidadM3 | number:'1.0-3' }} m³ autorizados@if (camion(linea.cantidadM3); as c) { (más o menos {{ c }}) }
                  @if (tramite.estado === 'parcial' || tramite.estado === 'entregado') {
                    · {{ linea.entregadoM3 | number:'1.0-3' }} m³ entregados · {{ (linea.cantidadM3 - linea.entregadoM3) | number:'1.0-3' }} m³ pendientes
                  }
                </li>
              }
            </ul>
            <p>Total <strong>{{ tramite.total | currency:'CLP':'symbol-narrow':'1.0-0' }}</strong></p>
            @if (tramite.giro) { <p>Giro municipal <strong>{{ tramite.giro }}</strong><app-ayuda termino="giro" etiqueta="Giro" /></p> }
            @if (tramite.comprobante) { <p>Comprobante de Caja <strong>{{ tramite.comprobante }}</strong><app-ayuda termino="comprobanteCaja" etiqueta="Comprobante de Caja" /></p> }
            @if (tramite.folioRetiro) { <p>Comprobante de retiro <strong>{{ tramite.folioRetiro }}</strong><app-ayuda termino="comprobanteRetiro" etiqueta="Comprobante de retiro" /></p> }
            @if (tramite.token && tramite.comprobante && tramite.estado !== 'anulado') {
              <a class="boton boton--secundario" [href]="'/api/flujo/retiro-qr/' + tramite.token + '/comprobante-pago'" download>Descargar constancia de pago municipal</a>
            }
          </details>
        </article>
      }
    </div>
    @if (tramites().length < total()) {
      <button type="button" class="boton boton--secundario" [disabled]="cargando()" (click)="cargar(pagina + 1)">Ver más solicitudes</button>
    }
  `,
})
export class MisTramitesComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  readonly tramites = signal<TramiteMunicipal[]>([]);
  readonly total = signal(0);
  readonly cargando = signal(false);
  readonly error = signal('');
  readonly estados = nombresEstadoTramite;
  readonly vecino = (t: TramiteMunicipal) => queHacerVecino(t.estado, t.total, t.planta, 'es', t.modalidad, { vence: t.memoVenceEn, retiro: t.fechaRetiro });
  readonly camion = (m3: number) => camionadas(m3);
  readonly saldo = (t: TramiteMunicipal) => saldoEnPalabras(t.materiales);
  pagina = 1;

  ngOnInit(): void { this.cargar(); }

  cargar(pagina = 1): void {
    if (this.cargando()) return;
    this.cargando.set(true);
    this.error.set('');
    this.http.get<{ filas: TramiteMunicipal[]; total: number }>('/api/tramites-municipales', { params: { ambito: 'cliente', pagina } })
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false)))
      .subscribe({
        next: ({ filas, total }) => {
          this.tramites.update((anteriores) => pagina === 1 ? filas : [...anteriores, ...filas]);
          this.total.set(total);
          this.pagina = pagina;
        },
        error: (err) => this.error.set(mensajeError(err, 'No pudimos consultar tus trámites. Pulsa Actualizar para volver a intentar.')),
      });
  }
}
