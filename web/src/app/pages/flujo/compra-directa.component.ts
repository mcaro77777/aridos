import { CurrencyPipe } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';

type Tarifa = { id: number; nombre: string; precio: number | string | null };
type Compra = { folio: string; token: string; total: number; simulado: true };

@Component({
  selector: 'app-compra-directa',
  imports: [CurrencyPipe, RouterLink, FormsModule, EstadoVacioComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    :host { display: grid; gap: .85rem; min-width: 0; }
    .compra { overflow: hidden; }
    .tabla td { white-space: normal; }
    .tabla .numero { white-space: nowrap; }
    .cantidad { width: 9rem; max-width: 100%; text-align: right; }
    .pie-compra { display: flex; align-items: end; justify-content: space-between; flex-wrap: wrap; gap: 1rem; border-top: 1px solid var(--borde-suave); }
    .identificacion { flex: 0 1 18rem; }
    .identificacion small { font-weight: 400; }
    .pago { display: flex; align-items: center; flex-wrap: wrap; gap: .75rem 1.25rem; }
    .total { display: grid; color: var(--texto-suave); }
    .total strong { color: var(--texto); font-size: 1.45rem; }
    .alerta { margin: 0; }
    .resultado p { margin: .35rem 0 1rem; }
    .resultado .acciones { flex-wrap: wrap; }
    @media (max-width: 700px) {
      .identificacion, .pago { flex-basis: 100%; }
      .pago { justify-content: space-between; }
      .tabla td { align-items: center; }
    }
  `,
  template: `
    @if (compra(); as aprobada) {
      <section class="tarjeta tarjeta__contenido resultado" aria-labelledby="titulo-compra-aprobada">
        <h2 id="titulo-compra-aprobada" role="status">Pago de prueba aprobado</h2>
        <p>Compra <strong>{{ aprobada.folio }}</strong> · {{ aprobada.total | currency:'CLP':'symbol-narrow':'1.0-0' }}</p>
        <p>El correo de prueba quedó en cola. Presenta el QR y la identificación de prueba en el MOP. Allí se confirma la planta y se reservan los materiales al emitir el comprobante.</p>
        <div class="acciones">
          <a class="boton" [routerLink]="['/retiro', aprobada.token]">Abrir ficha con QR</a>
          <button class="boton boton--secundario" type="button" (click)="reiniciar()">Hacer otra compra</button>
        </div>
      </section>
    } @else {
      @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
      @if (cargando()) { <div class="tarjeta cargando" role="status">Cargando materiales y precios…</div> }
      @else if (tarifas().length) {
        <form class="tarjeta compra" (ngSubmit)="pagar()">
          <header class="tarjeta__cabecera">
            <h2>¿Cuántos áridos necesitas?</h2><span class="insignia insignia--parcial">Modo de pruebas</span>
          </header>
          <div class="tabla-contenedor">
            <table class="tabla tabla--adaptable">
              <thead><tr><th scope="col">Material</th><th scope="col" class="numero">Precio por m³</th>
                <th scope="col" class="numero">Cantidad (m³)</th><th scope="col" class="numero">Subtotal</th></tr></thead>
              <tbody>
                @for (fila of filas(); track fila.id) {
                  <tr>
                    <td data-etiqueta="Material"><strong>{{ fila.nombre }}</strong></td>
                    <td class="numero" data-etiqueta="Precio por m³">{{ fila.precio | currency:'CLP':'symbol-narrow':'1.0-0' }}</td>
                    <td class="numero" data-etiqueta="Cantidad (m³)">
                      <input class="control cantidad" type="number" inputmode="decimal" [attr.aria-label]="'Cantidad de ' + fila.nombre + ' en metros cúbicos'"
                        [name]="'cantidad-' + fila.id" min="0" max="999999999.999" step="0.001" placeholder="0"
                        [ngModel]="fila.cantidad" (ngModelChange)="cambiarCantidad(fila.id, $event)" [disabled]="pagando()">
                    </td>
                    <td class="numero" data-etiqueta="Subtotal">{{ fila.subtotal | currency:'CLP':'symbol-narrow':'1.0-0' }}</td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
          <div class="tarjeta__contenido pie-compra">
            <label class="campo identificacion">
              <span class="campo__etiqueta">RUT de prueba</span>
              <input type="text" name="rut" autocomplete="off" placeholder="11.111.111-1" maxlength="18" required
                [ngModel]="rut()" (ngModelChange)="cambiarRut($event)" [disabled]="pagando()">
              <small>Usa una identificación ficticia para el ensayo.</small>
            </label>
            <div class="pago">
              <span class="total" aria-live="polite">Total <strong>{{ total() | currency:'CLP':'symbol-narrow':'1.0-0' }}</strong></span>
              <button class="boton" type="submit" [disabled]="!puedePagar()">{{ pagando() ? 'Procesando…' : 'Simular pago con tarjeta' }}</button>
            </div>
          </div>
        </form>
      } @else if (!error()) {
        <div class="tarjeta"><app-estado-vacio titulo="Todavía no hay áridos con precio"
          detalle="Las tarifas aparecerán cuando el MOP las registre." icono="catalogos" /></div>
      }
      @if (!cargando() && error()) {
        <div><button type="button" class="boton boton--secundario" (click)="cargarTarifas()">Actualizar precios</button></div>
      }
    }
  `,
})
export class CompraDirectaComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private operacion = '';
  private readonly cantidades = signal(new Map<number, number | null>());
  readonly tarifas = signal<{ id: number; nombre: string; precio: number }[]>([]);
  readonly rut = signal('');
  readonly error = signal('');
  readonly cargando = signal(true);
  readonly pagando = signal(false);
  readonly compra = signal<Compra | null>(null);
  readonly filas = computed(() => this.tarifas().map((fila) => {
    const cantidad = this.cantidades().get(fila.id) ?? null;
    const milesimas = Math.round((cantidad ?? 0) * 1000);
    const valida = cantidad === null || (milesimas >= 0 && milesimas <= 999999999999 && Math.abs(cantidad * 1000 - milesimas) < 0.0000001);
    const subtotal = valida ? Number((BigInt(milesimas) * BigInt(fila.precio) + 500n) / 1000n) : 0;
    return { ...fila, cantidad, valida, subtotal };
  }));
  readonly total = computed(() => this.filas().reduce((total, fila) => total + fila.subtotal, 0));
  readonly puedePagar = computed(() => !this.pagando() && !!this.rut().trim() && this.filas().every((fila) => fila.valida)
    && this.total() > 0 && Number.isSafeInteger(this.total()));

  ngOnInit(): void { this.cargarTarifas(); }

  cargarTarifas(): void {
    this.cargando.set(true);
    this.error.set('');
    this.http.get<{ filas: Tarifa[] }>('/api/portal/flujo/materiales')
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
        next: ({ filas }) => {
          const tarifas = filas.map((fila) => ({ ...fila, precio: Number(fila.precio) }))
            .filter((fila) => Number.isSafeInteger(fila.precio) && fila.precio > 0 && fila.precio <= 1_000_000_000)
            .sort((a, b) => a.nombre.localeCompare(b.nombre, 'es-CL'));
          if (this.tarifas().length !== tarifas.length || tarifas.some((fila, i) => this.tarifas()[i]?.id !== fila.id || this.tarifas()[i]?.precio !== fila.precio)) this.operacion = '';
          this.tarifas.set(tarifas);
        },
        error: (err) => this.error.set(mensajeError(err, 'No pudimos cargar las tarifas.')),
      });
  }

  cambiarCantidad(id: number, cantidad: number | null): void {
    this.operacion = '';
    this.cantidades.update((actual) => new Map(actual).set(id, cantidad));
  }

  cambiarRut(rut: string): void {
    this.operacion = '';
    this.rut.set(rut);
  }

  pagar(): void {
    if (!this.puedePagar()) return;
    this.operacion ||= crypto.randomUUID();
    this.error.set('');
    this.pagando.set(true);
    const lineas = this.filas().filter((fila) => (fila.cantidad ?? 0) > 0)
      .map((fila) => ({ material: fila.id, cantidad: fila.cantidad }));
    this.http.post<{ resultado: Compra }>('/api/portal/flujo/comprar', {
      rut: this.rut().trim(), lineas, total: this.total(), operacion: this.operacion,
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.pagando.set(false))).subscribe({
      next: ({ resultado }) => this.compra.set(resultado),
      error: (err: unknown) => this.error.set(err instanceof HttpErrorResponse && err.status === 0
        ? 'Se interrumpió la conexión. Vuelve a enviar la misma compra para consultar el resultado.'
        : mensajeError(err, 'No pudimos completar el pago de prueba.')),
    });
  }

  reiniciar(): void {
    this.operacion = '';
    this.cantidades.set(new Map());
    this.compra.set(null);
    this.cargarTarifas();
  }
}
