import { CurrencyPipe, DatePipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input, output, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

export type FilaPagoTesoreria = Record<string, string | number | boolean | null>;
export type SegmentoPagoTesoreria = 'todos' | 'revision' | 'confirmados' | 'simulados';
export type FiltroPagoTesoreria = { buscar: string; segmento: SegmentoPagoTesoreria; desde?: string; hasta?: string };

const segmentos = [
  { clave: 'todos', titulo: 'Todos' },
  { clave: 'revision', titulo: 'Por revisar' },
  { clave: 'confirmados', titulo: 'Confirmados reales' },
  { clave: 'simulados', titulo: 'Simulados' },
] as const;

const estados: Record<string, { titulo: string; tono: string }> = {
  pendiente: { titulo: 'Pendiente', tono: 'advertencia' },
  en_revision: { titulo: 'En revisión', tono: 'advertencia' },
  confirmado: { titulo: 'Confirmado', tono: 'exito' },
  rechazado: { titulo: 'Rechazado', tono: 'peligro' },
  anulado: { titulo: 'Anulado', tono: 'peligro' },
};

const canales: Record<string, string> = {
  banco: 'Banco',
  flow: 'Flow',
  caja_municipal: 'Caja municipal',
};

const titulosVacios: Record<SegmentoPagoTesoreria, string> = {
  todos: 'Todavía no hay pagos registrados',
  revision: 'No hay pagos por revisar',
  confirmados: 'No hay pagos reales confirmados',
  simulados: 'No hay pagos simulados',
};

@Component({
  selector: 'app-tesoreria-pagos',
  imports: [FormsModule, CurrencyPipe, DatePipe, EstadoVacioComponent, IconoComponent],
  templateUrl: './tesoreria-pagos.component.html',
  styleUrl: './tesoreria-pagos.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TesoreriaPagosComponent {
  readonly filas = input.required<FilaPagoTesoreria[]>();
  readonly cargando = input.required<boolean>();
  readonly guardando = input(false);
  readonly error = input.required<string>();
  readonly csv = input.required<string>();
  readonly filtrar = output<FiltroPagoTesoreria>();
  readonly abrirDetalle = output<{ fila: FilaPagoTesoreria; origen: HTMLElement }>();
  readonly actualizar = output<void>();

  readonly segmentos = segmentos;
  readonly busqueda = signal('');
  readonly termino = signal('');
  readonly segmento = signal<SegmentoPagoTesoreria>('todos');
  readonly desde = signal('');
  readonly hasta = signal('');
  readonly controlesBloqueados = computed(() => this.cargando() || this.guardando());
  private readonly periodoAplicado = signal({ desde: '', hasta: '' });
  readonly fechaFiltrada = computed(() => !!(this.periodoAplicado().desde || this.periodoAplicado().hasta));
  readonly fechaInvalida = computed(() => !!this.desde() && !!this.hasta() && this.desde() > this.hasta());

  aplicar(segmento = this.segmento()): void {
    if (this.controlesBloqueados()) return;
    const buscar = this.busqueda().trim();
    this.segmento.set(segmento);
    this.termino.set(buscar);
    this.filtrar.emit({ buscar, segmento, ...this.periodoAplicado() });
  }

  limpiar(campo: HTMLInputElement): void {
    this.busqueda.set('');
    this.aplicar();
    campo.focus();
  }

  aplicarFechas(): void {
    if (this.controlesBloqueados() || this.fechaInvalida()) return;
    this.periodoAplicado.set({ desde: this.desde(), hasta: this.hasta() });
    this.aplicar();
  }

  quitarFechas(): void {
    this.desde.set('');
    this.hasta.set('');
    this.aplicarFechas();
  }

  estado(fila: FilaPagoTesoreria): { titulo: string; tono: string } {
    return estados[String(fila['estado'])] ?? { titulo: 'Estado por revisar', tono: 'advertencia' };
  }

  canal(fila: FilaPagoTesoreria): string {
    return canales[String(fila['canal'])] ?? 'Canal sin informar';
  }

  indicacion(fila: FilaPagoTesoreria): string {
    if (fila['estado'] === 'en_revision') {
      return fila['canal'] === 'banco'
        ? 'Revisa el comprobante y coteja el depósito en la cartola.'
        : 'Revisa el estado en el medio de pago.';
    }
    return fila['estado'] === 'pendiente' ? 'En espera de confirmación del medio de pago.' : '';
  }

  monto(fila: FilaPagoTesoreria): number | null {
    const valor = fila['monto_clp'];
    if (typeof valor !== 'number' && typeof valor !== 'string') return null;
    const numero = Number(valor);
    return Number.isFinite(numero) ? numero : null;
  }

  fecha(valor: FilaPagoTesoreria[string]): string | null {
    return typeof valor === 'string' && /^\d{4}-\d{2}-\d{2}/.test(valor) ? valor : null;
  }

  tituloVacio(): string {
    if (this.termino()) return 'No encontramos pagos con esos datos';
    return this.fechaFiltrada() ? 'No hay pagos en ese período' : titulosVacios[this.segmento()];
  }

  detalleVacio(): string {
    if (this.termino()) return 'Revisa el folio, el nombre o la referencia e intenta otra vez.';
    if (this.fechaFiltrada()) return 'Cambia las fechas o quita el filtro.';
    return this.segmento() === 'todos'
      ? 'Los pagos de las compras aparecerán aquí conforme se registren.'
      : 'Selecciona Todos para consultar los demás pagos.';
  }
}
