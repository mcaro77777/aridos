import { CurrencyPipe, DatePipe, DecimalPipe, DOCUMENT } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

type EstadoCompra = 'pendiente' | 'en_revision' | 'rechazado' | 'anulada' | 'pendiente_validacion'
  | 'autorizado' | 'parcial' | 'cerrado' | 'revocado' | 'pago_no_vigente';

interface CompraAtencion {
  ordenId: number;
  folio: string;
  cliente: string;
  fecha: string;
  total: number;
  estado: EstadoCompra;
  simulado: boolean;
  comprobante?: string;
  planta?: string;
  pendienteM3?: number;
}

interface MaterialCompra {
  material: string;
  cantidadM3: number;
  entregadoM3: number;
  pendienteM3: number;
}

type DetalleCompra = CompraAtencion & { materiales: MaterialCompra[] };
type RespuestaCompras = { filas: CompraAtencion[]; hayMas: boolean; disponible: boolean };

interface Orientacion {
  nombre: string;
  tono: 'primario' | 'exito' | 'advertencia' | 'peligro';
  paso: string;
  explicacion?: string;
}

const estados: Record<EstadoCompra, Orientacion> = {
  pendiente: { nombre: 'Pago pendiente', tono: 'advertencia', paso: 'Completar el pago en Mis compras.' },
  en_revision: { nombre: 'Pago en revisión', tono: 'advertencia', paso: 'Esperar la confirmación del pago.', explicacion: 'El cliente puede consultar el estado en Mis compras. Cuando el pago esté confirmado podrá mostrar el QR en el MOP.' },
  rechazado: { nombre: 'Pago rechazado', tono: 'peligro', paso: 'Consultar las opciones de pago en Mis compras.' },
  anulada: { nombre: 'Compra anulada', tono: 'peligro', paso: 'Hacer una compra nueva en el portal si aún necesita material.' },
  pendiente_validacion: { nombre: 'Pago confirmado', tono: 'primario', paso: 'Ir al MOP con su cédula y el QR.', explicacion: 'El cliente encontrará el QR en su correo o en Mis compras. El MOP verifica la identidad y entrega el comprobante timbrado.' },
  autorizado: { nombre: 'Listo para retirar', tono: 'exito', paso: 'Ir a la chancadora con su cédula y el comprobante timbrado.' },
  parcial: { nombre: 'Retiro parcial', tono: 'advertencia', paso: 'Retirar el saldo en la chancadora.', explicacion: 'El cliente lleva su cédula y el comprobante timbrado del MOP.' },
  cerrado: { nombre: 'Retiro completo', tono: 'exito', paso: 'La chancadora ya entregó todo el material.' },
  revocado: { nombre: 'Retiro cancelado', tono: 'peligro', paso: 'Consultar en el MOP antes de ir a la chancadora.' },
  pago_no_vigente: { nombre: 'Pago no vigente', tono: 'peligro', paso: 'Revisar la situación con Tesorería antes del retiro.' },
};

@Component({
  selector: 'app-atencion-compras',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, FormsModule, EstadoVacioComponent, IconoComponent],
  templateUrl: './atencion-compras.component.html',
  styleUrl: './atencion-compras.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AtencionComprasComponent {
  readonly compraDirectaHabilitada = input(false);
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private peticionCompras?: Subscription;
  private peticionDetalle?: Subscription;

  readonly busqueda = signal('');
  readonly termino = signal('');
  readonly resultados = signal<RespuestaCompras | null>(null);
  readonly buscando = signal(false);
  readonly error = signal('');
  readonly compraAbierta = signal<number | null>(null);
  readonly detalle = signal<DetalleCompra | null>(null);
  readonly errorDetalle = signal('');
  readonly enlacePortal = new URL('portal', inject(DOCUMENT).baseURI).href;
  readonly avisoEnlace = signal('');
  readonly mostrarEnlace = signal(false);

  constructor() {
    this.buscar('');
  }

  buscar(termino: string): void {
    this.peticionCompras?.unsubscribe();
    this.cerrarDetalle();
    const texto = termino.trim();
    this.termino.set(texto);
    this.resultados.set(null);
    this.error.set('');
    this.buscando.set(true);
    this.peticionCompras = this.http.get<RespuestaCompras>('/api/atencion/compras', { params: texto ? { buscar: texto } : {} })
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: (datos) => {
          this.resultados.set(datos);
          this.buscando.set(false);
        },
        error: (error: unknown) => {
          this.error.set(mensajeError(error, 'No se pudieron consultar las compras.'));
          this.buscando.set(false);
        },
      });
  }

  limpiar(campo: HTMLInputElement): void {
    this.busqueda.set('');
    this.buscar('');
    campo.focus();
  }

  async copiarEnlace(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.enlacePortal);
      this.avisoEnlace.set('Enlace copiado.');
    } catch {
      this.mostrarEnlace.set(true);
      this.avisoEnlace.set('Selecciona y copia el enlace.');
    }
  }

  alternarDetalle(ordenId: number): void {
    if (this.compraAbierta() === ordenId) {
      this.cerrarDetalle();
      return;
    }
    this.abrirDetalle(ordenId);
  }

  abrirDetalle(ordenId: number): void {
    this.cerrarDetalle();
    this.compraAbierta.set(ordenId);
    this.peticionDetalle = this.http.get<DetalleCompra>(`/api/atencion/compras/${ordenId}`)
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: (detalle) => {
          this.detalle.set(detalle);
          const { materiales, ...compraActualizada } = detalle;
          this.resultados.update((resultado) => resultado && {
            ...resultado,
            filas: resultado.filas.map((compra) => compra.ordenId === ordenId ? compraActualizada : compra),
          });
        },
        error: (error: unknown) => this.errorDetalle.set(mensajeError(error, 'No se pudo abrir el detalle.')),
      });
  }

  orientacion(estado: EstadoCompra): Orientacion {
    if (!this.compraDirectaHabilitada()) {
      if (estado === 'pendiente' || estado === 'rechazado') return { ...estados[estado], paso: 'Consulta con Tesorería el estado de esta compra anterior.' };
      if (estado === 'anulada') return { ...estados.anulada, paso: 'Para solicitar áridos, acude a la oficina del MOP.' };
    }
    return estados[estado] ?? { nombre: 'Estado por revisar', tono: 'advertencia', paso: 'Confirma el estado de la compra antes de indicar un retiro.' };
  }

  tieneRetiro(estado: EstadoCompra): boolean {
    return estado === 'autorizado' || estado === 'parcial' || estado === 'cerrado';
  }

  private cerrarDetalle(): void {
    this.peticionDetalle?.unsubscribe();
    this.compraAbierta.set(null);
    this.detalle.set(null);
    this.errorDetalle.set('');
  }
}
