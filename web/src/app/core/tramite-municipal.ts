import { ClaveTexto, Idioma, texto } from './idioma';

export const nombresEstadoTramite = {
  memo_emitido: 'Memo emitido · espera el CIM',
  memo_vencido: 'Memo vencido sin CIM',
  pendiente_giro: 'Pendiente de giro',
  pendiente_pago: 'Pendiente de pago en Caja',
  pendiente_visacion: 'Pagado · falta pasar por el MOP',
  autorizado: 'Listo para retirar',
  parcial: 'Entrega parcial',
  entregado: 'Entrega completa',
  retiro_vencido: 'Fuera del plazo de retiro',
  anulado: 'Anulado',
} as const;

/** Estados del recorrido con giro y Caja, que solo tienen los trámites anteriores al memo. */
export const estadosGiroCaja: readonly string[] = ['pendiente_giro', 'pendiente_pago', 'pendiente_visacion'];

/** memo_cim: el MOP emite el memo y registra el CIM. giro_caja: trámites anteriores con giro y Caja. */
export type ModalidadTramite = 'memo_cim' | 'giro_caja';

export type EstadoTramite = keyof typeof nombresEstadoTramite;

export interface MaterialTramite {
  materialId: number;
  material: string;
  solicitadoM3: number;
  cantidadM3: number;
  precioUnitarioClp: number;
  entregadoM3: number;
}

export interface TramiteMunicipal {
  folio: string;
  cliente: string;
  rut: string;
  correo?: string | null;
  celular?: string | null;
  plantaId: number;
  planta: string;
  creadoEn: string;
  estado: EstadoTramite;
  total: number;
  giro?: string | null;
  comprobante?: string | null;
  fechaPago?: string | null;
  token?: string | null;
  folioRetiro?: string | null;
  motivoAnulacion?: string;
  /** Clave del enlace público «¿En qué va mi trámite?». */
  seguimiento?: string;
  ubicacion?: string;
  anuladoEn?: string | null;
  giradoEn?: string | null;
  diasSinMovimiento?: number;
  autorizadoPor?: string;
  giradoPor?: string;
  pagoRegistradoPor?: string;
  modalidad?: ModalidadTramite;
  /** Número del Memorándum, por ejemplo «8/2026». */
  memo?: string;
  numeroMemo?: number;
  anioMemo?: number;
  memoVenceEn?: string;
  cim?: string;
  cimTimbrado?: boolean;
  retiroVenceEn?: string;
  fechaRetiro?: string;
  /** Camión y conductor que el MOP autorizó al timbrar el CIM. */
  patenteRetiro?: string;
  conductorRetiro?: string;
  materiales: MaterialTramite[];
}

const m3 = new Intl.NumberFormat('es-CL', { maximumFractionDigits: 3 });

/** Describe en una frase cuánto material falta retirar, material por material. */
export function saldoEnPalabras(materiales: readonly MaterialTramite[]): string {
  const pendientes = materiales.map((m) => ({ nombre: m.material.toLocaleLowerCase('es-CL'), saldo: Math.max(0, m.cantidadM3 - m.entregadoM3) }))
    .filter((m) => m.saldo > 0.0005);
  if (!pendientes.length) return 'Ya se entregó todo el material autorizado.';
  const partes = pendientes.map((m) => `${m3.format(m.saldo)} m³ de ${m.nombre}`);
  const lista = partes.length === 1 ? partes[0] : partes.slice(0, -1).join(', ') + ' y ' + partes[partes.length - 1];
  return `Faltan ${lista} por retirar.`;
}

const pesos = new Intl.NumberFormat('es-CL', { style: 'currency', currency: 'CLP', maximumFractionDigits: 0 });
const estadosConIndicacion = ['memo_emitido', 'memo_vencido', 'pendiente_giro', 'pendiente_pago', 'pendiente_visacion', 'autorizado', 'parcial', 'entregado', 'retiro_vencido', 'anulado'];

/** En el flujo memo + CIM el vecino retira con el CIM timbrado en vez del comprobante de retiro. */
function claveSegunModalidad(estado: string, modalidad?: string): string {
  return modalidad === 'memo_cim' && (estado === 'autorizado' || estado === 'parcial') ? estado + '_cim' : estado;
}

const fechaCorta = (fecha?: string) => fecha ? fecha.split('-').reverse().join('/') : '';

/** Lo que le toca hacer al vecino ahora, en una frase que entienda cualquiera. */
export function queHacerVecino(estado: string, total: number, planta: string, idioma: Idioma = 'es', modalidad?: string,
  fechas: { vence?: string; retiro?: string } = {}): string {
  const clave = (estadosConIndicacion.includes(estado) ? 'hacer_' + claveSegunModalidad(estado, modalidad) : 'hacer_otro') as ClaveTexto;
  return texto(clave, idioma, { monto: pesos.format(total), planta, vence: fechaCorta(fechas.vence), retiro: fechaCorta(fechas.retiro) })
    .replace(' el  ', ' ').replace(' antes del .', '.').replace(/ antes del (?=[.,])/, '');
}

export interface CosaQueLlevar { icono: string; texto: string; }

/** Qué llevar al próximo paso, con un dibujito para reconocerlo sin leer. */
export function queLlevar(estado: string, total: number, idioma: Idioma = 'es', modalidad?: string): CosaQueLlevar[] {
  const t = (clave: ClaveTexto) => texto(clave, idioma, { monto: pesos.format(total) });
  const cedula = { icono: '🪪', texto: t('llevar_cedula') };
  switch (claveSegunModalidad(estado, modalidad)) {
    case 'memo_emitido': return [cedula, { icono: '📄', texto: t('llevar_memo') }, { icono: '💵', texto: t('llevar_dineroBanco') }];
    case 'autorizado_cim': case 'parcial_cim': return [cedula, { icono: '📄', texto: t('llevar_cimTimbrado') }, { icono: '🚚', texto: t('llevar_patenteConductor') }];
    case 'retiro_vencido': return [cedula, { icono: '📄', texto: t('llevar_cimTimbrado') }];
    case 'pendiente_giro': return [cedula, { icono: '📄', texto: t('llevar_autorizacion') }];
    case 'pendiente_pago': return [cedula, { icono: '📄', texto: t('llevar_giro') }, { icono: '💵', texto: t('llevar_dinero') }];
    case 'pendiente_visacion': return [cedula, { icono: '🧾', texto: t('llevar_comprobanteCaja') }];
    case 'autorizado': case 'parcial': return [cedula, { icono: '📄', texto: t('llevar_comprobanteRetiro') }, { icono: '🚚', texto: t('llevar_camion') }];
    default: return [];
  }
}
