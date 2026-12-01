import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, effect, ElementRef, inject, Injector, input, output, signal, untracked, viewChild } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { finalize, Subscription } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { estadosRetiroQr, FichaRetiroQr, patronTokenRetiro } from '../../core/retiro-qr';
import { IconoComponent } from '../../shared/icono.component';
import { ComprobanteCompraComponent } from '../flujo/comprobante-compra.component';
import { RegistrarEntregaComponent } from './registrar-entrega.component';

@Component({
  selector: 'app-ficha-retiro',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, FormsModule, RouterLink, IconoComponent, ComprobanteCompraComponent, RegistrarEntregaComponent],
  templateUrl: './ficha-retiro.component.html',
  styleUrl: './ficha-retiro.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FichaRetiroComponent {
  private readonly http = inject(HttpClient);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private readonly ruta = inject(ActivatedRoute);
  private readonly rutaToken = this.ruta.parent ?? this.ruta;
  private readonly parametros = toSignal(this.rutaToken.paramMap, { initialValue: this.rutaToken.snapshot.paramMap });
  private readonly api = '/api/flujo/retiro-qr/';
  private peticion?: Subscription;
  private enfocarImpresion = false;
  private readonly botonImprimir = viewChild<ElementRef<HTMLButtonElement>>('botonImprimir');

  readonly estados = estadosRetiroQr;
  readonly tokenVenta = input<string>();
  readonly emitiendo = output<boolean>();
  readonly enVenta = computed(() => !this.parametros().has('token') && Boolean(this.tokenVenta()));
  readonly token = computed(() => this.parametros().get('token') ?? this.tokenVenta() ?? '');
  readonly ficha = signal<FichaRetiroQr | null>(null);
  readonly cargando = signal(false);
  readonly guardando = signal(false);
  readonly guardandoEntrega = signal(false);
  readonly cerrandoSesion = signal(false);
  readonly errorCarga = signal('');
  readonly errorEmision = signal('');
  readonly aviso = signal('');
  readonly qrCargado = signal(false);
  readonly errorQr = signal(false);
  readonly registrarEntrega = signal(false);
  readonly planta = signal<number | null>(null);
  readonly fechaRetiro = signal('');
  readonly fechaRetiroValida = computed(() => {
    const fecha = this.fechaRetiro();
    const minima = this.ficha()?.fechaMinimaRetiro;
    return /^\d{4}-\d{2}-\d{2}$/.test(fecha) && (!minima || fecha >= minima);
  });
  readonly rut = signal('');
  readonly identidadVerificada = signal(false);
  readonly qr = computed(() => this.api + encodeURIComponent(this.token()) + '/imagen');
  readonly esCliente = this.auth.esCliente;

  private readonly roles = computed(() => this.auth.sesion()?.roles ?? []);
  readonly puedeImprimir = computed(() => {
    const ficha = this.ficha();
    return !!ficha?.comprobante && (ficha.estado === 'autorizado' || ficha.estado === 'cerrado')
      && this.roles().some((rol) => rol === 'mop' || rol === 'administrador');
  });
  readonly destinoVolver = computed(() => {
    const roles = this.roles();
    if (roles.includes('mop') || roles.includes('administrador')) return '/mop';
    if (roles.includes('operador_chancadora')) return '/chancadora';
    if (roles.includes('tesoreria')) return '/tesoreria';
    return roles.includes('cliente') ? '/portal/cuenta' : '/acceso';
  });
  readonly seccionVolver = computed(() => ({ seccion: this.esCliente() ? 'mis-compras' : 'comprobantes-retiro' }));

  constructor() {
    effect(() => {
      const token = this.token();
      untracked(() => this.cargar(token));
    });
  }

  cargar(token = this.token()): void {
    this.peticion?.unsubscribe();
    this.ficha.set(null);
    this.errorCarga.set('');
    this.errorEmision.set('');
    this.aviso.set('');
    this.enfocarImpresion = false;
    this.qrCargado.set(false);
    this.errorQr.set(false);
    this.registrarEntrega.set(false);
    this.rut.set('');
    this.fechaRetiro.set('');
    this.identidadVerificada.set(false);
    if (!patronTokenRetiro.test(token)) {
      this.errorCarga.set('El enlace del QR está incompleto. Escanea el código nuevamente.');
      return;
    }
    this.cargando.set(true);
    this.peticion = this.http.get<FichaRetiroQr>(this.api + token).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (ficha) => {
        this.ficha.set(ficha);
        this.planta.set(ficha.plantas?.length === 1 ? ficha.plantas[0].id : null);
      },
      error: (err) => this.errorCarga.set(mensajeError(err, 'No pudimos abrir la ficha del retiro.')),
    });
  }

  confirmarEntrega(ficha: FichaRetiroQr): void {
    if (ficha.token !== this.token()) return;
    this.ficha.set(ficha);
    this.registrarEntrega.set(false);
    this.aviso.set(ficha.estado === 'cerrado' ? 'Entrega registrada. El retiro quedó completado.' : 'Entrega registrada. La ficha muestra el saldo pendiente.');
  }

  cambiarRegistroEntrega(procesando: boolean): void {
    this.guardandoEntrega.set(procesando);
    this.emitiendo.emit(procesando);
  }

  emitir(): void {
    const token = this.token();
    const planta = this.planta();
    const fechaRetiro = this.fechaRetiro();
    const rut = this.rut().trim();
    if (!this.ficha()?.puedeEmitir || this.guardando() || !this.identidadVerificada() || !planta || !rut || !this.fechaRetiroValida()) return;
    this.errorEmision.set('');
    this.guardando.set(true);
    this.emitiendo.emit(true);
    this.http.post<FichaRetiroQr>(this.api + token + '/emitir', { planta, rut, fechaRetiro, identidadVerificada: true }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => {
        this.guardando.set(false);
        this.emitiendo.emit(false);
      }),
    ).subscribe({
      next: (ficha) => {
        if (token !== this.token()) return;
        this.enfocarImpresion = true;
        this.ficha.set(ficha);
        this.aviso.set('Comprobante emitido. Imprímelo, aplica el timbre seco en relieve y entrega el papel al cliente.');
      },
      error: (err) => {
        if (token === this.token()) this.errorEmision.set(mensajeError(err, 'No se pudo emitir el comprobante.'));
      },
    });
  }

  imprimir(): void {
    if (this.puedeImprimir() && this.qrCargado()) window.print();
  }

  qrListo(): void {
    this.qrCargado.set(true);
    if (this.enfocarImpresion) {
      this.enfocarImpresion = false;
      afterNextRender(() => this.botonImprimir()?.nativeElement.focus(), { injector: this.inyector });
    }
  }

  cambiarCuenta(): void {
    if (this.cerrandoSesion()) return;
    this.cerrandoSesion.set(true);
    this.auth.salir().pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cerrandoSesion.set(false))).subscribe(() => {
      if (this.auth.sesion()?.autenticado) {
        this.errorCarga.set('No pudimos cerrar la sesión. Revisa la conexión e inténtalo otra vez.');
        return;
      }
      const token = this.token();
      const queryParams = patronTokenRetiro.test(token) ? { retorno: '/retiro/' + token } : undefined;
      void this.router.navigate(['/acceso'], { queryParams, replaceUrl: true });
    });
  }
}
