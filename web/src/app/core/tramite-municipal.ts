export const nombresEstadoTramite = {
  pendiente_giro: 'Pendiente de giro',
  pendiente_pago: 'Pendiente de pago',
  pendiente_visacion: 'Pagado · pendiente del MOP',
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
  autorizadoPor?: string;
  giradoPor?: string;
  pagoRegistradoPor?: string;
  materiales: MaterialTramite[];
}
