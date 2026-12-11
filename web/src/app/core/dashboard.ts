/** Indicadores del dashboard del MOP. El servidor entrega solo totales, sin datos de vecinos. */
export type UnidadDashboard = 'porcentaje' | 'dias' | 'm3' | 'clp' | 'cantidad';
export type TonoDashboard = '' | 'bien' | 'alerta' | 'problema';

export interface DetalleDashboard {
  etiqueta: string;
  valor: number | null;
  unidad: UnidadDashboard;
  tono?: TonoDashboard;
  nota?: string;
}

export interface IndicadorDashboard {
  clave: string;
  titulo: string;
  listo: boolean;
  valor: number | null;
  unidad: UnidadDashboard;
  anterior: number | null;
  periodoAnterior?: string;
  periodo: string;
  texto: string;
  tono?: TonoDashboard;
  calculo: string;
  falta?: string;
  detalle: DetalleDashboard[];
  grafico?: GraficoDashboard;
}

/** Cómo se dibuja el cuadro: anillo (porcentaje), pasos (tramos entre hitos), barras, columnas (por mes) o apilada (partes de un total). */
export type TipoGrafico = 'anillo' | 'pasos' | 'barras' | 'columnas' | 'apilada';

export interface GraficoDashboard {
  tipo: TipoGrafico;
  hitos?: string[];
  maximo?: number;
  partes: DetalleDashboard[];
}

export interface DashboardMOP {
  generadoEn: string;
  mes: string;
  mesAnterior: string;
  anio: string;
  segundosRotacion: number;
  indicadores: IndicadorDashboard[];
}

export interface LaminaDashboard {
  titulo: string;
  claves: string[];
}

/**
 * Dos láminas. Los cuadros que esperan datos cargados a mano no ocupan espacio en la lámina:
 * en el menú se juntan en una franja aparte y en el televisor no se muestran.
 */
export const laminasDashboard: readonly LaminaDashboard[] = [
  { titulo: 'La gente y sus trámites', claves: ['demanda', 'tramite', 'personas', 'memos', 'pagado-sin-retirar', 'plata'] },
  { titulo: 'Material y costos', claves: ['continuidad', 'costo-tarifa', 'repuestos', 'presupuesto', 'recursos'] },
];

/** Cada cuánto se vuelve a pedir el dashboard al servidor. */
export const recargaDashboardMs = 5 * 60 * 1000;

const enteros = new Intl.NumberFormat('es-CL', { maximumFractionDigits: 0 });
const unDecimal = new Intl.NumberFormat('es-CL', { maximumFractionDigits: 1 });

/** Cifra con su unidad, como se lee en la pantalla: «75%», «12 días», «$1.250.000», «4,5 m³». */
export function formatoDashboard(valor: number | null, unidad: UnidadDashboard): string {
  if (valor === null || !Number.isFinite(valor)) return '—';
  switch (unidad) {
    case 'porcentaje': return `${unDecimal.format(valor)}%`;
    case 'dias': return valor < 1 ? 'menos de 1 día' : valor === 1 ? '1 día' : `${unDecimal.format(valor)} días`;
    case 'm3': return `${unDecimal.format(valor)} m³`;
    case 'clp': return `${valor < 0 ? '−' : ''}$${enteros.format(Math.abs(valor))}`;
    default: return enteros.format(valor);
  }
}

/** Cifra grande partida en número y unidad, para que la unidad se vea más chica. */
export function partesCifra(valor: number | null, unidad: UnidadDashboard): { numero: string; unidad: string } {
  if (valor === null || !Number.isFinite(valor)) return { numero: '—', unidad: '' };
  switch (unidad) {
    case 'porcentaje': return { numero: unDecimal.format(valor), unidad: '%' };
    case 'dias':
      if (valor < 1) return { numero: '<1', unidad: 'día' };
      if (valor >= 1000) return { numero: '999+', unidad: 'días' };
      return { numero: unDecimal.format(valor), unidad: valor === 1 ? 'día' : 'días' };
    case 'm3': return { numero: unDecimal.format(valor), unidad: 'm³' };
    case 'clp': return { numero: compactoPesos(valor), unidad: '' };
    default: return { numero: enteros.format(valor), unidad: '' };
  }
}

/** Montos grandes en millones para que quepan en el cuadro: $12,4 M. */
export function compactoPesos(valor: number): string {
  const signo = valor < 0 ? '−' : '';
  const absoluto = Math.abs(valor);
  if (absoluto >= 1_000_000) return `${signo}$${unDecimal.format(absoluto / 1_000_000)} M`;
  return `${signo}$${enteros.format(absoluto)}`;
}

/** Comparación con el mes anterior: flecha y texto corto. */
export function tendenciaDashboard(ind: IndicadorDashboard): { flecha: string; texto: string } | null {
  if (ind.valor === null || ind.anterior === null) return null;
  const diferencia = ind.valor - ind.anterior;
  const igual = Math.abs(diferencia) < 1e-9;
  const flecha = igual ? '→' : diferencia > 0 ? '↑' : '↓';
  const mes = ind.periodoAnterior || 'el mes anterior';
  const texto = igual ? `Igual que en ${mes}` : `${diferencia > 0 ? 'Más' : 'Menos'} que en ${mes} (${formatoDashboard(ind.anterior, ind.unidad)})`;
  return { flecha, texto };
}

/** Hora corta de Rapa Nui para «actualizado a las 10:42». */
export function horaRapaNui(fecha: Date | string): string {
  return new Date(fecha).toLocaleTimeString('es-CL', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: 'Pacific/Easter' });
}
