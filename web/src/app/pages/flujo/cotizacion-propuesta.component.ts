import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, effect, ElementRef, inject, input, output, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { finalize, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';

interface SolicitudPendiente {
  id: number;
  cliente: string;
}

interface MaterialCotizacion {
  id: number;
  nombre: string;
  precio: number | null;
}

interface PropuestaCotizacion {
  pedido_id: number;
  cliente: string;
  hasta: string;
  observaciones: string;
  acceso_portal?: boolean;
  lineas: {
    material_id: number;
    material: string;
    cantidad_m3: number;
    precio: number | null;
    material_activo: boolean;
  }[];
}

interface LineaCotizacion {
  material: number | null;
  cantidad: number | null;
  precio: number | null;
}

export interface EnvioCotizacion {
  accesoPortal: boolean;
  datos: { id: number; hasta: string; nota: string; lineas: LineaCotizacion[] };
}

const precioMaximo = 1_000_000_000;
const cantidadMaxima = 999_999_999.999;
const moneda = new Intl.NumberFormat('es-CL', { style: 'currency', currency: 'CLP' });

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-cotizacion-propuesta',
  imports: [FormatoDirective, FormsModule],
  template: `
    <form class="tarjeta cotizacion" aria-labelledby="titulo-cotizacion" (ngSubmit)="enviarPropuesta()">
      <h2 id="titulo-cotizacion" #titulo tabindex="-1">Revisar cotización</h2>
      <div class="rejilla-formulario">
        <label class="campo">
          <span class="campo__etiqueta">Solicitud</span>
          <select name="solicitud" [ngModel]="pedido()" (ngModelChange)="elegirSolicitud($event)" [disabled]="guardando()">
            <option [ngValue]="null">Elige una solicitud pendiente</option>
            @for (item of solicitudesDisponibles(); track item.id) {
              <option [ngValue]="item.id">N.º {{ item.id }}{{ item.cliente ? ' · ' + item.cliente : '' }}</option>
            }
          </select>
        </label>
        @if (propuesta()) {
          <label class="campo">
            <span class="campo__etiqueta">Vigente hasta</span>
            <input name="vigencia" type="date" [(ngModel)]="vigencia" [min]="hoy" [disabled]="guardando()" required>
          </label>
        }
      </div>

      @if (cargandoSolicitudes() && !pedido()) { <p role="status">Buscando solicitudes pendientes…</p> }
      @if (errorSolicitudes()) {
        <div class="alerta alerta--error cotizacion__aviso">
          <p role="alert">{{ errorSolicitudes() }}</p>
          <button type="button" class="boton boton--texto" (click)="cargarSolicitudes()" [disabled]="guardando()">Reintentar lista</button>
        </div>
      } @else if (!cargandoSolicitudes() && !solicitudesDisponibles().length) {
        <p>No hay solicitudes pendientes de cotizar.</p>
      }
      @if (cargandoPropuesta()) { <p role="status" class="cotizacion__estado">Preparando la cotización…</p> }
      @if (errorPropuesta()) {
        <div class="alerta alerta--error cotizacion__aviso">
          <p role="alert">{{ errorPropuesta() }}</p>
          <button type="button" class="boton boton--texto" (click)="elegirSolicitud(pedido(), true)">Reintentar propuesta</button>
        </div>
      }

      @if (propuesta(); as actual) {
        @if (actual.observaciones) {
          <div class="cotizacion__nota">
            <strong>Observaciones de la solicitud</strong>
            <p>{{ actual.observaciones }}</p>
          </div>
        }
        <h3>Materiales y precios</h3>
        @if (errorMateriales()) {
          <div class="alerta alerta--info cotizacion__aviso">
            <p role="alert">{{ errorMateriales() }}</p>
            <button type="button" class="boton boton--texto" (click)="cargarMateriales()" [disabled]="guardando()">Reintentar catálogo</button>
          </div>
        }
        @for (linea of lineas; track linea; let i = $index) {
          <div class="cotizacion__linea">
            <label class="campo">
              <span class="campo__etiqueta">Material <span class="solo-lector">{{ i + 1 }}</span></span>
              <select [name]="'material'+i" [ngModel]="linea.material" (ngModelChange)="cambiarMaterial(linea, $event)" [disabled]="guardando()" required>
                <option [ngValue]="null">Elige un material</option>
                @if (materialNoDisponible(linea); as nombre) {
                  <option [ngValue]="linea.material" disabled>{{ nombre }} (no disponible)</option>
                }
                @for (material of materiales().values(); track material.id) {
                  <option [ngValue]="material.id">{{ material.nombre }}</option>
                }
              </select>
              @if (materialNoDisponible(linea)) { <small class="error-campo">Elige un material activo.</small> }
            </label>
            <label class="campo">
              <span class="campo__etiqueta">Cantidad (m³) <span class="solo-lector">{{ i + 1 }}</span></span>
              <input [name]="'cantidad'+i" type="number" inputmode="decimal" appFormato="decimal" min="0.001" [max]="cantidadMaxima" step="0.001" [(ngModel)]="linea.cantidad" [disabled]="guardando()" required>
            </label>
            <label class="campo">
              <span class="campo__etiqueta">Precio por m³ (CLP) <span class="solo-lector">{{ i + 1 }}</span></span>
              <input [name]="'precio'+i" type="number" inputmode="numeric" appFormato="entero" min="1" [max]="precioMaximo" step="1" [(ngModel)]="linea.precio" [disabled]="guardando()" required>
              @if (linea.material && materiales().has(linea.material) && !(linea.precio && linea.precio > 0)) {
                <small class="error-campo">Completa el precio por m³.</small>
              }
            </label>
            <div class="cotizacion__importe"><span class="campo__etiqueta">Subtotal</span><strong>{{ subtotal(linea) }}</strong></div>
            @if (lineas.length > 1) {
              <button type="button" class="boton boton--texto cotizacion__quitar" [attr.aria-label]="'Quitar material ' + (i + 1)" (click)="lineas.splice(i, 1)" [disabled]="guardando()">Quitar</button>
            }
          </div>
        }
        <button type="button" class="boton boton--texto" (click)="agregarMaterial()" [disabled]="guardando() || lineas.length >= 100 || !materiales().size">Agregar otro material</button>
        <label class="campo cotizacion__nota-cliente">
          <span class="campo__etiqueta">Observaciones para el cliente (opcional)</span>
          <textarea name="nota" [(ngModel)]="nota" [disabled]="guardando()" rows="3"></textarea>
        </label>
        <div class="cotizacion__total"><span>Total de la cotización</span><strong>{{ total() }}</strong></div>
        @if (motivoPendiente(); as motivo) { <p class="texto-suave cotizacion__estado">{{ motivo }}</p> }
        @if (errorEnvio()) { <p class="alerta alerta--error" role="alert">{{ errorEnvio() }}</p> }
        <div class="acciones cotizacion__acciones">
          <button type="submit" class="boton" [disabled]="guardando() || !!motivoPendiente()">
            {{ guardando() ? 'Guardando…' : (actual.acceso_portal === false ? 'Emitir cotización' : 'Enviar al cliente') }}
          </button>
          <button type="button" class="boton boton--secundario" (click)="cancelar.emit()" [disabled]="guardando()">Cancelar</button>
        </div>
      } @else {
        <button type="button" class="boton boton--secundario cotizacion__cancelar" (click)="cancelar.emit()">Cancelar</button>
      }
    </form>
  `,
  styleUrl: './cotizacion-propuesta.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CotizacionPropuestaComponent {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly titulo = viewChild<ElementRef<HTMLElement>>('titulo');
  private peticionPropuesta?: Subscription;
  private readonly solicitudes = signal<SolicitudPendiente[]>([]);
  private readonly catalogo = signal<MaterialCotizacion[]>([]);

  readonly pedidoInicial = input<number | null>(null);
  readonly guardando = input(false);
  readonly errorEnvio = input('');
  readonly enviar = output<EnvioCotizacion>();
  readonly cancelar = output<void>();
  readonly preparado = output<void>();
  readonly pedido = signal<number | null>(null);
  readonly propuesta = signal<PropuestaCotizacion | null>(null);
  readonly cargandoPropuesta = signal(false);
  readonly cargandoSolicitudes = signal(false);
  readonly errorSolicitudes = signal('');
  readonly errorMateriales = signal('');
  readonly errorPropuesta = signal('');
  readonly cantidadMaxima = cantidadMaxima;
  readonly precioMaximo = precioMaximo;
  readonly hoy = new Date().toISOString().slice(0, 10);
  readonly solicitudesDisponibles = computed(() => {
    const solicitudes = this.solicitudes();
    const id = this.pedido();
    if (id === null || solicitudes.some((item) => item.id === id)) return solicitudes;
    return [{ id, cliente: this.propuesta()?.cliente ?? '' }, ...solicitudes];
  });
  readonly materiales = computed(() => {
    const materiales = new Map(this.catalogo().map((material) => [material.id, material]));
    for (const linea of this.propuesta()?.lineas ?? []) {
      if (!linea.material_activo) materiales.delete(linea.material_id);
      else materiales.set(linea.material_id, { id: linea.material_id, nombre: linea.material, precio: linea.precio });
    }
    return materiales;
  });

  lineas: LineaCotizacion[] = [];
  vigencia = '';
  nota = '';

  constructor() {
    effect(() => {
      const inicial = this.pedidoInicial();
      untracked(() => this.elegirSolicitud(inicial ?? (this.solicitudes().length === 1 ? this.solicitudes()[0].id : null)));
    });
    this.cargarSolicitudes();
    this.cargarMateriales();
  }

  enfocar(): void { this.titulo()?.nativeElement.focus(); }

  cargarSolicitudes(): void {
    if (this.cargandoSolicitudes()) return;
    this.errorSolicitudes.set('');
    this.cargandoSolicitudes.set(true);
    const params = new HttpParams().set('pendientes', '1');
    this.http.get<{ filas: SolicitudPendiente[] }>('/api/flujo/pedidos', { params }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargandoSolicitudes.set(false)),
    ).subscribe({
      next: ({ filas }) => {
        this.solicitudes.set(filas);
        if (this.pedidoInicial() === null && this.pedido() === null && filas.length === 1) this.elegirSolicitud(filas[0].id);
      },
      error: (error) => this.errorSolicitudes.set(mensajeError(error, 'No se pudieron cargar las solicitudes pendientes.')),
    });
  }

  cargarMateriales(): void {
    this.errorMateriales.set('');
    this.http.get<{ filas: MaterialCotizacion[] }>('/api/flujo/materiales').pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: ({ filas }) => this.catalogo.set(filas),
      error: (error) => this.errorMateriales.set(mensajeError(error, 'No se pudo cargar el catálogo de materiales.')),
    });
  }

  elegirSolicitud(id: number | null, reintentar = false): void {
    if (this.guardando() || (!reintentar && id === this.pedido())) return;
    this.peticionPropuesta?.unsubscribe();
    this.pedido.set(id);
    this.propuesta.set(null);
    this.errorPropuesta.set('');
    this.preparado.emit();
    this.lineas = [];
    this.vigencia = '';
    this.nota = '';
    if (id === null) return;
    this.cargandoPropuesta.set(true);
    this.peticionPropuesta = this.http.get<PropuestaCotizacion>('/api/flujo/cotizacion-propuesta/' + id).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargandoPropuesta.set(false)),
    ).subscribe({
      next: (propuesta) => {
        this.vigencia = propuesta.hasta;
        this.lineas = propuesta.lineas.map((linea) => ({
          material: linea.material_id,
          cantidad: linea.cantidad_m3,
          precio: linea.precio,
        }));
        this.propuesta.set(propuesta);
      },
      error: (error) => this.errorPropuesta.set(mensajeError(error, 'No se pudo preparar la cotización.')),
    });
  }

  cambiarMaterial(linea: LineaCotizacion, id: number | null): void {
    linea.material = id;
    linea.precio = id === null ? null : this.materiales().get(id)?.precio ?? null;
  }

  agregarMaterial(): void {
    this.lineas.push({ material: null, cantidad: null, precio: null });
  }

  materialNoDisponible(linea: LineaCotizacion): string | undefined {
    if (linea.material === null || this.materiales().has(linea.material)) return undefined;
    return this.propuesta()?.lineas.find((actual) => actual.material_id === linea.material)?.material ?? 'Material';
  }

  motivoPendiente(): string {
    if (this.vigencia.length !== 10 || this.vigencia < this.hoy) return 'Selecciona una fecha de vigencia de hoy en adelante.';
    if (!this.lineas.length || this.lineas.some((linea) => linea.material === null || !this.materiales().has(linea.material))) {
      return 'Selecciona un material activo en cada fila.';
    }
    if (new Set(this.lineas.map((linea) => linea.material)).size !== this.lineas.length) return 'Cada material debe aparecer una sola vez.';
    if (this.lineas.some((linea) => !this.cantidadValida(linea.cantidad))) return 'Revisa que las cantidades sean mayores a cero y tengan hasta tres decimales.';
    if (this.lineas.some((linea) => !this.precioValido(linea.precio))) return 'Completa los precios con montos en pesos mayores a cero.';
    return '';
  }

  subtotal(linea: LineaCotizacion): string {
    if (!this.cantidadValida(linea.cantidad) || !this.precioValido(linea.precio)) return '—';
    return moneda.format(this.importe(linea.cantidad, linea.precio));
  }

  total(): string {
    let total = 0n;
    for (const linea of this.lineas) {
      if (!this.cantidadValida(linea.cantidad) || !this.precioValido(linea.precio)) return '—';
      total += this.importe(linea.cantidad, linea.precio);
    }
    return this.lineas.length ? moneda.format(total) : '—';
  }

  enviarPropuesta(): void {
    const propuesta = this.propuesta();
    if (!propuesta || this.guardando() || this.motivoPendiente()) return;
    this.enviar.emit({
      accesoPortal: propuesta.acceso_portal !== false,
      datos: { id: propuesta.pedido_id, hasta: this.vigencia, nota: this.nota.trim(), lineas: this.lineas.map((linea) => ({ ...linea })) },
    });
  }

  private cantidadValida(cantidad: number | null): cantidad is number {
    if (cantidad === null || !Number.isFinite(cantidad) || cantidad <= 0 || cantidad > cantidadMaxima) return false;
    const milesimas = cantidad * 1000;
    return Math.abs(milesimas - Math.round(milesimas)) < 0.0000001;
  }

  private precioValido(precio: number | null): precio is number {
    return precio !== null && Number.isInteger(precio) && precio > 0 && precio <= precioMaximo;
  }

  private importe(cantidad: number, precio: number): bigint {
    return (BigInt(Math.round(cantidad * 1000)) * BigInt(precio) + 500n) / 1000n;
  }
}
