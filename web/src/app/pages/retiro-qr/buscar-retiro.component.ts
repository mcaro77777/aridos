import { CurrencyPipe, DatePipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoRetiroQr, estadosRetiroQr, patronRutaRetiro, patronTokenRetiro, ResumenRetiroQr } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

type EstadoVenta = EstadoRetiroQr | 'pendiente' | 'en_revision' | 'rechazado' | 'anulado' | 'confirmado';
type FilaVenta = Omit<ResumenRetiroQr, 'estado' | 'token'> & { estado: EstadoVenta; token?: string; presencial?: boolean };

const estadosVenta: Record<EstadoVenta, string> = {
  ...estadosRetiroQr,
  pendiente: 'Pago pendiente',
  en_revision: 'Pago en revisión',
  rechazado: 'Pago rechazado',
  anulado: 'Venta anulada',
  confirmado: 'Pago confirmado',
};

const accionesMop: Record<EstadoVenta, string> = {
  pendiente_validacion: 'Revisar y emitir',
  autorizado: 'Ver e imprimir',
  cerrado: 'Ver retiro',
  revocado: 'Ver detalle',
  pago_no_vigente: 'Ver detalle',
  pendiente: 'Ver pago',
  en_revision: 'Ver pago',
  rechazado: 'Ver detalle',
  anulado: 'Ver detalle',
  confirmado: 'Ver detalle',
};

@Component({
  selector: 'app-buscar-retiro',
  imports: [CurrencyPipe, DatePipe, FormsModule, RouterLink, EstadoVacioComponent, IconoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form class="tarjeta tarjeta__contenido buscador" role="search" [attr.aria-label]="enMop() ? 'Buscar ventas' : 'Buscar retiros'" (ngSubmit)="buscar()">
      <div class="campo campo-busqueda">
        <label class="campo__etiqueta" for="busqueda-retiro">{{ enMop() ? 'Buscar una venta' : 'Folio de compra, folio del comprobante o enlace del QR' }}</label>
        <input #campoBusqueda id="busqueda-retiro" type="search" name="busqueda" [(ngModel)]="busqueda"
          [placeholder]="enMop() ? 'Ej. Ana Pérez o folio AR-…' : 'Escribe un folio o pega el enlace'" maxlength="500" autocomplete="off" spellcheck="false"
          [attr.aria-describedby]="enMop() ? 'ayuda-busqueda-retiro' : null">
      </div>
      <div class="acciones">
        <button type="submit" class="boton" [disabled]="cargando()"><app-icono nombre="buscar" /> Buscar</button>
        @if (busquedaAplicada() || busqueda) {
          <button type="button" class="boton boton--secundario" (click)="limpiar(); campoBusqueda.focus()" [disabled]="cargando()">Limpiar búsqueda</button>
        }
      </div>
      @if (enMop()) {
        <p class="ayuda-busqueda" id="ayuda-busqueda-retiro">Escribe el folio, RUT, nombre, apellido, correo o celular. También puedes pegar el enlace del QR.</p>
      }
    </form>
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    <section class="tarjeta resultados" [attr.aria-busy]="cargando()" aria-labelledby="titulo-compras-retiro">
      <header class="tarjeta__cabecera">
        <h2 id="titulo-compras-retiro">{{ enMop() ? (busquedaAplicada() ? 'Resultados de la búsqueda' : 'Ventas recientes') : 'Compras y comprobantes' }}</h2>
        @if (enMop() && !cargando() && !error() && filas().length) {
          <p class="cuenta-resultados" role="status">{{ filas().length }} {{ filas().length === 1 ? 'venta' : 'ventas' }}</p>
        }
      </header>
      @if (cargando()) {
        <p class="cargando" role="status">{{ enMop() ? 'Buscando ventas…' : 'Buscando compras…' }}</p>
      } @else if (filas().length) {
        <div class="tabla-contenedor">
          <table class="tabla tabla--adaptable">
            <thead><tr><th scope="col">Compra</th><th scope="col">Cliente</th><th scope="col">Estado</th><th scope="col">Planta</th><th scope="col" class="numero">Monto</th><th scope="col">Acción</th></tr></thead>
            <tbody>
              @for (fila of filas(); track fila.folio) {
                <tr>
                  <td data-etiqueta="Compra"><div><strong>{{ fila.folio }}</strong><small>{{ fila.pagadoEn | date:'dd/MM/yyyy' }}</small></div></td>
                  <td data-etiqueta="Cliente">{{ fila.cliente }}</td>
                  <td data-etiqueta="Estado"><div class="estados-retiro"><span class="insignia"
                    [class.insignia--confirmada]="fila.estado === 'autorizado' || enMop() && fila.estado === 'cerrado'"
                    [class.insignia--parcial]="enMop() && (fila.estado === 'pendiente_validacion' || fila.estado === 'pendiente' || fila.estado === 'en_revision')"
                    [class.insignia--anulada]="enMop() && (fila.estado === 'revocado' || fila.estado === 'pago_no_vigente' || fila.estado === 'anulado' || fila.estado === 'rechazado')">{{ estados[fila.estado] }}</span>
                    @if (fila.simulado) { <span class="estado-prueba">{{ enMop() ? 'Pago simulado' : 'Prueba' }}</span> }
                  </div></td>
                  <td data-etiqueta="Planta"><div>{{ fila.planta || 'Por asignar' }}@if (fila.comprobante) { <small>{{ enMop() ? 'Comprobante ' : '' }}{{ fila.comprobante }}</small> }</div></td>
                  <td data-etiqueta="Monto" class="numero">{{ fila.montoClp | currency:'CLP':'symbol-narrow':'1.0-0' }}</td>
                  <td data-etiqueta="Acción">
                    @if (enMop() && (fila.presencial || fila.token)) {
                      <button type="button" class="boton boton--secundario" (click)="abrirFila(fila)"
                        [attr.aria-label]="acciones[fila.estado] + ' de la venta ' + fila.folio">{{ acciones[fila.estado] }}</button>
                    } @else if (!enMop() && fila.token) {
                      <a class="boton boton--texto" [routerLink]="['/retiro', fila.token]"
                        [attr.aria-label]="'Abrir ficha de la compra ' + fila.folio">Abrir ficha</a>
                    } @else { <span>—</span> }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      } @else if (!error()) {
        <app-estado-vacio [titulo]="busquedaAplicada() ? (enMop() ? 'No encontramos ventas con esos datos' : 'No encontramos ese comprobante') : (enMop() ? 'Aún no hay ventas registradas' : 'Aún no hay compras para mostrar')"
          [detalle]="busquedaAplicada() ? (enMop() ? 'Revisa lo que escribiste o prueba con el RUT o el folio.' : 'Verifica el folio del correo o abre el enlace del QR.') : (enMop() ? 'Las ventas presenciales y las compras del portal aparecerán aquí.' : 'Aquí aparecerán las compras correspondientes a tu perfil.')" icono="solicitudes" />
      }
    </section>
  `,
  styles: [`
    :host { display: grid; gap: .85rem; min-width: 0; }
    .buscador { display: flex; align-items: end; gap: .65rem; flex-wrap: wrap; }
    .campo-busqueda { flex: 1 1 16rem; min-width: 0; }
    .ayuda-busqueda { flex-basis: 100%; margin: 0; color: var(--texto-suave); }
    .cuenta-resultados { margin: .25rem 0 0; color: var(--texto-suave); font-size: .9rem; }
    .resultados { overflow: hidden; }
    .tabla td { white-space: normal; }
    .tabla td small { display: block; color: var(--texto-suave); }
    .estados-retiro { display: flex; align-items: center; flex-wrap: wrap; gap: .35rem; }
    .estados-retiro .insignia { white-space: normal; }
    .estado-prueba { color: var(--advertencia); font-size: .85rem; }
    .alerta { margin: 0; }
    @media (max-width: 600px) {
      .campo-busqueda { flex-basis: 100%; }
    }
  `],
})
export class BuscarRetiroComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  readonly enMop = input(false);
  readonly abrirVenta = output<string>();
  readonly abrirRetiro = output<string>();
  readonly acciones = accionesMop;
  readonly estados = estadosVenta;
  readonly filas = signal<FilaVenta[]>([]);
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

  actualizar(): void {
    if (this.cargando()) return;
    this.error.set('');
    this.cargar(this.busquedaAplicada());
  }

  abrirFila(fila: FilaVenta): void {
    if (fila.presencial) this.abrirVenta.emit(fila.folio);
    else if (fila.token) this.abrirRetiro.emit(fila.token);
  }

  buscar(): void {
    if (this.cargando()) return;
    const termino = this.busqueda.trim();
    this.error.set('');
    if (this.enMop() && patronTokenRetiro.test(termino)) {
      this.abrirRetiro.emit(termino);
      return;
    }
    if (termino.startsWith('/') || /^https?:\/\//i.test(termino)) {
      const ruta = this.rutaDeQr(termino);
      if (ruta) {
        if (this.enMop()) this.abrirRetiro.emit(ruta.slice('/retiro/'.length));
        else void this.router.navigateByUrl(ruta);
      } else {
        this.error.set(this.enMop() ? 'Pega el enlace del QR del correo de compra o busca por el folio o los datos del cliente.' : 'Pega un enlace de retiro de esta aplicación o escribe el folio del comprobante.');
      }
      return;
    }
    if (termino.length > (this.enMop() ? 254 : 64)) {
      this.error.set(this.enMop() ? 'La búsqueda puede tener hasta 254 caracteres.' : 'El folio puede tener hasta 64 caracteres.');
      return;
    }
    this.cargar(termino);
  }

  private cargar(termino: string): void {
    this.cargando.set(true);
    this.busquedaAplicada.set(termino);
    const params = termino ? new HttpParams().set('buscar', termino) : new HttpParams();
    const api = this.enMop() ? '/api/mop/ventas' : '/api/flujo/retiro-qr';
    this.http.get<{ filas: FilaVenta[] }>(api, { params }).pipe(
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
