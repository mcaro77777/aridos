import { CurrencyPipe, DatePipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, Injector, OnInit, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';

type Material = { id: number; nombre: string; precioActual: number | null };
type MovimientoPrecio = {
  id: number;
  anterior: number | null;
  nuevo: number | null;
  motivo: string;
  registradoPor: string;
  registradoEn: string;
};

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-precios-aridos',
  imports: [FormatoDirective, CurrencyPipe, DatePipe, EstadoVacioComponent, FormsModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host { display: grid; gap: .85rem; min-width: 0; }
    .tarjeta { overflow: hidden; }
    .tabla td { white-space: normal; overflow-wrap: anywhere; }
    .tabla tbody tr.elegido { background: var(--primario-suave); }
    .tabla .numero { white-space: nowrap; }
    .tabla .acciones { flex-wrap: wrap; }
    .formulario { border-color: var(--primario-borde); }
    .formulario h2 { scroll-margin-top: 6rem; }
    .formulario p { margin: .3rem 0 .85rem; }
    .rejilla-precios { display: grid; grid-template-columns: minmax(9rem, 14rem) 1fr; gap: .75rem; }
    .formulario .acciones { margin-top: .85rem; }
    .alerta { margin: 0; }
    @media (max-width: 700px) { .rejilla-precios { grid-template-columns: 1fr; } }
  `,
  template: `
    @if (mensaje()) { <p class="alerta alerta--exito" role="status">{{ mensaje() }}</p> }
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    @if (editando() && seleccionado(); as material) {
      <form class="tarjeta tarjeta__contenido formulario" aria-labelledby="titulo-precio" (ngSubmit)="guardar()">
        <h2 id="titulo-precio" #titulo tabindex="-1">Actualizar precio de {{ material.nombre }}</h2>
        <p>Precio vigente <strong>{{ material.precioActual == null ? 'Sin definir' : (material.precioActual | currency:'CLP':'symbol-narrow':'1.0-0') + ' por m³' }}</strong></p>
        <div class="rejilla-precios">
          <label class="campo"><span class="campo__etiqueta">Nuevo precio por m³ (CLP)</span>
            <input name="precio" type="number" inputmode="numeric" appFormato="entero" min="1" max="1000000000" step="1" required [ngModel]="precio()" (ngModelChange)="precio.set($event)" [disabled]="guardando()">
          </label>
          <label class="campo"><span class="campo__etiqueta">Motivo</span>
            <input name="motivo" maxlength="255" required [ngModel]="motivo()" (ngModelChange)="motivo.set($event)" [disabled]="guardando()">
          </label>
        </div>
        <div class="acciones">
          <button class="boton" type="submit" [disabled]="!puedeGuardar()">{{ guardando() ? 'Guardando…' : 'Guardar precio' }}</button>
          <button class="boton boton--secundario" type="button" (click)="editando.set(false)" [disabled]="guardando()">Cancelar</button>
        </div>
      </form>
    }
    <section class="tarjeta" aria-labelledby="titulo-tarifas" [attr.aria-busy]="cargando()">
      <header class="tarjeta__cabecera"><h2 id="titulo-tarifas">Tarifas vigentes</h2>
        <button class="boton boton--secundario" type="button" (click)="cargar()" [disabled]="cargando() || guardando()">Actualizar</button>
      </header>
      @if (cargando()) { <div class="cargando" role="status">Cargando precios…</div> }
      @else if (materiales().length) {
        <div class="tabla-contenedor"><table class="tabla tabla--adaptable">
          <thead><tr><th scope="col">Material</th><th scope="col" class="numero">Precio por m³</th><th scope="col">Acciones</th></tr></thead>
          <tbody>
            @for (material of materiales(); track material.id) {
              <tr [class.elegido]="material.id === seleccionadoId()">
                <td data-etiqueta="Material"><strong>{{ material.nombre }}</strong></td>
                <td class="numero" data-etiqueta="Precio por m³">
                  {{ material.precioActual == null ? 'Sin definir' : (material.precioActual | currency:'CLP':'symbol-narrow':'1.0-0') }}
                </td>
                <td data-etiqueta="Acciones"><div class="acciones">
                  <button class="boton boton--secundario" type="button" (click)="seleccionar(material, true)" [disabled]="guardando()"
                    [attr.aria-label]="(material.precioActual == null ? 'Definir precio de ' : 'Cambiar precio de ') + material.nombre">
                    {{ material.precioActual == null ? 'Definir precio' : 'Cambiar precio' }}
                  </button>
                  <button class="boton boton--texto" type="button" (click)="seleccionar(material, false)" [disabled]="guardando()"
                    [attr.aria-label]="'Ver historial de ' + material.nombre">Ver historial</button>
                </div></td>
              </tr>
            }
          </tbody>
        </table></div>
      } @else if (!error()) {
        <app-estado-vacio titulo="Aún no hay materiales activos" detalle="Registra un material en Catálogos para definir su precio." icono="catalogos" />
      }
    </section>
    @if (seleccionado(); as material) {
      <section class="tarjeta" aria-labelledby="titulo-historial-precios" [attr.aria-busy]="cargandoHistorial()">
        <header class="tarjeta__cabecera"><h2 id="titulo-historial-precios" #tituloHistorial tabindex="-1">Historial de {{ material.nombre }}</h2></header>
        @if (cargandoHistorial()) { <div class="cargando" role="status">Cargando historial…</div> }
        @else if (errorHistorial()) { <p class="tarjeta__contenido" role="alert">{{ errorHistorial() }}</p> }
        @else if (historial().length) {
          <div class="tabla-contenedor"><table class="tabla tabla--adaptable">
            <thead><tr><th scope="col">Fecha y hora</th><th scope="col" class="numero">Precio anterior</th><th scope="col" class="numero">Nuevo precio</th>
              <th scope="col">Responsable</th><th scope="col">Motivo</th></tr></thead>
            <tbody>
              @for (fila of historial(); track fila.id) {
                <tr><td data-etiqueta="Fecha y hora">{{ fila.registradoEn | date:'dd/MM/yyyy HH:mm' }}</td>
                  <td class="numero" data-etiqueta="Precio anterior">{{ fila.anterior == null ? 'Sin definir' : (fila.anterior | currency:'CLP':'symbol-narrow':'1.0-0') }}</td>
                  <td class="numero" data-etiqueta="Nuevo precio">{{ fila.nuevo == null ? 'Sin definir' : (fila.nuevo | currency:'CLP':'symbol-narrow':'1.0-0') }}</td>
                  <td data-etiqueta="Responsable">{{ fila.registradoPor }}</td><td data-etiqueta="Motivo">{{ fila.motivo }}</td></tr>
              }
            </tbody>
          </table></div>
        } @else {
          <app-estado-vacio titulo="Aún no hay cambios registrados" detalle="Los próximos cambios de precio aparecerán en el historial." />
        }
      </section>
    }
  `,
})
export class PreciosAridosComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly inyector = inject(Injector);
  private readonly destruccion = inject(DestroyRef);
  private readonly titulo = viewChild<ElementRef<HTMLElement>>('titulo');
  private readonly tituloHistorial = viewChild<ElementRef<HTMLElement>>('tituloHistorial');
  private readonly api = '/api/flujo/precios-aridos';
  private peticionHistorial?: Subscription;
  readonly materiales = signal<Material[]>([]);
  readonly historial = signal<MovimientoPrecio[]>([]);
  readonly seleccionadoId = signal<number | null>(null);
  readonly seleccionado = computed(() => this.materiales().find((material) => material.id === this.seleccionadoId()));
  readonly editando = signal(false);
  readonly cargando = signal(false);
  readonly cargandoHistorial = signal(false);
  readonly guardando = signal(false);
  readonly error = signal('');
  readonly errorHistorial = signal('');
  readonly mensaje = signal('');
  readonly precio = signal<number | null>(null);
  readonly motivo = signal('');
  readonly puedeGuardar = computed(() => {
    const precio = this.precio();
    const material = this.seleccionado();
    return !this.guardando() && !!material && precio !== null && Number.isSafeInteger(precio) && precio > 0 && precio <= 1_000_000_000
      && precio !== material.precioActual && !!this.motivo().trim();
  });

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    this.error.set('');
    this.cargando.set(true);
    this.editando.set(false);
    this.http.get<{ filas: Material[] }>(this.api).pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
      next: ({ filas }) => {
        this.materiales.set(filas);
        if (this.seleccionado()) this.cargarHistorial(this.seleccionadoId()!);
      },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos cargar los precios.')),
    });
  }

  seleccionar(material: Material, editar: boolean): void {
    this.seleccionadoId.set(material.id);
    this.editando.set(editar);
    this.precio.set(material.precioActual);
    this.motivo.set('');
    this.error.set('');
    this.mensaje.set('');
    this.cargarHistorial(material.id);
    afterNextRender(() => (editar ? this.titulo() : this.tituloHistorial())?.nativeElement.focus(), { injector: this.inyector });
  }

  guardar(): void {
    const material = this.seleccionado();
    const precio = this.precio();
    if (!this.puedeGuardar() || !material || precio === null) return;
    this.guardando.set(true);
    this.error.set('');
    this.http.put<{ resultado: { precioActual: number } }>(this.api + '/' + material.id, {
      precio, precioAnterior: material.precioActual, motivo: this.motivo().trim(),
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.guardando.set(false))).subscribe({
      next: ({ resultado }) => {
        this.materiales.update((actuales) => actuales.map((item) => item.id === material.id ? { ...item, precioActual: resultado.precioActual } : item));
        this.editando.set(false);
        this.mensaje.set('Precio actualizado.');
        this.cargarHistorial(material.id);
      },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos guardar la tarifa.')),
    });
  }

  private cargarHistorial(id: number): void {
    this.peticionHistorial?.unsubscribe();
    this.cargandoHistorial.set(true);
    this.errorHistorial.set('');
    this.peticionHistorial = this.http.get<{ filas: MovimientoPrecio[] }>(`${this.api}/${id}/historial`)
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargandoHistorial.set(false))).subscribe({
        next: ({ filas }) => this.historial.set(filas),
        error: (err) => this.errorHistorial.set(mensajeError(err, 'No pudimos cargar el historial del precio.')),
      });
  }
}
