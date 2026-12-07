import { DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize, Observable } from 'rxjs';
import { formatoDashboard } from '../../core/dashboard';
import { mensajeError } from '../../core/errores';
import { AyudaComponent } from '../../shared/ayuda.component';
import { FormatoDirective } from '../../shared/formato.directive';
import { IconoComponent } from '../../shared/icono.component';

type Pestana = 'costos' | 'repuestos' | 'presupuesto';

interface Costo {
  periodo: string; combustible: number; mantencion: number; remuneraciones: number; repuestos: number; otros: number;
  observacion: string; total: number; cargado: boolean; producidoM3: number; costoM3: number | null;
  actualizadoPor?: string; actualizadoEn?: string;
}
interface Repuesto {
  id: number; nombre: string; origen: 'continente' | 'isla'; via: 'barco' | 'avion' | 'local'; cantidad: number; consumoMensual: number;
  diasReposicion: number; costoUnitario: number | null; diasQueAlcanza: number | null; enRiesgo: boolean; actualizadoPor?: string; actualizadoEn?: string;
}
interface ItemPresupuesto { id: number; anio: number; item: string; asignado: number; ejecutado: number; actualizadoPor?: string; actualizadoEn?: string }

type Edicion =
  | { tipo: 'costo'; titulo: string; periodo: string; valor: Costo }
  | { tipo: 'repuesto'; titulo: string; id: number; valor: Omit<Repuesto, 'id' | 'diasQueAlcanza' | 'enRiesgo'> }
  | { tipo: 'presupuesto'; titulo: string; id: number; valor: Omit<ItemPresupuesto, 'id'> };

const meses = ['Enero', 'Febrero', 'Marzo', 'Abril', 'Mayo', 'Junio', 'Julio', 'Agosto', 'Septiembre', 'Octubre', 'Noviembre', 'Diciembre'];
const vias: Record<Repuesto['via'], string> = { barco: 'Barco', avion: 'Avión', local: 'En la isla' };

/** Carga de los datos que el dashboard no puede sacar del trámite: costos, repuestos y presupuesto. */
@Component({
  selector: 'app-datos-dashboard',
  imports: [DatePipe, DecimalPipe, FormsModule, FormatoDirective, IconoComponent, AyudaComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="datos">
      <div class="segmentos" role="group" aria-label="Qué datos cargar">
        @for (p of pestanas; track p.clave) {
          <button type="button" [attr.aria-pressed]="pestana() === p.clave" (click)="cambiar(p.clave)">{{ p.titulo }}</button>
        }
      </div>
      @if (aviso()) { <p class="alerta alerta--exito" role="status">{{ aviso() }}</p> }
      @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }

      @switch (pestana()) {
        @case ('costos') {
          <section class="tarjeta" aria-labelledby="titulo-costos">
            <header class="tarjeta__cabecera">
              <div>
                <h3 id="titulo-costos">Costos de operación por mes
                  <app-ayuda termino="costoOperacion" etiqueta="Costo de operación" />
                </h3>
                <p class="texto-suave">Se carga una vez al mes. El costo por m³ usa la producción registrada en Stock.</p>
              </div>
              <div class="anio" role="group" aria-label="Año">
                <button class="boton boton--secundario" type="button" (click)="cambiarAnio(-1)" aria-label="Año anterior"><app-icono nombre="volver" /></button>
                <strong>{{ anio() }}</strong>
                <button class="boton boton--secundario siguiente" type="button" (click)="cambiarAnio(1)" [disabled]="anio() >= anioActual" aria-label="Año siguiente"><app-icono nombre="volver" /></button>
              </div>
            </header>
            <div class="tabla-contenedor">
              <table class="tabla tabla--adaptable">
                <thead><tr><th>Mes</th><th class="numero">Total del mes</th><th class="numero">m³ producidos</th><th class="numero">Costo por m³</th><th>Registrado por</th><th><span class="solo-lector">Acciones</span></th></tr></thead>
                <tbody>
                  @for (c of costos(); track c.periodo; let i = $index) {
                    <tr [class.futuro]="esFuturo(c.periodo)">
                      <td data-etiqueta="Mes"><strong>{{ nombreMes(i) }}</strong></td>
                      <td data-etiqueta="Total del mes" class="numero">{{ c.cargado ? pesos(c.total) : '—' }}</td>
                      <td data-etiqueta="m³ producidos" class="numero">{{ c.producidoM3 | number:'1.0-1':'es-CL' }}</td>
                      <td data-etiqueta="Costo por m³" class="numero">{{ c.costoM3 === null ? (c.cargado ? 'Sin producción' : '—') : pesos(c.costoM3) }}</td>
                      <td data-etiqueta="Registrado por">@if (c.cargado) { {{ c.actualizadoPor }} <small class="texto-suave">{{ c.actualizadoEn | date:'dd/MM/yyyy' }}</small> }</td>
                      <td class="acciones-fila">
                        @if (!esFuturo(c.periodo)) {
                          <button class="boton boton--texto" type="button" (click)="editarCosto(c, i)">{{ c.cargado ? 'Editar' : 'Cargar' }}</button>
                          @if (c.cargado) {
                            <button class="boton boton--texto peligro" type="button" (click)="borrar('costo', c.periodo)">{{ porBorrar() === 'costo:' + c.periodo ? '¿Borrar? Confirmar' : 'Borrar' }}</button>
                          }
                        }
                      </td>
                    </tr>
                  }
                </tbody>
              </table>
            </div>
          </section>
        }
        @case ('repuestos') {
          <section class="tarjeta" aria-labelledby="titulo-repuestos">
            <header class="tarjeta__cabecera">
              <div>
                <h3 id="titulo-repuestos">Repuestos críticos
                  <app-ayuda termino="repuestoCritico" etiqueta="Repuesto crítico" />
                </h3>
                <p class="texto-suave">Actualiza la cantidad cuando entra o sale un repuesto de bodega.</p>
              </div>
              <button class="boton" type="button" (click)="nuevoRepuesto()"><app-icono nombre="mas" /> Agregar repuesto</button>
            </header>
            @if (repuestos().length === 0) {
              <p class="estado-vacio"><strong>Aún no hay repuestos críticos</strong>Agrega los repuestos que vienen del continente para ver si alcanzan.</p>
            } @else {
              <div class="tabla-contenedor">
                <table class="tabla tabla--adaptable">
                  <thead><tr><th>Repuesto</th><th>Llega</th><th class="numero">En bodega</th><th class="numero">Uso al mes</th><th class="numero">Alcanza</th><th class="numero">Reponer toma</th><th>Estado</th><th><span class="solo-lector">Acciones</span></th></tr></thead>
                  <tbody>
                    @for (r of repuestos(); track r.id) {
                      <tr>
                        <td data-etiqueta="Repuesto"><strong>{{ r.nombre }}</strong><small class="texto-suave origen">{{ r.origen === 'continente' ? 'del continente' : 'de la isla' }}</small></td>
                        <td data-etiqueta="Llega">{{ via(r.via) }}</td>
                        <td data-etiqueta="En bodega" class="numero">{{ r.cantidad | number:'1.0-2':'es-CL' }}</td>
                        <td data-etiqueta="Uso al mes" class="numero">{{ r.consumoMensual | number:'1.0-2':'es-CL' }}</td>
                        <td data-etiqueta="Alcanza" class="numero">{{ r.diasQueAlcanza === null ? 'Sin uso' : dias(r.diasQueAlcanza) }}</td>
                        <td data-etiqueta="Reponer toma" class="numero">{{ dias(r.diasReposicion) }}</td>
                        <td data-etiqueta="Estado"><span class="insignia" [class.insignia--anulada]="r.enRiesgo" [class.insignia--completa]="!r.enRiesgo">{{ r.enRiesgo ? 'En riesgo' : 'Alcanza' }}</span></td>
                        <td class="acciones-fila">
                          <button class="boton boton--texto" type="button" (click)="editarRepuesto(r)">Editar</button>
                          <button class="boton boton--texto peligro" type="button" (click)="borrar('repuesto', r.id)">{{ porBorrar() === 'repuesto:' + r.id ? '¿Quitar? Confirmar' : 'Quitar' }}</button>
                        </td>
                      </tr>
                    }
                  </tbody>
                </table>
              </div>
            }
          </section>
        }
        @case ('presupuesto') {
          <section class="tarjeta" aria-labelledby="titulo-presupuesto">
            <header class="tarjeta__cabecera">
              <div>
                <h3 id="titulo-presupuesto">Presupuesto {{ anio() }}
                  <app-ayuda termino="presupuesto" etiqueta="Presupuesto" />
                </h3>
                <p class="texto-suave">Actualiza lo gastado una vez al mes.</p>
              </div>
              <div class="acciones">
                <div class="anio" role="group" aria-label="Año">
                  <button class="boton boton--secundario" type="button" (click)="cambiarAnio(-1)" aria-label="Año anterior"><app-icono nombre="volver" /></button>
                  <strong>{{ anio() }}</strong>
                  <button class="boton boton--secundario siguiente" type="button" (click)="cambiarAnio(1)" [disabled]="anio() > anioActual" aria-label="Año siguiente"><app-icono nombre="volver" /></button>
                </div>
                <button class="boton" type="button" (click)="nuevoItem()"><app-icono nombre="mas" /> Agregar ítem</button>
              </div>
            </header>
            @if (presupuesto().length === 0) {
              <p class="estado-vacio"><strong>Sin presupuesto para {{ anio() }}</strong>Agrega cada ítem con su monto asignado.</p>
            } @else {
              <div class="tabla-contenedor">
                <table class="tabla tabla--adaptable">
                  <thead><tr><th>Ítem</th><th class="numero">Asignado</th><th class="numero">Gastado</th><th class="numero">Ejecución</th><th><span class="solo-lector">Acciones</span></th></tr></thead>
                  <tbody>
                    @for (p of presupuesto(); track p.id) {
                      <tr>
                        <td data-etiqueta="Ítem"><strong>{{ p.item }}</strong></td>
                        <td data-etiqueta="Asignado" class="numero">{{ pesos(p.asignado) }}</td>
                        <td data-etiqueta="Gastado" class="numero">{{ pesos(p.ejecutado) }}</td>
                        <td data-etiqueta="Ejecución" class="numero" [class.excedido]="p.ejecutado > p.asignado">{{ porcentaje(p.ejecutado, p.asignado) }}</td>
                        <td class="acciones-fila">
                          <button class="boton boton--texto" type="button" (click)="editarItem(p)">Editar</button>
                          <button class="boton boton--texto peligro" type="button" (click)="borrar('presupuesto', p.id)">{{ porBorrar() === 'presupuesto:' + p.id ? '¿Borrar? Confirmar' : 'Borrar' }}</button>
                        </td>
                      </tr>
                    }
                  </tbody>
                  <tfoot><tr><th>Total</th><th class="numero">{{ pesos(totalPresupuesto().asignado) }}</th><th class="numero">{{ pesos(totalPresupuesto().ejecutado) }}</th><th class="numero">{{ porcentaje(totalPresupuesto().ejecutado, totalPresupuesto().asignado) }}</th><th></th></tr></tfoot>
                </table>
              </div>
            }
          </section>
        }
      }
    </div>

    @if (edicion(); as e) {
      <div class="modal-fondo" (keydown.escape)="cerrar()">
        <form class="modal" role="dialog" aria-modal="true" aria-labelledby="titulo-edicion" (ngSubmit)="guardar()" #f="ngForm">
          <div class="modal__cabecera">
            <h2 id="titulo-edicion">{{ e.titulo }}</h2>
            <button class="cerrar-modal" type="button" (click)="cerrar()" aria-label="Cerrar"><app-icono nombre="cerrar" /></button>
          </div>
          <div class="modal__cuerpo">
            @if (errorModal()) { <div class="alerta alerta--error" role="alert">{{ errorModal() }}</div> }
            @switch (e.tipo) {
              @case ('costo') {
                <p class="texto-suave">Montos en pesos, sin puntos. Deja en 0 lo que no corresponda.</p>
                <div class="rejilla-formulario">
                  @for (campo of camposCosto; track campo.clave) {
                    <div class="campo">
                      <label [for]="'costo-' + campo.clave">{{ campo.titulo }}</label>
                      <input [id]="'costo-' + campo.clave" type="number" inputmode="numeric" appFormato="entero" min="0" step="1" [name]="campo.clave"
                        [(ngModel)]="$any(e.valor)[campo.clave]" required>
                    </div>
                  }
                  <div class="campo">
                    <span class="campo__etiqueta">Total del mes</span>
                    <strong class="total">{{ pesos(totalCosto(e.valor)) }}</strong>
                  </div>
                  <div class="campo ancho-completo">
                    <label for="costo-observacion">Observación (opcional)</label>
                    <input id="costo-observacion" type="text" name="observacion" maxlength="255" [(ngModel)]="e.valor.observacion" placeholder="Ej.: incluye mantención anual">
                  </div>
                </div>
              }
              @case ('repuesto') {
                <div class="rejilla-formulario">
                  <div class="campo ancho-completo">
                    <label for="rep-nombre">Nombre del repuesto *</label>
                    <input id="rep-nombre" type="text" name="nombre" maxlength="120" required [(ngModel)]="e.valor.nombre" placeholder="Ej.: Mandíbula de chancadora">
                  </div>
                  <div class="campo">
                    <label for="rep-origen">De dónde viene *</label>
                    <select id="rep-origen" name="origen" [(ngModel)]="e.valor.origen" (ngModelChange)="ajustarVia($event)">
                      <option value="continente">Del continente</option>
                      <option value="isla">Se consigue en la isla</option>
                    </select>
                  </div>
                  <div class="campo">
                    <label for="rep-via">Cómo llega *</label>
                    <select id="rep-via" name="via" [(ngModel)]="e.valor.via">
                      <option value="barco">Barco</option>
                      <option value="avion">Avión</option>
                      <option value="local">Se compra en la isla</option>
                    </select>
                  </div>
                  <div class="campo">
                    <label for="rep-cantidad">Cantidad en bodega *</label>
                    <input id="rep-cantidad" type="number" inputmode="decimal" appFormato="decimal" min="0" step="0.01" name="cantidad" required [(ngModel)]="e.valor.cantidad">
                  </div>
                  <div class="campo">
                    <label for="rep-consumo">Se usan al mes *</label>
                    <input id="rep-consumo" type="number" inputmode="decimal" appFormato="decimal" min="0" step="0.01" name="consumo" required [(ngModel)]="e.valor.consumoMensual">
                    <small>En un mes normal de trabajo.</small>
                  </div>
                  <div class="campo">
                    <label for="rep-dias">Días para reponerlo *</label>
                    <input id="rep-dias" type="number" inputmode="numeric" appFormato="entero" min="0" max="730" step="1" name="dias" required [(ngModel)]="e.valor.diasReposicion">
                    <small>Desde que se pide hasta que llega a la isla.</small>
                  </div>
                  <div class="campo">
                    <label for="rep-costo">Costo unitario (opcional)</label>
                    <input id="rep-costo" type="number" inputmode="numeric" appFormato="entero" min="0" step="1" name="costo" [(ngModel)]="e.valor.costoUnitario">
                    <small>En pesos, puesto en la isla.</small>
                  </div>
                </div>
              }
              @case ('presupuesto') {
                <div class="rejilla-formulario">
                  <div class="campo ancho-completo">
                    <label for="pre-item">Ítem *</label>
                    <input id="pre-item" type="text" name="item" maxlength="120" required [(ngModel)]="e.valor.item" placeholder="Ej.: Combustible y lubricantes">
                  </div>
                  <div class="campo">
                    <label for="pre-asignado">Monto asignado *</label>
                    <input id="pre-asignado" type="number" inputmode="numeric" appFormato="entero" min="1" step="1" name="asignado" required [(ngModel)]="e.valor.asignado">
                  </div>
                  <div class="campo">
                    <label for="pre-ejecutado">Gastado a la fecha *</label>
                    <input id="pre-ejecutado" type="number" inputmode="numeric" appFormato="entero" min="0" step="1" name="ejecutado" required [(ngModel)]="e.valor.ejecutado">
                  </div>
                </div>
              }
            }
          </div>
          <div class="modal__acciones">
            <button class="boton boton--secundario" type="button" (click)="cerrar()" [disabled]="guardando()">Cancelar</button>
            <button class="boton" type="submit" [disabled]="guardando() || f.invalid">{{ guardando() ? 'Guardando…' : 'Guardar' }}</button>
          </div>
        </form>
      </div>
    }
  `,
  styles: [`
    .datos { display: grid; gap: 1rem; }
    .segmentos { display: flex; flex-wrap: wrap; gap: .45rem; }
    .segmentos button { min-height: 44px; padding: .4rem .95rem; border: 1px solid var(--borde); border-radius: var(--radio-control); background: var(--superficie); color: var(--texto-suave); font-weight: 650; cursor: pointer; }
    .segmentos button:hover { background: var(--hover); }
    .segmentos button[aria-pressed='true'] { background: var(--primario-suave); border-color: var(--primario-borde); color: var(--primario-oscuro); }
    .tarjeta__cabecera { flex-wrap: wrap; }
    .tarjeta__cabecera h3 { display: flex; align-items: center; gap: .4rem; margin: 0; }
    .tarjeta__cabecera p { margin: .2rem 0 0; }
    .anio { display: flex; align-items: center; gap: .5rem; }
    .anio .boton { min-height: 38px; padding: .3rem .55rem; }
    .anio .siguiente app-icono { transform: rotate(180deg); }
    .anio strong { min-width: 3.2rem; text-align: center; font-size: 1.1rem; }
    .acciones-fila { text-align: right; white-space: nowrap; }
    .peligro { color: var(--peligro); }
    .origen { display: block; }
    tr.futuro td { color: var(--texto-suave); }
    tfoot th { padding: .64rem 1rem; border-top: 2px solid var(--borde); text-align: left; }
    tfoot .numero { text-align: right; }
    .excedido { color: var(--peligro); font-weight: 750; }
    .total { font-size: 1.3rem; min-height: 46px; display: flex; align-items: center; }
    .estado-vacio strong { margin-bottom: .3rem; }
  `],
})
export class DatosDashboardComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  /** Avisa al dashboard que cambió algo, para recalcular los indicadores. */
  readonly cambio = output<void>();
  readonly pestanas: { clave: Pestana; titulo: string }[] = [
    { clave: 'costos', titulo: 'Costos' }, { clave: 'repuestos', titulo: 'Repuestos' }, { clave: 'presupuesto', titulo: 'Presupuesto' },
  ];
  readonly camposCosto = [
    { clave: 'combustible', titulo: 'Combustible' }, { clave: 'mantencion', titulo: 'Mantención' },
    { clave: 'remuneraciones', titulo: 'Remuneraciones' }, { clave: 'repuestos', titulo: 'Repuestos' }, { clave: 'otros', titulo: 'Otros' },
  ] as const;
  readonly anioActual = Number(new Date().toLocaleString('en-US', { year: 'numeric', timeZone: 'Pacific/Easter' }));
  private readonly mesActual = new Date().toLocaleString('sv-SE', { year: 'numeric', month: '2-digit', timeZone: 'Pacific/Easter' }).slice(0, 7);
  readonly pestana = signal<Pestana>('costos');
  readonly anio = signal(this.anioActual);
  readonly costos = signal<Costo[]>([]);
  readonly repuestos = signal<Repuesto[]>([]);
  readonly presupuesto = signal<ItemPresupuesto[]>([]);
  readonly edicion = signal<Edicion | null>(null);
  readonly error = signal('');
  readonly errorModal = signal('');
  readonly aviso = signal('');
  readonly guardando = signal(false);
  readonly porBorrar = signal('');
  readonly totalPresupuesto = computed(() => this.presupuesto().reduce(
    (t, p) => ({ asignado: t.asignado + p.asignado, ejecutado: t.ejecutado + p.ejecutado }), { asignado: 0, ejecutado: 0 }));

  ngOnInit(): void { this.cargar(); }

  cambiar(p: Pestana): void {
    this.pestana.set(p);
    this.anio.set(this.anioActual);
    this.porBorrar.set('');
    this.aviso.set('');
    this.cargar();
  }

  cambiarAnio(paso: number): void {
    this.anio.update((a) => a + paso);
    this.porBorrar.set('');
    this.cargar();
  }

  cargar(): void {
    this.error.set('');
    const pestana = this.pestana();
    const ruta = pestana === 'repuestos' ? '/api/dashboard/repuestos' : `/api/dashboard/${pestana}?anio=${this.anio()}`;
    this.http.get<{ filas: never[] }>(ruta).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: ({ filas }) => {
        if (pestana === 'costos') this.costos.set(filas);
        else if (pestana === 'repuestos') this.repuestos.set(filas);
        else this.presupuesto.set(filas);
      },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos cargar los datos.')),
    });
  }

  nombreMes(i: number): string { return meses[i]; }
  esFuturo(periodo: string): boolean { return periodo > this.mesActual; }
  pesos(v: number): string { return formatoDashboard(v, 'clp'); }
  dias(v: number): string { return formatoDashboard(v, 'dias'); }
  via(v: Repuesto['via']): string { return vias[v]; }
  porcentaje(parte: number, total: number): string { return total > 0 ? formatoDashboard(Math.round(1000 * parte / total) / 10, 'porcentaje') : '—'; }
  totalCosto(c: Costo): number { return this.camposCosto.reduce((t, campo) => t + (Number(c[campo.clave]) || 0), 0); }

  editarCosto(c: Costo, i: number): void {
    this.abrir({ tipo: 'costo', titulo: `Costos de ${meses[i].toLowerCase()} de ${this.anio()}`, periodo: c.periodo, valor: { ...c } });
  }

  nuevoRepuesto(): void {
    this.abrir({ tipo: 'repuesto', titulo: 'Agregar repuesto crítico', id: 0,
      valor: { nombre: '', origen: 'continente', via: 'barco', cantidad: 0, consumoMensual: 0, diasReposicion: 30, costoUnitario: null } });
  }

  editarRepuesto(r: Repuesto): void {
    const { id, diasQueAlcanza: _d, enRiesgo: _r, ...valor } = r;
    this.abrir({ tipo: 'repuesto', titulo: 'Editar repuesto', id, valor });
  }

  ajustarVia(origen: string): void {
    const e = this.edicion();
    if (e?.tipo !== 'repuesto') return;
    if (origen === 'isla') e.valor.via = 'local';
    else if (e.valor.via === 'local') e.valor.via = 'barco';
  }

  nuevoItem(): void {
    this.abrir({ tipo: 'presupuesto', titulo: `Agregar ítem al presupuesto ${this.anio()}`, id: 0, valor: { anio: this.anio(), item: '', asignado: 0, ejecutado: 0 } });
  }

  editarItem(p: ItemPresupuesto): void {
    const { id, ...valor } = p;
    this.abrir({ tipo: 'presupuesto', titulo: 'Editar ítem del presupuesto', id, valor });
  }

  private abrir(e: Edicion): void {
    this.errorModal.set('');
    this.aviso.set('');
    this.porBorrar.set('');
    this.edicion.set(e);
  }

  cerrar(): void {
    if (!this.guardando()) this.edicion.set(null);
  }

  guardar(): void {
    const e = this.edicion();
    if (!e) return;
    let peticion: Observable<unknown>;
    if (e.tipo === 'costo') {
      const v = e.valor;
      peticion = this.http.put(`/api/dashboard/costos/${e.periodo}`, {
        combustible: Number(v.combustible) || 0, mantencion: Number(v.mantencion) || 0, remuneraciones: Number(v.remuneraciones) || 0,
        repuestos: Number(v.repuestos) || 0, otros: Number(v.otros) || 0, observacion: v.observacion ?? '',
      });
    } else if (e.tipo === 'repuesto') {
      const v = e.valor;
      const cuerpo = { ...v, cantidad: Number(v.cantidad) || 0, consumoMensual: Number(v.consumoMensual) || 0, diasReposicion: Number(v.diasReposicion) || 0,
        costoUnitario: v.costoUnitario === null || (v.costoUnitario as unknown) === '' ? null : Number(v.costoUnitario) };
      peticion = e.id ? this.http.put(`/api/dashboard/repuestos/${e.id}`, cuerpo) : this.http.post('/api/dashboard/repuestos', cuerpo);
    } else {
      const v = e.valor;
      const cuerpo = { ...v, asignado: Number(v.asignado) || 0, ejecutado: Number(v.ejecutado) || 0 };
      peticion = e.id ? this.http.put(`/api/dashboard/presupuesto/${e.id}`, cuerpo) : this.http.post('/api/dashboard/presupuesto', cuerpo);
    }
    this.guardando.set(true);
    this.errorModal.set('');
    peticion.pipe(finalize(() => this.guardando.set(false)), takeUntilDestroyed(this.destruccion)).subscribe({
      next: () => {
        this.edicion.set(null);
        this.aviso.set('Guardado. El dashboard ya usa el dato nuevo.');
        this.cargar();
        this.cambio.emit();
      },
      error: (err) => this.errorModal.set(mensajeError(err, 'No pudimos guardar.')),
    });
  }

  /** Borrar pide un segundo clic en el mismo botón, sin abrir un diálogo del navegador. */
  borrar(tipo: 'costo' | 'repuesto' | 'presupuesto', id: string | number): void {
    const clave = `${tipo}:${id}`;
    if (this.porBorrar() !== clave) {
      this.porBorrar.set(clave);
      return;
    }
    this.porBorrar.set('');
    const ruta = tipo === 'costo' ? `/api/dashboard/costos/${id}` : tipo === 'repuesto' ? `/api/dashboard/repuestos/${id}` : `/api/dashboard/presupuesto/${id}`;
    this.http.delete(ruta).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: () => {
        this.aviso.set(tipo === 'repuesto' ? 'Repuesto quitado de la lista.' : 'Dato borrado.');
        this.cargar();
        this.cambio.emit();
      },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos borrar.')),
    });
  }
}
