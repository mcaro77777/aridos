export const patronTokenRetiro = /^[a-zA-Z0-9_-]{43}$/;
export const patronRutaRetiro = /^\/retiro\/[a-zA-Z0-9_-]{43}$/;

export type EstadoRetiroQr = 'pendiente_validacion' | 'autorizado' | 'cerrado' | 'revocado' | 'pago_no_vigente';

export const estadosRetiroQr: Record<EstadoRetiroQr, string> = {
  pendiente_validacion: 'Pendiente de validación en el MOP',
  autorizado: 'Autorizado para retirar',
  cerrado: 'Retiro completado',
  revocado: 'Comprobante revocado',
  pago_no_vigente: 'Pago no vigente',
};

export interface ResumenRetiroQr {
  token: string;
  folio: string;
  cliente: string;
  montoClp: number;
  pagadoEn: string;
  simulado: boolean;
  estado: EstadoRetiroQr;
  planta: string | null;
  comprobante: string | null;
}

export interface FichaRetiroQr extends Omit<ResumenRetiroQr, 'comprobante' | 'planta'> {
  rut: string;
  giroMunicipal?: string;
  comprobanteCaja?: string;
  puedeEmitir: boolean;
  fechaMinimaRetiro?: string;
  puedeEntregar: boolean;
  plantas: { id: number; nombre: string }[];
  comprobante: {
    folio: string;
    retiroId: number;
    plantaId: number;
    planta: string;
    ubicacion: string;
    emitidoEn: string;
    emitidoPor: string;
    fechaRetiro: string | null;
  } | null;
  materiales: {
    materialId: number;
    material: string;
    cantidadM3: number;
    precioUnitarioClp: number;
    totalClp: number;
    entregadoM3: number;
    pendienteM3: number;
  }[];
}
