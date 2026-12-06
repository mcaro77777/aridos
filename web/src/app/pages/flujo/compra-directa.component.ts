import { CurrencyPipe } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, Injector, input, OnInit, output, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { ComprobanteCompraComponent } from './comprobante-compra.component';
import { PagoSimuladoComponent } from './pago-simulado.component';

type Tarifa = { id: number; nombre: string; precio: number | string | null };
type Compra = { folio: string; token?: string; total: number; simulado: boolean; estado: 'pendiente' | 'confirmado' | 'en_revision' | 'rechazado'; urlPago?: string };
export type ConfiguracionPago = { compraDirectaHabilitada: boolean; pagoSimulado: boolean; pagoHabilitado: boolean; modoPruebas?: boolean; motivo?: string };

const precioMaximo = 1_000_000_000;
const cantidadMaxima = 999_999_999_999;

export function pagoFlowValido(valor: string): string | null {
  try {
    const url = new URL(valor);
    const esFlow = url.hostname === 'flow.cl' || url.hostname.endsWith('.flow.cl');
    return url.protocol === 'https:' && esFlow && !url.username && !url.password ? url.href : null;
  } catch {
    return null;
  }
}

export function cantidadEnMilesimas(valor: string): number | null {
  const texto = valor.trim();
  if (!texto) return 0;
  if (!/^\d{1,9}(?:[.,]\d{0,3})?$/.test(texto)) return null;
  const [entera, decimal = ''] = texto.split(/[.,]/);
  const cantidad = Number(entera) * 1000 + Number(decimal.padEnd(3, '0'));
  return cantidad <= cantidadMaxima ? cantidad : null;
}

export function normalizarRut(valor: string): string | null {
  const limpio = valor.trim().replaceAll(/[.\s-]/g, '').toUpperCase();
  if (!/^\d{1,8}[0-9K]$/.test(limpio)) return null;
  const numero = limpio.slice(0, -1).replace(/^0+/, '');
  if (!numero) return null;
  const suma = [...numero].reverse().reduce((total, cifra, indice) => total + Number(cifra) * (indice % 6 + 2), 0);
  const digito = 11 - suma % 11;
  const esperado = digito === 11 ? '0' : digito === 10 ? 'K' : String(digito);
  return limpio.at(-1) === esperado ? `${numero}-${esperado}` : null;
}

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-compra-directa',
  imports: [FormatoDirective, CurrencyPipe, RouterLink, FormsModule, EstadoVacioComponent, IconoComponent, ComprobanteCompraComponent, PagoSimuladoComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './compra-directa.component.html',
  styleUrl: './compra-directa.component.scss',
})
export class CompraDirectaComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private readonly campoRut = viewChild<ElementRef<HTMLInputElement>>('campoRut');
  private readonly resultadoTitulo = viewChild<ElementRef<HTMLElement>>('resultadoTitulo');
  private operacion = '';
  private readonly cantidades = signal(new Map<number, string>());
  readonly auth = inject(AuthService);
  readonly config = input<ConfiguracionPago | null>(null);
  readonly procesando = output<boolean>();
  readonly tarifas = signal<{ id: number; nombre: string; precio: number }[]>([]);
  readonly rut = signal('');
  readonly mostrarRut = signal(true);
  readonly errorRut = signal('');
  readonly errorTarifas = signal('');
  readonly errorPago = signal('');
  readonly cargando = signal(true);
  readonly pagando = signal(false);
  readonly mostrarPagoSimulado = signal(false);
  readonly compra = signal<Compra | null>(null);
  readonly filas = computed(() => this.tarifas().map((fila) => {
    const valor = this.cantidades().get(fila.id) ?? '';
    const milesimas = cantidadEnMilesimas(valor);
    const subtotal = milesimas === null ? 0 : Number((BigInt(milesimas) * BigInt(fila.precio) + 500n) / 1000n);
    return { ...fila, valor, milesimas, subtotal };
  }));
  readonly total = computed(() => this.filas().reduce((total, fila) => total + fila.subtotal, 0));
  readonly puedePagar = computed(() => this.config()?.pagoHabilitado === true && !this.cargando() && !this.pagando()
    && this.filas().every((fila) => fila.milesimas !== null) && this.total() > 0 && Number.isSafeInteger(this.total()));
  readonly correo = computed(() => this.auth.sesion()?.usuario ?? '');

  ngOnInit(): void {
    this.cargarTarifas();
    this.http.get<{ rut: string | null }>('/api/portal/flujo/perfil-compra')
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: ({ rut }) => {
          if (rut && !this.rut() && normalizarRut(rut)) {
            this.rut.set(rut);
            this.mostrarRut.set(false);
          }
        },
        // El formulario ya está disponible si no se puede consultar el RUT anterior.
        error: () => {},
      });
  }

  cargarTarifas(): void {
    this.cargando.set(true);
    this.errorTarifas.set('');
    this.http.get<{ filas: Tarifa[] }>('/api/portal/flujo/materiales')
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
        next: ({ filas }) => {
          const tarifas = filas.map((fila) => ({ ...fila, precio: Number(fila.precio) }))
            .filter((fila) => Number.isSafeInteger(fila.precio) && fila.precio > 0 && fila.precio <= precioMaximo)
            .sort((a, b) => a.nombre.localeCompare(b.nombre, 'es-CL'));
          const anteriores = this.tarifas();
          if (anteriores.length !== tarifas.length || tarifas.some((fila, i) => anteriores[i]?.id !== fila.id || anteriores[i]?.precio !== fila.precio)) {
            this.operacion = '';
          }
          this.tarifas.set(tarifas);
        },
        error: (err) => this.errorTarifas.set(mensajeError(err, 'No pudimos cargar los materiales. Inténtalo de nuevo.')),
      });
  }

  cambiarCantidad(id: number, valor: string): void {
    this.operacion = '';
    this.errorPago.set('');
    this.cantidades.update((actual) => new Map(actual).set(id, valor));
  }

  cambiarRut(rut: string): void {
    this.operacion = '';
    this.errorRut.set('');
    this.rut.set(rut);
  }

  editarRut(): void {
    this.mostrarRut.set(true);
    afterNextRender(() => this.campoRut()?.nativeElement.focus(), { injector: this.inyector });
  }

  pagar(): void {
    const rut = this.rutParaPagar();
    if (!rut || this.mostrarPagoSimulado()) return;
    if (this.config()?.pagoSimulado) {
      this.errorPago.set('');
      this.mostrarPagoSimulado.set(true);
      return;
    }
    this.enviarPago(rut);
  }

  confirmarPagoSimulado(): void {
    if (!this.mostrarPagoSimulado() || !this.config()?.pagoSimulado) return;
    const rut = this.rutParaPagar();
    if (rut) this.enviarPago(rut);
  }

  cerrarPagoSimulado(): void {
    if (!this.pagando()) this.mostrarPagoSimulado.set(false);
  }

  private rutParaPagar(): string | null {
    if (!this.puedePagar()) return null;
    const rut = normalizarRut(this.rut());
    if (!rut) {
      this.errorRut.set('Revisa el RUT. Puedes escribirlo como 11.111.111-1.');
      this.editarRut();
    }
    return rut;
  }

  private enviarPago(rut: string): void {
    this.operacion ||= crypto.randomUUID();
    this.errorPago.set('');
    this.pagando.set(true);
    this.procesando.emit(true);
    const lineas = this.filas().flatMap((fila) => fila.milesimas ? [{ material: fila.id, cantidad: fila.milesimas / 1000 }] : []);
    this.http.post<{ resultado: Compra }>('/api/portal/flujo/comprar', {
      rut, lineas, total: this.total(), operacion: this.operacion,
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => {
      this.pagando.set(false);
      this.mostrarPagoSimulado.set(false);
      this.procesando.emit(false);
    })).subscribe({
      next: ({ resultado }) => {
        const enlace = resultado.urlPago ? pagoFlowValido(resultado.urlPago) : null;
        if (resultado.estado === 'pendiente' && enlace) {
          window.location.assign(enlace);
          return;
        }
        this.compra.set(resultado);
        afterNextRender(() => this.resultadoTitulo()?.nativeElement.focus(), { injector: this.inyector });
      },
      error: (err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 0) {
          this.errorPago.set('Se cortó la conexión. Pulsa Pagar otra vez con las mismas cantidades para recuperar tu compra, o revisa Mis compras.');
          return;
        }
        const mensaje = mensajeError(err, 'No pudimos completar el pago. Revisa los datos e inténtalo de nuevo.');
        if (err instanceof HttpErrorResponse && err.status === 409 && /total cambió|precio/i.test(mensaje)) {
          this.errorPago.set('Algún precio cambió. Revisa el total actualizado antes de pagar.');
          this.cargarTarifas();
        } else if (/\bRUT\b/i.test(mensaje)) {
          this.errorRut.set(mensaje);
          this.editarRut();
        } else {
          this.errorPago.set(mensaje);
        }
      },
    });
  }

  reiniciar(): void {
    this.operacion = '';
    this.cantidades.set(new Map());
    if (normalizarRut(this.rut())) this.mostrarRut.set(false);
    this.compra.set(null);
    this.cargarTarifas();
  }
}
