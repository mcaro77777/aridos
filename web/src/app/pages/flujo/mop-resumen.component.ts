import { formatCurrency, formatNumber } from '@angular/common';
import { ChangeDetectionStrategy, Component, LOCALE_ID, computed, inject, input } from '@angular/core';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

type FilaPeriodo = Record<string, string | number | boolean | null>;

const indicadores = [
  { campo: 'compras_pagadas', etiqueta: 'Compras pagadas', icono: 'solicitudes', formato: 'entero' },
  { campo: 'pagado_clp', etiqueta: 'Recaudado', icono: 'cheque', formato: 'clp' },
  { campo: 'conciliado_clp', etiqueta: 'Abonos conciliados', icono: 'cheque', formato: 'clp' },
  { campo: 'viajes', etiqueta: 'Despachos realizados', icono: 'camion', formato: 'entero' },
  { campo: 'despachado_m3', etiqueta: 'Material despachado', icono: 'catalogos', formato: 'volumen' },
] as const;

@Component({
  selector: 'app-mop-resumen',
  imports: [EstadoVacioComponent, IconoComponent],
  templateUrl: './mop-resumen.component.html',
  styleUrl: './mop-resumen.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MopResumenComponent {
  readonly filas = input.required<FilaPeriodo[]>();
  readonly cargando = input.required<boolean>();
  readonly error = input.required<string>();
  private readonly locale = inject(LOCALE_ID);

  readonly resumen = computed(() => {
    const actual = this.filas().find((fila) => fila['periodo'] === 'Seleccionado');
    const anterior = this.filas().find((fila) => fila['periodo'] === 'Anterior');
    if (!actual || !anterior) return null;

    return {
      fechasActual: this.rango(actual),
      fechasAnterior: this.rango(anterior),
      indicadores: indicadores.map((indicador) => ({
        ...indicador,
        actual: this.formatear(actual[indicador.campo], indicador.formato),
        anterior: this.formatear(anterior[indicador.campo], indicador.formato),
      })),
      simuladasActual: this.numero(actual['compras_simuladas']),
      simuladasAnterior: this.numero(anterior['compras_simuladas']),
    };
  });

  private numero(valor: FilaPeriodo[string] | undefined): number | null {
    if (typeof valor !== 'number' && (typeof valor !== 'string' || !valor.trim())) return null;
    const numero = Number(valor);
    return Number.isFinite(numero) ? numero : null;
  }

  private formatear(valor: FilaPeriodo[string] | undefined, formato: typeof indicadores[number]['formato']): string {
    const numero = this.numero(valor);
    if (numero === null) return '—';
    if (formato === 'clp') return formatCurrency(numero, this.locale, '$', 'CLP', '1.0-0');
    if (formato === 'volumen') return formatNumber(numero, this.locale, '1.0-3') + ' m³';
    return formatNumber(numero, this.locale, '1.0-0');
  }

  private rango(fila: FilaPeriodo): string {
    const inicio = this.fecha(fila['inicio']);
    const fin = this.fecha(fila['fin']);
    if (!inicio || !fin) return 'Fechas no disponibles';
    return inicio === fin ? inicio : `${inicio} al ${fin}`;
  }

  private fecha(valor: FilaPeriodo[string]): string {
    // Los períodos son fechas civiles. Se conservan sin aplicar un huso horario.
    return typeof valor === 'string' && /^\d{4}-\d{2}-\d{2}/.test(valor)
      ? valor.slice(0, 10).split('-').reverse().join('/')
      : '';
  }
}
