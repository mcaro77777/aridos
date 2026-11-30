import { CurrencyPipe, DatePipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Router, RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { estadosRetiroQr, patronRutaRetiro, ResumenRetiroQr } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

@Component({
  selector: 'app-buscar-retiro',
  imports: [CurrencyPipe, DatePipe, FormsModule, RouterLink, EstadoVacioComponent, IconoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form class="tarjeta tarjeta__contenido buscador" (ngSubmit)="buscar()">
      <label class="campo campo-busqueda">
        <span class="campo__etiqueta">Folio de compra, folio del comprobante o enlace del QR</span>
        <input type="search" name="busqueda" [(ngModel)]="busqueda" placeholder="Escribe un folio o pega el enlace" maxlength="500" autocomplete="off">
      </label>
      <button type="submit" class="boton" [disabled]="cargando()"><app-icono nombre="buscar" /> Buscar</button>
      @if (busquedaAplicada()) {
        <button type="button" class="boton boton--secundario" (click)="limpiar()" [disabled]="cargando()">Limpiar búsqueda</button>
      }
    </form>
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    <section class="tarjeta resultados" [attr.aria-busy]="cargando()" aria-labelledby="titulo-compras-retiro">
      <header class="tarjeta__cabecera"><h2 id="titulo-compras-retiro">Compras y comprobantes</h2></header>
      @if (cargando()) {
        <p class="cargando" role="status">Buscando compras…</p>
      } @else if (filas().length) {
        <div class="tabla-contenedor">
          <table class="tabla tabla--adaptable">
            <thead><tr><th scope="col">Compra</th><th scope="col">Cliente</th><th scope="col">Estado</th><th scope="col">Planta</th><th scope="col" class="numero">Monto</th><th scope="col">Acción</th></tr></thead>
            <tbody>
              @for (fila of filas(); track fila.token) {
                <tr>
                  <td data-etiqueta="Compra"><div><strong>{{ fila.folio }}</strong><small>{{ fila.pagadoEn | date:'dd/MM/yyyy' }}</small></div></td>
                  <td data-etiqueta="Cliente">{{ fila.cliente }}</td>
                  <td data-etiqueta="Estado"><div><span class="insignia" [class.insignia--confirmada]="fila.estado === 'autorizado'">{{ estados[fila.estado] }}</span>
                    @if (fila.simulado) { <span class="estado-prueba">Prueba</span> }
                  </div></td>
                  <td data-etiqueta="Planta"><div>{{ fila.planta || 'Por asignar' }}@if (fila.comprobante) { <small>{{ fila.comprobante }}</small> }</div></td>
                  <td data-etiqueta="Monto" class="numero">{{ fila.montoClp | currency:'CLP':'symbol-narrow':'1.0-0' }}</td>
                  <td data-etiqueta="Acción"><a class="boton boton--texto" [routerLink]="['/retiro', fila.token]" [attr.aria-label]="'Abrir ficha de la compra ' + fila.folio">Abrir ficha</a></td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      } @else if (!error()) {
        <app-estado-vacio [titulo]="busquedaAplicada() ? 'No encontramos ese comprobante' : 'Aún no hay compras para mostrar'"
          [detalle]="busquedaAplicada() ? 'Revisa el folio o abre el enlace del QR.' : 'Aquí aparecerán las compras correspondientes a tu perfil.'" icono="solicitudes" />
      }
    </section>
  `,
  styles: [`
    :host { display: grid; gap: .85rem; min-width: 0; }
    .buscador { display: flex; align-items: end; gap: .65rem; flex-wrap: wrap; }
    .campo-busqueda { flex: 1 1 16rem; }
    .resultados { overflow: hidden; }
    .tabla td { white-space: normal; }
    .tabla td small { display: block; color: var(--texto-suave); }
    .estado-prueba { margin-inline-start: .4rem; color: var(--advertencia); font-size: .85rem; }
    .alerta { margin: 0; }
    @media (max-width: 600px) { .campo-busqueda { flex-basis: 100%; } }
  `],
})
export class BuscarRetiroComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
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
      else this.error.set('Pega un enlace de retiro de esta aplicación o escribe el folio del comprobante.');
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
