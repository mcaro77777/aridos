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
