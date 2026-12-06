import { CurrencyPipe } from '@angular/common';
import { HttpClient, HttpErrorResponse } from '@angular/common/http';
import {
  afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef,
  effect, ElementRef, inject, Injector, input, OnInit, output, signal, untracked, viewChild,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { finalize, forkJoin } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { patronTokenRetiro } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { FichaRetiroComponent } from '../retiro-qr/ficha-retiro.component';
import { cantidadEnMilesimas, normalizarRut, pagoFlowValido } from './compra-directa.component';
import { ComprobanteCompraComponent } from './comprobante-compra.component';
import { PagoSimuladoComponent } from './pago-simulado.component';

type Cliente = { rut: string; nombre: string; apellido: string; celular: string; correo: string };
type Medio = 'tarjeta' | 'transferencia';
type Tarifa = { id: number; nombre: string; precioActual: number | null };
type Cuenta = { id: number; codigo: string; titular: string; rutTitular: string; banco: string; tipoCuenta: string; numeroCuenta: string };
type Configuracion = { compraDirectaHabilitada: boolean; tarjetaHabilitada: boolean; tarjetaSimulada: boolean; tarjetasMotivo?: string; cuentas: Cuenta[] };
type Solicitud = Cliente & {
  lineas: { material: number; cantidad: number }[]; total: number; operacion: string;
  medio: Medio; cuenta?: number; referencia?: string; fecha?: string;
};
type Venta = {
  folio: string; total: number; estado: 'en_revision' | 'confirmado' | 'pendiente' | 'rechazado' | 'anulado';
  urlPago?: string; token?: string; simulado: boolean; medio: Medio;
};

const rutaVentas = '/api/mop/ventas';
const clienteVacio: Cliente = { rut: '', nombre: '', apellido: '', celular: '', correo: '' };
const patronFolio = /^AR-[a-zA-Z0-9_-]{1,61}$/i;
const estadosVenta: Record<Venta['estado'], string> = {
  confirmado: 'Venta pagada',
  en_revision: 'Pago en revisión',
  pendiente: 'Pago pendiente',
  rechazado: 'Pago rechazado',
  anulado: 'Pago anulado',
};

import { correoValido, FormatoDirective, limpiarFormato, nombreValido } from '../../shared/formato.directive';
@Component({
  selector: 'app-venta-presencial',
  imports: [FormatoDirective,
    ComprobanteCompraComponent, CurrencyPipe, EstadoVacioComponent,
    FichaRetiroComponent, FormsModule, IconoComponent, PagoSimuladoComponent,
  ],
  templateUrl: './venta-presencial.component.html',
  styleUrl: './venta-presencial.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class VentaPresencialComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly resultadoTitulo = viewChild<unknown, ElementRef<HTMLElement>>('resultadoTitulo', { read: ElementRef });
  private readonly alerta = viewChild<ElementRef<HTMLElement>>('alerta');
  private readonly formulario = viewChild<unknown, ElementRef<HTMLFormElement>>('formulario', { read: ElementRef });
  private readonly cantidades = signal(new Map<number, string>());
  private readonly reintentoPendiente = signal<Solicitud | null>(null);

  readonly folio = input('');
  readonly procesando = output<boolean>();
  readonly estados = estadosVenta;
  readonly cliente = signal<Cliente>(clienteVacio);
  readonly erroresCliente = signal<Partial<Cliente>>({});
  readonly configuracion = signal<Configuracion | null>(null);
  readonly tarifas = signal<{ id: number; nombre: string; precio: number }[]>([]);
  readonly medio = signal<Medio | null>(null);
  readonly cuentaId = signal<number | null>(null);
  readonly referencia = signal('');
  readonly fecha = signal('');
  readonly venta = signal<Venta | null>(null);
  readonly consultandoFolio = signal('');
  readonly cargandoEstado = signal(false);
  readonly cargando = signal(true);
  readonly guardando = signal(false);
  readonly emitiendoRetiro = signal(false);
  readonly mostrarSimulador = signal(false);
  readonly errorCarga = signal('');
  readonly errorConsulta = signal('');
  readonly errorVenta = signal('');
  readonly bloqueado = computed(() => this.guardando() || this.reintentoPendiente() !== null);
  readonly puedeReintentar = computed(() => !this.guardando() && this.reintentoPendiente() !== null);
  readonly cuenta = computed(() => this.configuracion()?.cuentas.find((cuenta) => cuenta.id === this.cuentaId()));
  readonly token = computed(() => {
    const compra = this.venta();
    return compra?.estado === 'confirmado' && compra.token && patronTokenRetiro.test(compra.token) ? compra.token : '';
  });
  readonly enlacePago = computed(() => {
    const compra = this.venta();
    return compra?.estado === 'pendiente' && compra.urlPago ? pagoFlowValido(compra.urlPago) : null;
  });
  readonly filas = computed(() => this.tarifas().map((tarifa) => {
    const valor = this.cantidades().get(tarifa.id) ?? '';
    const milesimas = cantidadEnMilesimas(valor);
    const subtotal = milesimas === null ? 0 : Number((BigInt(milesimas) * BigInt(tarifa.precio) + 500n) / 1000n);
    return { ...tarifa, valor, milesimas, subtotal };
  }));
  readonly total = computed(() => this.filas().reduce((total, fila) => total + fila.subtotal, 0));
  readonly medioDisponible = computed(() => this.medio() === 'tarjeta'
    ? this.configuracion()?.tarjetaHabilitada === true
    : this.medio() === 'transferencia' && Boolean(this.configuracion()?.cuentas.length));

  constructor() {
    effect(() => {
      const folio = this.folio();
      if (folio) untracked(() => {
        if (this.venta()?.folio !== folio) this.consultar(folio, true);
      });
    });
  }

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    this.cargando.set(true);
    this.errorCarga.set('');
    forkJoin({
      configuracion: this.http.get<Configuracion>(rutaVentas + '/configuracion'),
      tarifas: this.http.get<{ filas: Tarifa[] }>('/api/flujo/precios-aridos'),
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
      next: ({ configuracion, tarifas }) => {
        this.configuracion.set(configuracion);
        this.tarifas.set(tarifas.filas.flatMap(({ id, nombre, precioActual }) => {
          const precio = Number(precioActual);
          return Number.isSafeInteger(precio) && precio > 0 && precio <= 1_000_000_000 ? [{ id, nombre, precio }] : [];
        }));
        const cuentas = configuracion.cuentas;
        if (!cuentas.some((cuenta) => cuenta.id === this.cuentaId())) {
          this.cuentaId.set(cuentas.length === 1 ? cuentas[0].id : null);
        }
        if (!this.medioDisponible()) this.medio.set(configuracion.tarjetaHabilitada ? 'tarjeta' : cuentas.length ? 'transferencia' : null);
      },
      error: (error: unknown) => this.errorCarga.set(mensajeError(error, 'No pudimos cargar materiales y medios de pago.')),
    });
  }

  editarCliente(campo: keyof Cliente, valor: string): void {
    this.cliente.update((cliente) => ({ ...cliente, [campo]: valor }));
    this.erroresCliente.update((errores) => ({ ...errores, [campo]: undefined }));
    this.errorVenta.set('');
  }

  editarCelular(campo: HTMLInputElement): void {
    const valor = campo.value;
    const celular = limpiarFormato('celular', valor);
    if (celular !== valor) {
      const posicion = valor.slice(0, campo.selectionStart ?? valor.length).replace(/[^0-9]/g, '').length;
      campo.value = celular;
      campo.setSelectionRange(posicion, posicion);
    }
    this.editarCliente('celular', celular);
  }

  editarCantidad(id: number, valor: string): void {
    this.cantidades.update((cantidades) => new Map(cantidades).set(id, valor));
    this.errorVenta.set('');
  }

  cambiarMedio(medio: Medio): void {
    this.medio.set(medio);
    this.errorVenta.set('');
  }

  preparar(): void {
    const datos = this.validar();
    if (!datos) return;
    if (datos.medio === 'tarjeta' && this.configuracion()?.tarjetaSimulada) {
      this.mostrarSimulador.set(true);
      return;
    }
    this.enviar(datos);
  }

  confirmarSimulacion(): void {
    if (!this.mostrarSimulador() || !this.configuracion()?.tarjetaSimulada) return;
    const datos = this.validar();
    if (datos) this.enviar(datos);
  }

  cancelarSimulacion(): void {
    if (!this.guardando()) this.mostrarSimulador.set(false);
  }

  reintentar(): void {
    const datos = this.reintentoPendiente();
    if (datos && !this.guardando()) this.enviar(datos);
  }

  consultar(folio: string, enfocar = false): void {
    if (!folio || this.cargandoEstado() || this.emitiendoRetiro()) return;
    if (this.venta()?.folio !== folio) this.venta.set(null);
    this.consultandoFolio.set(folio);
    this.errorConsulta.set('');
    if (!patronFolio.test(folio)) {
      this.errorConsulta.set('Revisa el folio de la venta.');
      return;
    }
    this.cargandoEstado.set(true);
    this.http.get<{ resultado: Venta }>(rutaVentas + '/' + encodeURIComponent(folio))
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargandoEstado.set(false))).subscribe({
        next: ({ resultado }) => {
          this.venta.set(resultado);
          if (enfocar) this.enfocarResultado();
        },
        error: (error: unknown) => this.errorConsulta.set(mensajeError(error, 'No pudimos consultar el estado de la venta.')),
      });
  }

  nuevaVenta(): void {
    if (this.emitiendoRetiro()) return;
    this.venta.set(null);
    this.consultandoFolio.set('');
    this.cliente.set(clienteVacio);
    this.erroresCliente.set({});
    this.cantidades.set(new Map());
    this.referencia.set('');
    this.fecha.set('');
    this.errorVenta.set('');
    this.errorConsulta.set('');
    void this.router.navigate([], { relativeTo: this.ruta, queryParams: { folio: null }, queryParamsHandling: 'merge', replaceUrl: true });
    this.cargar();
  }

  cambiarEmisionRetiro(enCurso: boolean): void {
    this.emitiendoRetiro.set(enCurso);
    this.procesando.emit(enCurso);
  }

  private validar(): Solicitud | null {
    if (this.bloqueado() || this.cargando() || this.errorCarga()) return null;
    const cliente = this.cliente();
    const rut = normalizarRut(cliente.rut);
    const limpio = {
      rut: rut ?? '', nombre: cliente.nombre.trim(), apellido: cliente.apellido.trim(),
      celular: cliente.celular, correo: cliente.correo.trim(),
    };
    const errores: Partial<Cliente> = {};
    if (!rut) errores.rut = 'Escribe un RUT válido y revisa el dígito verificador.';
    if (!nombreValido(limpio.nombre) || limpio.nombre.length > 120) errores.nombre = 'Escribe el nombre solo con letras.';
    if (!nombreValido(limpio.apellido) || limpio.apellido.length > 120) errores.apellido = 'Escribe el apellido solo con letras.';
    if (!/^[0-9]{9}$/.test(limpio.celular)) {
      errores.celular = 'El celular debe tener 9 dígitos, por ejemplo 912345678.';
    }
    if (!correoValido(limpio.correo) || limpio.correo.length > 254) {
      errores.correo = 'Revisa el correo, por ejemplo nombre@gmail.com.';
    }
    this.erroresCliente.set(errores);
    if (Object.keys(errores).length) return this.validacion('Revisa los datos del cliente.', '[aria-invalid="true"]');
    const total = this.total();
    const cantidadInvalida = this.filas().some((fila) => fila.milesimas === null);
    if (!Number.isSafeInteger(total) || total <= 0 || cantidadInvalida) {
      const campo = cantidadInvalida ? '.material [aria-invalid="true"]' : '.material input';
      return this.validacion('Indica cuántos metros cúbicos llevará el cliente.', campo);
    }
    const medio = this.medio();
    if (!medio || !this.medioDisponible()) return this.validacion('Selecciona un medio de pago disponible.');
    const lineas = this.filas().flatMap((fila) => fila.milesimas ? [{ material: fila.id, cantidad: fila.milesimas / 1000 }] : []);
    const datos = { ...limpio, lineas, total, medio, operacion: crypto.randomUUID() };
    if (medio === 'tarjeta') return datos;

    const cuenta = this.cuenta();
    const referencia = this.referencia().trim();
    const fecha = this.fecha();
    if (!cuenta) return this.validacion('Selecciona la cuenta que recibió la transferencia.', '[name="cuenta"]');
    if (!referencia || referencia.length > 100) return this.validacion('Escribe el número de operación de la transferencia.', '[name="referencia"]');
    if (!/^\d{4}-\d{2}-\d{2}$/.test(fecha)) return this.validacion('Indica la fecha del comprobante de transferencia.', '[name="fecha"]');
    return { ...datos, cuenta: cuenta.id, referencia, fecha };
  }

  private validacion(mensaje: string, campo?: string): null {
    this.errorVenta.set(mensaje);
    afterNextRender(() => {
      const control = campo && this.formulario()?.nativeElement.querySelector<HTMLElement>(campo);
      (control || this.alerta()?.nativeElement)?.focus();
    }, { injector: this.inyector });
    return null;
  }

  private enviar(datos: Solicitud): void {
    this.errorVenta.set('');
    this.guardando.set(true);
    this.procesando.emit(true);
    this.http.post<{ resultado: Venta }>(rutaVentas, datos).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => {
        this.guardando.set(false);
        this.mostrarSimulador.set(false);
        this.procesando.emit(false);
      }),
    ).subscribe({
      next: ({ resultado }) => {
        this.reintentoPendiente.set(null);
        this.consultandoFolio.set(resultado.folio);
        this.venta.set(resultado);
        this.enfocarResultado();
        void this.router.navigate([], {
          relativeTo: this.ruta, queryParams: { folio: resultado.folio }, queryParamsHandling: 'merge', replaceUrl: true,
        }).then(() => {
          const enlace = this.enlacePago();
          if (enlace) window.location.assign(enlace);
        }, () => {});
      },
      error: (error: unknown) => {
        const mensaje = mensajeError(error, 'No pudimos registrar la venta. Intenta de nuevo.');
        if (error instanceof HttpErrorResponse && (error.status === 0 || error.status >= 500)) {
          this.reintentoPendiente.set(datos);
          this.validacion('No pudimos confirmar si se registró la venta. Reintenta con los mismos datos para recuperarla.');
          return;
        }
        this.reintentoPendiente.set(null);
        if (error instanceof HttpErrorResponse && error.status === 409 && /total cambi|precio/i.test(mensaje)) {
          this.validacion('Hay un cambio de precio. Revisa el total actualizado antes de continuar.');
          this.cargar();
          return;
        }
        this.validacion(mensaje);
      },
    });
  }

  private enfocarResultado(): void {
    afterNextRender(() => this.resultadoTitulo()?.nativeElement.focus(), { injector: this.inyector });
  }
}
