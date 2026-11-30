import { CurrencyPipe, DatePipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoRetiroQr, estadosRetiroQr, patronRutaRetiro, ResumenRetiroQr } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

const accionesMop: Record<EstadoRetiroQr, string> = {
  pendiente_validacion: 'Revisar y emitir',
  autorizado: 'Ver e imprimir',
  cerrado: 'Ver retiro',
  revocado: 'Ver detalle',
  pago_no_vigente: 'Ver detalle',
};

@Component({
  selector: 'app-buscar-retiro',
  imports: [CurrencyPipe, DatePipe, FormsModule, RouterLink, EstadoVacioComponent, IconoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form class="tarjeta tarjeta__contenido buscador" role="search" aria-label="Buscar retiros" (ngSubmit)="buscar()">
      <div class="campo campo-busqueda">
        <label class="campo__etiqueta" for="busqueda-retiro">{{ enMop() ? 'Folio o enlace del QR' : 'Folio de compra, folio del comprobante o enlace del QR' }}</label>
        <input #campoBusqueda id="busqueda-retiro" type="search" name="busqueda" [(ngModel)]="busqueda"
          placeholder="Escribe un folio o pega el enlace" maxlength="500" autocomplete="off" spellcheck="false"
          [attr.aria-describedby]="enMop() ? 'ayuda-busqueda-retiro' : null">
      </div>
      <div class="acciones">
        <button type="submit" class="boton" [disabled]="cargando()"><app-icono nombre="buscar" /> Buscar</button>
        @if (busquedaAplicada() || busqueda) {
          <button type="button" class="boton boton--secundario" (click)="limpiar(); campoBusqueda.focus()" [disabled]="cargando()">Limpiar búsqueda</button>
        }
      </div>
      @if (enMop()) {
        <p class="ayuda-busqueda" id="ayuda-busqueda-retiro">Escanea el QR del correo de compra para abrir la ficha. Aquí también puedes pegar su enlace o escribir el folio de compra o del comprobante de retiro.</p>
      }
    </form>
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    @if (enMop()) {
      <ol class="tarjeta tarjeta__contenido pasos-mop" role="list" aria-label="Pasos para autorizar el retiro">
        <li><strong>Abre la compra</strong><span>Usa el QR o busca por folio.</span></li>
        <li><strong>Revisa la cédula</strong><span>Verifica la identidad y elige la planta.</span></li>
        <li><strong>Imprime y timbra</strong><span>Aplica el timbre seco y entrega el papel al cliente.</span></li>
      </ol>
    }
    <section class="tarjeta resultados" [attr.aria-busy]="cargando()" aria-labelledby="titulo-compras-retiro">
      <header class="tarjeta__cabecera">
        <h2 id="titulo-compras-retiro">{{ enMop() ? (busquedaAplicada() ? 'Resultados de la búsqueda' : 'Retiros recientes') : 'Compras y comprobantes' }}</h2>
        @if (enMop() && !cargando() && !error() && filas().length) {
          <p class="cuenta-resultados" role="status">{{ filas().length }} {{ filas().length === 1 ? 'compra' : 'compras' }}</p>
        }
      </header>
      @if (cargando()) {
        <p class="cargando" role="status">{{ enMop() ? 'Buscando retiros…' : 'Buscando compras…' }}</p>
      } @else if (filas().length) {
        <div class="tabla-contenedor">
          <table class="tabla tabla--adaptable">
            <thead><tr><th scope="col">Compra</th><th scope="col">Cliente</th><th scope="col">Estado</th><th scope="col">Planta</th><th scope="col" class="numero">Monto</th><th scope="col">Acción</th></tr></thead>
            <tbody>
              @for (fila of filas(); track fila.token) {
                <tr>
                  <td data-etiqueta="Compra"><div><strong>{{ fila.folio }}</strong><small>{{ fila.pagadoEn | date:'dd/MM/yyyy' }}</small></div></td>
                  <td data-etiqueta="Cliente">{{ fila.cliente }}</td>
                  <td data-etiqueta="Estado"><div class="estados-retiro"><span class="insignia"
                    [class.insignia--confirmada]="fila.estado === 'autorizado' || enMop() && fila.estado === 'cerrado'"
                    [class.insignia--parcial]="enMop() && fila.estado === 'pendiente_validacion'"
                    [class.insignia--anulada]="enMop() && (fila.estado === 'revocado' || fila.estado === 'pago_no_vigente')">{{ estados[fila.estado] }}</span>
                    @if (fila.simulado) { <span class="estado-prueba">{{ enMop() ? 'Pago simulado' : 'Prueba' }}</span> }
                  </div></td>
                  <td data-etiqueta="Planta"><div>{{ fila.planta || 'Por asignar' }}@if (fila.comprobante) { <small>{{ enMop() ? 'Comprobante ' : '' }}{{ fila.comprobante }}</small> }</div></td>
                  <td data-etiqueta="Monto" class="numero">{{ fila.montoClp | currency:'CLP':'symbol-narrow':'1.0-0' }}</td>
                  <td data-etiqueta="Acción">
                    <a class="boton" [class.boton--secundario]="enMop()" [class.boton--texto]="!enMop()"
                      [routerLink]="['/retiro', fila.token]" [attr.aria-label]="(enMop() ? acciones[fila.estado] : 'Abrir ficha') + ' de la compra ' + fila.folio">
                      {{ enMop() ? acciones[fila.estado] : 'Abrir ficha' }}
                    </a>
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      } @else if (!error()) {
        <app-estado-vacio [titulo]="busquedaAplicada() ? (enMop() ? 'No encontramos una compra con ese folio' : 'No encontramos ese comprobante') : 'Aún no hay compras para mostrar'"
          [detalle]="busquedaAplicada() ? 'Verifica el folio del correo o abre el enlace del QR.' : enMop() ? 'Las compras con pago confirmado aparecerán aquí para emitir sus comprobantes de retiro.' : 'Aquí aparecerán las compras correspondientes a tu perfil.'" icono="solicitudes" />
      }
    </section>
  `,
  styles: [`
    :host { display: grid; gap: .85rem; min-width: 0; }
    .buscador { display: flex; align-items: end; gap: .65rem; flex-wrap: wrap; }
    .campo-busqueda { flex: 1 1 16rem; min-width: 0; }
    .ayuda-busqueda { flex-basis: 100%; margin: 0; color: var(--texto-suave); }
    .pasos-mop { list-style: none; padding: .85rem 1.1rem; margin: 0; display: grid; gap: .8rem; grid-template-columns: repeat(3, minmax(0, 1fr)); }
    .pasos-mop li { display: grid; gap: .2rem; }
    .pasos-mop span, .cuenta-resultados { color: var(--texto-suave); font-size: .9rem; }
    .cuenta-resultados { margin: .25rem 0 0; }
    .resultados { overflow: hidden; }
    .tabla td { white-space: normal; }
    .tabla td small { display: block; color: var(--texto-suave); }
    .estados-retiro { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; }
    .estados-retiro .insignia { white-space: normal; }
    .estado-prueba { color: var(--advertencia); font-size: .85rem; }
    .alerta { margin: 0; }
    @media (max-width: 600px) {
      .campo-busqueda { flex-basis: 100%; }
      .pasos-mop { grid-template-columns: 1fr; }
    }
  `],
})
export class BuscarRetiroComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  readonly enMop = input(false);
  readonly acciones = accionesMop;
  readonly estados = estadosRetiroQr;
  readonly filas = signal<ResumenRetiroQr[]>([]);
  readonly cargando = signal(false);
  readonly error = signal('');
  readonly busquedaAplicada = signal('');
  busqueda = '';

  ngOnInit(): void {
    this.buscar();
  }

  limpiar(): void {
    this.busqueda = '';
    this.buscar();
  }

  buscar(): void {
    if (this.cargando()) return;
    const termino = this.busqueda.trim();
    this.error.set('');
    if (termino.startsWith('/') || /^https?:\/\//i.test(termino)) {
      const ruta = this.rutaDeQr(termino);
      if (ruta) void this.router.navigateByUrl(ruta);
      else this.error.set(this.enMop() ? 'Usa el enlace del QR que figura en el correo de compra o escribe el folio.' : 'Pega un enlace de retiro de esta aplicación o escribe el folio del comprobante.');
      return;
    }
    if (termino.length > 64) {
      this.error.set('El folio puede tener hasta 64 caracteres.');
      return;
    }
    this.cargando.set(true);
    this.busquedaAplicada.set(termino);
    const params = termino ? new HttpParams().set('buscar', termino) : new HttpParams();
    this.http.get<{ filas: ResumenRetiroQr[] }>('/api/flujo/retiro-qr', { params }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (datos) => this.filas.set(datos.filas),
      error: (err) => {
        this.filas.set([]);
        this.error.set(mensajeError(err, 'No pudimos buscar las compras.'));
      },
    });
  }

  private rutaDeQr(texto: string): string | null {
    try {
      const url = new URL(texto, window.location.origin);
      return url.origin === window.location.origin && patronRutaRetiro.test(url.pathname) ? url.pathname : null;
    } catch {
      return null;
    }
  }
}
