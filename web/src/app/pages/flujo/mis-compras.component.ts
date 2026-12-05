import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, effect, inject, input, signal, untracked } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { finalize, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { ComprobanteCompraComponent } from './comprobante-compra.component';
import { pagoFlowValido } from './compra-directa.component';
import { MisTramitesComponent } from './mis-tramites.component';

type EstadoCompra = 'pendiente' | 'en_revision' | 'rechazado' | 'pendiente_validacion' | 'autorizado' | 'parcial' | 'cerrado' | 'revocado' | 'pago_no_vigente' | 'anterior' | 'anulada';

type CompraCliente = {
  ordenId: number | null;
  folio: string;
  total: number | null;
  estado: EstadoCompra;
  fecha: string;
  token?: string;
  simulado: boolean;
  comprobante?: string;
  planta?: string;
  pendienteM3?: number;
  puedePagar: boolean;
};

const estados: Record<EstadoCompra, { nombre: string; indicacion: string }> = {
  pendiente: { nombre: 'Pago pendiente', indicacion: 'Puedes volver a revisar el estado del pago desde aquí.' },
  en_revision: { nombre: 'Estamos confirmando tu pago', indicacion: 'Si ya pagaste, espera la confirmación para recibir tu comprobante.' },
  rechazado: { nombre: 'Pago rechazado', indicacion: 'Si necesitas revisar el pago, consulta en Atención municipal.' },
  pendiente_validacion: { nombre: 'Compra pagada', indicacion: 'Ve al MOP con tu cédula y muestra el QR para que te entreguen el comprobante timbrado.' },
  autorizado: { nombre: 'Listo para retirar', indicacion: 'Lleva el comprobante timbrado y tu cédula a la planta.' },
  parcial: { nombre: 'Retiro parcial', indicacion: 'Lleva el comprobante timbrado y tu cédula para retirar el saldo.' },
  cerrado: { nombre: 'Retiro completado', indicacion: 'Ya retiraste todo el material de esta compra.' },
  revocado: { nombre: 'Retiro cancelado', indicacion: 'Consulta en el MOP antes de ir a la planta.' },
  pago_no_vigente: { nombre: 'Pago en revisión', indicacion: 'Consulta en el MOP antes de ir a la planta.' },
  anterior: { nombre: 'Compra anterior', indicacion: 'Si necesitas más información, consulta en Atención municipal.' },
  anulada: { nombre: 'Compra anulada', indicacion: 'Si necesitas más información, consulta en Atención municipal.' },
};

@Component({
  selector: 'app-mis-compras',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, RouterLink, EstadoVacioComponent, ComprobanteCompraComponent, MisTramitesComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './mis-compras.component.html',
  styleUrl: './mis-compras.component.scss',
})
export class MisComprasComponent {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private peticion?: Subscription;
  private reloj?: ReturnType<typeof setTimeout>;
  private pagina = 1;
  private folioAbierto = '';
  readonly folio = input<string>('');
  readonly compraDirectaHabilitada = input(false);
  readonly compras = signal<CompraCliente[]>([]);
  readonly compraAbierta = signal<string | null>(null);
  readonly cargando = signal(false);
  readonly siguiente = signal(false);
  readonly continuando = signal<number | null>(null);
  readonly error = signal('');

  constructor() {
    this.destruccion.onDestroy(() => clearTimeout(this.reloj));
    effect(() => {
      const folio = this.folio();
      untracked(() => this.cargar(1, folio ? 4 : 0));
    });
  }

  cargar(pagina = 1, consultasRestantes = 0, folio = this.folio()): void {
    clearTimeout(this.reloj);
    this.peticion?.unsubscribe();
    this.cargando.set(true);
    this.error.set('');
    this.peticion = this.http.get<{ filas: CompraCliente[]; siguiente: boolean }>('/api/portal/flujo/mis-compras', { params: { pagina: String(pagina) } })
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
        next: ({ filas, siguiente }) => {
          this.pagina = pagina;
          this.compras.update((actuales) => pagina === 1 ? filas : [...actuales, ...filas]);
          this.siguiente.set(siguiente === true);
          const reciente = filas.find((compra) => compra.folio === folio);
          if (reciente?.token && folio === this.folio() && folio !== this.folioAbierto) {
            this.folioAbierto = folio;
            this.compraAbierta.set(this.clave(reciente));
          }
          if (consultasRestantes > 0 && (!reciente || reciente.estado === 'pendiente' || reciente.estado === 'en_revision')) {
            this.reloj = setTimeout(() => this.cargar(1, consultasRestantes - 1, folio), 3500);
          }
        },
        error: (err) => this.error.set(mensajeError(err, 'No pudimos revisar tus compras. Inténtalo de nuevo.')),
      });
  }

  cargarAnteriores(): void {
    if (this.siguiente() && !this.cargando()) this.cargar(this.pagina + 1);
  }

  clave(compra: CompraCliente): string {
    return compra.ordenId !== null ? String(compra.ordenId) : compra.folio + '-' + compra.fecha;
  }

  estado(compra: CompraCliente): { nombre: string; indicacion: string } {
    return estados[compra.estado] ?? { nombre: 'Compra registrada', indicacion: '' };
  }

  alternarComprobante(compra: CompraCliente): void {
    const clave = this.clave(compra);
    this.compraAbierta.update((actual) => actual === clave ? null : clave);
  }

  continuarPago(compra: CompraCliente): void {
    if (!compra.puedePagar || !compra.ordenId || this.continuando() !== null) return;
    this.error.set('');
    this.continuando.set(compra.ordenId);
    this.http.post<{ url?: string }>(`/api/portal/flujo/flow/${compra.ordenId}`, {})
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.continuando.set(null))).subscribe({
        next: ({ url }) => {
          const enlace = url ? pagoFlowValido(url) : null;
          if (enlace) window.location.assign(enlace);
          else this.cargar(1, 4, compra.folio);
        },
        error: (err) => this.error.set(mensajeError(err, 'No pudimos abrir el pago. Revisa el estado de tu compra.')),
      });
  }
}
