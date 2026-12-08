import { DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, OnInit, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { finalize, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FichaRetiroQr, patronRutaRetiro, patronTokenRetiro, ResumenRetiroQr } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { LectorQrComponent } from '../../shared/lector-qr.component';
import { EntregaVentaDialogoComponent } from './entrega-venta-dialogo.component';
import { InventarioChancadoraComponent } from '../flujo/inventario-chancadora.component';

type RetiroPendiente = ResumenRetiroQr & { fechaRetiro: string | null; pendienteM3: number; cim?: string; memo?: string };
type ResumenHoy = { fecha: string; retirosHoy: number; pendienteHoyM3: number; atrasados: number; cargas: number; cargadoM3: number; retirosManana: number };

@Component({
  selector: 'app-buscar-retiro',
  imports: [DatePipe, DecimalPipe, FormsModule, EstadoVacioComponent, IconoComponent, EntregaVentaDialogoComponent, LectorQrComponent, InventarioChancadoraComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (aviso()) { <p class="alerta alerta--exito" role="status">{{ aviso() }}</p> }
    @if (resumenHoy(); as r) {
      <section class="hoy" aria-labelledby="titulo-hoy">
        <h2 id="titulo-hoy" class="visualmente-oculto">Resumen de hoy</h2>
        <div class="hoy__dato"><span aria-hidden="true">🚚</span><div><strong>{{ r.retirosHoy }}</strong><small>{{ r.retirosHoy === 1 ? 'viene hoy' : 'vienen hoy' }}@if (r.pendienteHoyM3 > 0) { · {{ r.pendienteHoyM3 | number:'1.0-1' }} m³ }</small></div></div>
        <div class="hoy__dato"><span aria-hidden="true">✅</span><div><strong>{{ r.cargas }}</strong><small>{{ r.cargas === 1 ? 'carga hecha hoy' : 'cargas hechas hoy' }}@if (r.cargadoM3 > 0) { · {{ r.cargadoM3 | number:'1.0-1' }} m³ }</small></div></div>
        @if (r.atrasados > 0) {
          <div class="hoy__dato hoy__dato--aviso"><span aria-hidden="true">⏰</span><div><strong>{{ r.atrasados }}</strong><small>{{ r.atrasados === 1 ? 'tenía fecha antes y no ha venido' : 'tenían fecha antes y no han venido' }}</small></div></div>
        }
        <div class="hoy__dato"><span aria-hidden="true">🔜</span><div><strong>{{ r.retirosManana }}</strong><small>{{ r.retirosManana === 1 ? 'viene mañana' : 'vienen mañana' }}</small></div></div>
      </section>
    }
    <section class="tarjeta resultados" [attr.aria-busy]="cargando()" aria-labelledby="titulo-entregas-pendientes">
      <header class="tarjeta__cabecera">
        <h2 id="titulo-entregas-pendientes">Retiros para cargar</h2>
        <button class="boton boton--texto" type="button" (click)="buscar()" [disabled]="cargando()"><app-icono nombre="actualizar" /> Actualizar</button>
      </header>
      <form class="buscador" role="search" aria-label="Buscar entregas" (ngSubmit)="buscar()">
        <div class="campo campo-busqueda">
          <label class="campo__etiqueta" for="busqueda-retiro">Folio del CIM, N° de memo, RUT o enlace del QR</label>
          <input #campoBusqueda id="busqueda-retiro" type="search" name="busqueda" [(ngModel)]="busqueda"
            placeholder="Ej. 95863, 8/2026 o 17.059.670-6" maxlength="500" autocomplete="off" spellcheck="false">
        </div>
        <div class="acciones">
          <button type="button" class="boton escanear" (click)="escaneando.set(true)"><app-icono nombre="qr" /> Escanear QR</button>
          <button type="submit" class="boton boton--secundario" [disabled]="cargando()"><app-icono nombre="buscar" /> Buscar</button>
          @if (busquedaAplicada() || busqueda) {
            <button type="button" class="boton boton--texto" (click)="limpiar(); campoBusqueda.focus()">Limpiar</button>
          }
        </div>
      </form>
      <p class="ayuda-correccion">Presiona <strong>Entregar</strong> cuando llegue el camión. ¿Registraste mal una carga? Ábrela de nuevo y usa «Me equivoqué, corregir esta carga».</p>
      @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
      @if (cargando()) {
        <p class="cargando" role="status">Buscando entregas…</p>
      } @else if (filas().length) {
        <div class="tabla-contenedor">
          <table class="tabla tabla--adaptable">
            <thead><tr><th scope="col">CIM / Memo</th><th scope="col">Cliente</th><th scope="col">Planta</th><th scope="col">Fecha de retiro</th><th scope="col" class="numero">Por entregar</th><th scope="col">Acción</th></tr></thead>
            <tbody>
              @for (fila of filas(); track fila.token) {
                <tr>
                  <td data-etiqueta="CIM / Memo"><div><strong>{{ fila.cim ? 'CIM ' + fila.cim : fila.folio }}</strong><small>{{ fila.memo ? 'Memo N° ' + fila.memo : 'Recorrido antiguo · comprobante ' + fila.comprobante }}</small></div></td>
                  <td data-etiqueta="Cliente">{{ fila.cliente }}</td>
                  <td data-etiqueta="Planta">{{ fila.planta }}</td>
                  <td data-etiqueta="Fecha de retiro">{{ (fila.fechaRetiro | date:'dd/MM/yyyy') || 'Sin registrar' }}@if (fila.fechaRetiro === hoy) { <span class="insignia insignia--confirmada">Hoy</span> }</td>
                  <td data-etiqueta="Por entregar" class="numero"><strong>{{ fila.pendienteM3 | number:'1.0-3' }} m³</strong></td>
                  <td data-etiqueta="Acción">
                    @if (fila.pendienteM3 > 0) {
                      <button class="boton" type="button" [attr.aria-label]="'Entregar ' + (fila.cim ? 'CIM ' + fila.cim : fila.folio)" (click)="abrir(fila.token)"><app-icono nombre="camion" /> Entregar</button>
                    } @else {
                      <button class="boton boton--secundario" type="button" [attr.aria-label]="'Ver cargas de la compra ' + fila.folio" (click)="abrir(fila.token)">Ver cargas</button>
                    }
                  </td>
                </tr>
              }
            </tbody>
          </table>
        </div>
        @if (filas().length === 50 && !busquedaAplicada()) {
          <p class="limite">Se muestran las 50 entregas más recientes. Busca por folio para encontrar otra.</p>
        }
      } @else if (!error()) {
        <app-estado-vacio [titulo]="busquedaAplicada() ? 'No encontramos una entrega pendiente' : 'No hay entregas pendientes'"
          [detalle]="busquedaAplicada() ? 'Revisa el folio y confirma que el comprobante corresponde a tu planta.' : 'Aquí aparecerán los retiros autorizados por el MOP para tu planta.'"
          icono="camion" />
      }
    </section>
    @if (mostrarStock()) {
      <section class="stock" aria-labelledby="titulo-stock-planta">
        <h2 id="titulo-stock-planta">Stock de la planta</h2>
        <p class="stock__ayuda">Disponible es lo que queda libre. Reservado es lo que ya tiene memo y espera retiro: se descuenta al registrar cada carga.</p>
        <app-inventario-chancadora [compacto]="true" [ambitoChancadora]="true" />
      </section>
    }
    <app-entrega-venta-dialogo [token]="tokenEntrega()" (cerrar)="cerrar()" (registrado)="entregaRegistrada($event)" />
    @if (escaneando()) { <app-lector-qr (leido)="qrLeido($event)" (cerrar)="escaneando.set(false)" /> }
  `,
  styles: [`
    :host { display: grid; gap: .7rem; min-width: 0; }
    .hoy { display: grid; grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr)); gap: .5rem; }
    .hoy__dato { display: flex; align-items: center; gap: .6rem; padding: .6rem .8rem; border: 1px solid var(--borde); border-radius: 12px; background: var(--superficie, #fff); }
    .hoy__dato > span { font-size: 1.8rem; line-height: 1; }
    .hoy__dato strong { display: block; font-size: 1.5rem; line-height: 1.1; }
    .hoy__dato small { color: var(--texto-suave); }
    .hoy__dato--aviso { border-color: #d97706; background: #fff7ed; }
    .visualmente-oculto { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
    @media (max-width: 600px) { .hoy { grid-template-columns: 1fr 1fr; } .hoy__dato strong { font-size: 1.35rem; } }
    .stock { display: grid; gap: .45rem; min-width: 0; }
    .stock h2 { margin: .4rem 0 0; font-size: 1.15rem; }
    .stock__ayuda { margin: 0; color: var(--texto-suave); font-size: .9rem; }
    .ayuda-correccion { margin: 0; padding: .5rem .9rem; font-size: .85rem; color: var(--texto-suave); }
    td .insignia { margin-left: .35rem; }
    .buscador { display: flex; align-items: end; gap: .65rem; flex-wrap: wrap; padding: .65rem .9rem; border-bottom: 1px solid var(--borde); }
    .campo-busqueda { flex: 1 1 16rem; min-width: 0; }
    .resultados { overflow: hidden; }
    .resultados .tarjeta__cabecera { display: flex; align-items: center; justify-content: space-between; gap: .5rem; padding: .55rem .9rem; }
    .resultados .boton { min-height: 40px; padding: .35rem .75rem; }
    .tabla td { white-space: normal; }
    .tabla td small { display: block; color: var(--texto-suave); }
    .alerta { margin: 0; }
    .limite { margin: .65rem .9rem; color: var(--texto-suave); }
    .acciones { display: flex; flex-wrap: wrap; gap: .5rem; }
    @media (max-width: 600px) {
      .campo-busqueda { flex-basis: 100%; }
      .campo-busqueda input { font-size: 16px; min-height: 48px; }
      .acciones { width: 100%; }
      .acciones .boton { flex: 1 1 auto; }
      .resultados .boton { min-height: 52px; font-size: 1.05rem; padding: .5rem 1rem; }
      .escanear { flex-basis: 100% !important; }
      .resultados .tarjeta__cabecera { flex-direction: row; }
    }
  `],
})
export class BuscarRetiroComponent implements OnInit {
  /** En la chancadora el stock va bajo las entregas: así no necesita otra pestaña. */
  readonly mostrarStock = input(false);
  private readonly stock = viewChild(InventarioChancadoraComponent);
  readonly hoy = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date());
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private readonly parametros = toSignal(this.ruta.queryParamMap, { initialValue: this.ruta.snapshot.queryParamMap });
  private peticion?: Subscription;
  readonly tokenEntrega = computed(() => {
    const token = this.parametros().get('retiro') ?? '';
    return patronTokenRetiro.test(token) ? token : '';
  });
  readonly filas = signal<RetiroPendiente[]>([]);
  readonly cargando = signal(false);
  readonly error = signal('');
  readonly aviso = signal('');
  readonly busquedaAplicada = signal('');
  readonly escaneando = signal(false);
  readonly resumenHoy = signal<ResumenHoy | null>(null);
  busqueda = '';

  ngOnInit(): void { this.cargar(''); }

  /** Tarjetas «Hoy vienen»: si falla, simplemente no se muestran. */
  cargarHoy(): void {
    this.http.get<ResumenHoy>('/api/flujo/retiro-qr/hoy').pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => this.resumenHoy.set(datos),
      error: () => this.resumenHoy.set(null),
    });
  }

  /** Con el QR del comprobante se abre el retiro directo; con otro texto, se busca. */
  qrLeido(texto: string): void {
    this.escaneando.set(false);
    const token = this.tokenDeQr(texto);
    if (token) { this.busqueda = ''; this.abrir(token); return; }
    try {
      const url = new URL(texto, window.location.origin);
      const seguimiento = /^\/seguimiento\/([^/]+)-[A-Za-z0-9_-]{16}$/.exec(url.pathname);
      if (url.origin === window.location.origin && seguimiento) { this.busqueda = decodeURIComponent(seguimiento[1]); this.buscar(); return; }
    } catch { /* No es un enlace: se busca como texto. */ }
    this.busqueda = texto.slice(0, 64);
    this.buscar();
  }

  limpiar(): void {
    this.busqueda = '';
    this.buscar();
  }

  buscar(): void {
    let termino = this.busqueda.trim();
    this.aviso.set('');
    if (termino.startsWith('/') || /^https?:\/\//i.test(termino)) {
      const token = this.tokenDeQr(termino);
      if (!token) {
        this.busquedaInvalida('Pega un enlace de retiro de esta aplicación o escribe el folio del comprobante.');
        return;
      }
      termino = token;
    }
    if (termino.length > 64) {
      this.busquedaInvalida('El folio puede tener hasta 64 caracteres.');
      return;
    }
    this.cargar(termino);
  }

  cargar(termino: string): void {
    this.peticion?.unsubscribe();
    this.cargando.set(true);
    this.error.set('');
    this.busquedaAplicada.set(termino);
    if (!termino) this.cargarHoy();
    let params = new HttpParams().set('ambito', 'chancadora');
    if (termino) params = params.set('buscar', termino);
    this.peticion = this.http.get<{ filas: RetiroPendiente[] }>('/api/flujo/retiro-qr', { params }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (datos) => this.filas.set(datos.filas),
      error: (err) => {
        this.filas.set([]);
        this.error.set(mensajeError(err, 'No pudimos cargar las entregas. Pulsa Actualizar para volver a intentarlo.'));
      },
    });
  }

  abrir(token: string): void {
    this.aviso.set('');
    this.actualizarToken(token);
  }

  cerrar(): void { this.actualizarToken(null); }

  entregaRegistrada(ficha: FichaRetiroQr): void {
    this.cerrar();
    this.stock()?.actualizar();
    const pendiente = ficha.materiales.reduce((total, material) => total + material.pendienteM3, 0);
    this.aviso.set(ficha.estado === 'cerrado'
      ? `Entrega completada para la compra ${ficha.folio}.`
      : `Entrega parcial registrada para la compra ${ficha.folio}. Saldo pendiente: ${pendiente.toLocaleString('es-CL', { maximumFractionDigits: 3 })} m³.`);
    if (this.busquedaAplicada()) this.cargarHoy();
    this.cargar(this.busquedaAplicada());
  }

  private actualizarToken(token: string | null): void {
    void this.router.navigate([], {
      relativeTo: this.ruta, queryParams: { seccion: 'comprobantes-retiro', retiro: token }, queryParamsHandling: 'merge', replaceUrl: true,
    });
  }

  private busquedaInvalida(mensaje: string): void {
    this.peticion?.unsubscribe();
    this.filas.set([]);
    this.error.set(mensaje);
  }

  private tokenDeQr(texto: string): string | null {
    try {
      const url = new URL(texto, window.location.origin);
      if (url.origin === window.location.origin && patronRutaRetiro.test(url.pathname)) return url.pathname.slice('/retiro/'.length);
    } catch { /* El texto ingresado no es un enlace válido. */ }
    return null;
  }
}
