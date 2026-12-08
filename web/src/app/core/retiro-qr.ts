export const patronTokenRetiro = /^[a-zA-Z0-9_-]{43}$/;
export const patronRutaRetiro = /^\/retiro\/[a-zA-Z0-9_-]{43}$/;

export type EstadoRetiroQr = 'pendiente_validacion' | 'autorizado' | 'cerrado' | 'revocado' | 'pago_no_vigente';

export const estadosRetiroQr: Record<EstadoRetiroQr, string> = {
  pendiente_validacion: 'Pagado · falta pasar por el MOP',
  autorizado: 'Listo para retirar',
  cerrado: 'Entrega completa',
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
  /** Flujo memo + CIM: el cliente presenta el CIM timbrado por el MOP. */
  cim?: string;
  memo?: string;
  retiroVenceEn?: string;
  /** Camión y conductor que el MOP anotó al timbrar el CIM. */
  patenteAutorizada?: string;
  conductorAutorizado?: string;
  puedeEmitir: boolean;
  fechaMinimaRetiro?: string;
  puedeEntregar: boolean;
  puedeCorregir?: boolean;
  cargas?: CargaRetiroQr[];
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

export interface CargaRetiroQr {
  viaje: number;
  fecha: string;
  cantidadM3: number;
  detalle: string;
  chofer: string;
  patente: string;
  corregida: boolean;
}

/** Compara dos RUT sin puntos, guion ni mayúsculas. */
export function mismoRut(a: string, b: string): boolean {
  const limpiar = (rut: string) => rut.replace(/[.\-\s]/g, '').toUpperCase().replace(/^0+/, '');
  return !!limpiar(a) && limpiar(a) === limpiar(b);
}

/** Estado del retiro en palabras, incluida la entrega parcial. */
export function estadoRetiroEnPalabras(ficha: Pick<FichaRetiroQr, 'estado' | 'materiales'>): string {
  const entregado = ficha.materiales.reduce((suma, m) => suma + m.entregadoM3, 0);
  if (ficha.estado === 'autorizado' && entregado > 0) {
    const pendiente = ficha.materiales.reduce((suma, m) => suma + m.pendienteM3, 0);
    return 'Entrega parcial · quedan ' + new Intl.NumberFormat('es-CL', { maximumFractionDigits: 3 }).format(pendiente) + ' m³';
  }
  return estadosRetiroQr[ficha.estado];
}
