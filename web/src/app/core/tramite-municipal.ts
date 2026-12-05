export const nombresEstadoTramite = {
  pendiente_giro: 'Pendiente de giro',
  pendiente_pago: 'Pendiente de pago en Caja',
  pendiente_visacion: 'Pagado · falta pasar por el MOP',
  autorizado: 'Listo para retirar',
  parcial: 'Entrega parcial',
  entregado: 'Entrega completa',
  anulado: 'Anulado',
} as const;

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

/** Lo que le toca hacer al vecino ahora, en una frase que entienda cualquiera. */
export function queHacerVecino(estado: string, total: number, planta: string): string {
  switch (estado) {
    case 'pendiente_giro': return 'Ve a Atención municipal con el papel que te dio el MOP. Ahí te darán el giro, que es la orden para pagar.';
    case 'pendiente_pago': return `Ve a la Caja municipal y paga ${pesos.format(total)}. Guarda el comprobante que te entregan.`;
    case 'pendiente_visacion': return 'Vuelve al MOP con tu cédula y el comprobante de Caja. Ahí te darán el comprobante de retiro timbrado.';
    case 'autorizado': return `Ve a ${planta} con tu cédula y el comprobante de retiro. Ahí cargan tu material.`;
    case 'parcial': return `Ya te llevaste una parte. Vuelve a ${planta} con tu cédula y el comprobante de retiro para llevar lo que falta.`;
    case 'entregado': return '¡Listo! Ya retiraste todo tu material. No tienes que hacer nada más.';
    case 'anulado': return 'Este trámite fue anulado. No lo pagues. Si tienes dudas, acércate al MOP.';
    default: return 'Si tienes dudas, acércate al MOP con el folio de tu trámite.';
  }
}
