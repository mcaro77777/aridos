import { CurrencyPipe, DatePipe, DecimalPipe, NgTemplateOutlet } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, effect, ElementRef, inject, Injector, input, output, signal, untracked, viewChild } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { finalize, Subscription } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { estadoRetiroEnPalabras, estadosRetiroQr, FichaRetiroQr, mismoRut, patronTokenRetiro } from '../../core/retiro-qr';
import { PasosTramiteComponent } from '../../shared/pasos-tramite.component';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';
import { AyudaComponent } from '../../shared/ayuda.component';
import { QueLlevarComponent } from '../../shared/que-llevar.component';
import { camionadas } from '../../core/materiales';
import { ComprobanteCompraComponent } from '../flujo/comprobante-compra.component';

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-ficha-retiro',
  imports: [FormatoDirective, CurrencyPipe, DatePipe, DecimalPipe, NgTemplateOutlet, FormsModule, RouterLink, IconoComponent, ComprobanteCompraComponent, PasosTramiteComponent, MaterialComponent, AyudaComponent, QueLlevarComponent],
  templateUrl: './ficha-retiro.component.html',
  styleUrl: './ficha-retiro.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FichaRetiroComponent {
  camion(m3: number): string { return camionadas(m3); }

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
  readonly cerrandoSesion = signal(false);
  readonly errorCarga = signal('');
  readonly errorEmision = signal('');
  readonly aviso = signal('');
  readonly qrCargado = signal(false);
  readonly errorQr = signal(false);
  readonly planta = signal<number | null>(null);
  readonly fechaRetiro = signal('');
  readonly fechaRetiroValida = computed(() => {
    const fecha = this.fechaRetiro();
    const minima = this.ficha()?.fechaMinimaRetiro;
    return /^\d{4}-\d{2}-\d{2}$/.test(fecha) && (!minima || fecha >= minima);
  });
  readonly rut = signal('');
  /** El MOP digita el RUT leído en la cédula; la pantalla indica si coincide con el trámite. */
  readonly rutCoincide = computed(() => {
    const ficha = this.ficha();
    return !!ficha && mismoRut(this.rut(), ficha.rut);
  });
  readonly estadoEnPalabras = computed(() => {
    const ficha = this.ficha();
    return ficha ? estadoRetiroEnPalabras(ficha) : '';
  });
  /** Equivalencia con las etapas del trámite municipal, para la línea de 5 pasos. */
  readonly etapaTramite = computed(() => {
    const ficha = this.ficha();
    if (!ficha) return '';
    if (ficha.estado === 'pendiente_validacion') return 'pendiente_visacion';
    if (ficha.estado === 'cerrado') return 'entregado';
    if (ficha.estado === 'autorizado') return ficha.materiales.some((m) => m.entregadoM3 > 0) ? 'parcial' : 'autorizado';
    return '';
  });
  readonly identidadVerificada = signal(false);
  readonly qr = computed(() => this.api + encodeURIComponent(this.token()) + '/imagen');
  readonly esCliente = this.auth.esCliente;

  private readonly roles = computed(() => this.auth.sesion()?.roles ?? []);
  readonly vistaMop = computed(() => this.enVenta() || this.roles().some((rol) => rol === 'mop' || rol === 'administrador'));
  readonly compradoM3 = computed(() => this.ficha()?.materiales.reduce((suma, material) => suma + material.cantidadM3, 0) ?? 0);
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
  readonly seccionVolver = computed(() => {
    const ficha = this.ficha();
    if (this.destinoVolver() === '/mop' && ficha?.giroMunicipal) return { seccion: 'tramites', folio: ficha.folio };
    return { seccion: this.esCliente() ? 'mis-compras' : 'comprobantes-retiro' };
  });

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
        if (ficha.puedeEmitir) {
          // El RUT se digita desde la cédula para que el cotejo sea real.
          this.rut.set('');
          this.fechaRetiro.set(ficha.fechaMinimaRetiro ?? '');
        }
        this.planta.set(ficha.plantas?.length === 1 ? ficha.plantas[0].id : null);
      },
      error: (err) => this.errorCarga.set(mensajeError(err, 'No pudimos abrir la ficha del retiro.')),
    });
  }

  cambiarRut(valor: string): void {
    this.rut.set(valor);
    this.identidadVerificada.set(false);
  }

  emitir(): void {
    const token = this.token();
    const planta = this.planta();
    const fechaRetiro = this.fechaRetiro();
    const rut = this.rut().trim();
    if (!this.ficha()?.puedeEmitir || this.guardando() || !this.identidadVerificada() || !planta || !rut || !this.rutCoincide() || !this.fechaRetiroValida()) return;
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
        this.aviso.set('Comprobante emitido. Ya puedes imprimirlo.');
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
