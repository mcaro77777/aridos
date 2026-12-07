/**
 * Textos fijos del Memorándum de venta de áridos, tal como lo imprime la Dirección de Aeropuertos
 * en Isla de Pascua. Si cambia el firmante, el destinatario o la dirección, se ajusta aquí.
 */
export const textosMemo = {
  institucion: 'Dirección de Aeropuertos',
  ministerio: 'Ministerio de Obras Públicas · Gobierno de Chile',
  de: 'DIRECTOR REGIONAL DE AEROPUERTOS(S) – ISLA DE PASCUA – REGIÓN DE VALPARAÍSO',
  a: 'DEPARTAMENTO DE FINANZAS DE LA I. MUNICIPALIDAD DE ISLA DE PASCUA',
  firmante: 'CARLOS SALINAS ZAZZALI',
  cargoFirmante: 'Unidad de Control de Áridos',
  lugarFirmante: 'Isla de Pascua - Región de Valparaíso',
  visto: 'V°B° Control Interno',
  ciudad: 'Isla de Pascua',
  pie: 'Dirección de Aeropuertos V° Región Policarpo Toro S/N - Isla de Pascua Teléfono 2542237',
  condiciones: [
    'I) El presente documento tiene una vigencia de 15 (quince) días desde la fecha emisión.',
    'II) El plazo para retirar sus áridos es de 21 (veintiún) días; si usted no los retira, serán entregados a otro comprador y usted deberá esperar una nueva fecha de entrega.',
    'III) El plazo de entrega solo podrá ampliarse por caso fortuito o fuerza mayor. Por ejemplo fallas en la planta Chancadora de Áridos, Temporales de viento y lluvia.',
    'IV) NO se emitirán nuevas autorizaciones para compras de áridos, si aún no retira compras anteriores.',
    'V) Todo lo anterior es, y será, sin ningún tipo de excepción.',
  ],
} as const;

/** Número con puntos de miles, como en el memo en papel: 954.000. */
export function pesosMemo(monto: number): string {
  return '$ ' + new Intl.NumberFormat('es-CL', { maximumFractionDigits: 0 }).format(monto);
}

/** Fecha AAAA-MM-DD o ISO a DD-MM-AAAA en hora de Rapa Nui. */
export function fechaMemo(fecha?: string | null): string {
  if (!fecha) return '';
  const dia = /^\d{4}-\d{2}-\d{2}$/.test(fecha) ? fecha : new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date(fecha));
  return dia.split('-').reverse().join('-');
}
