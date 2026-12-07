/**
 * Palabras del trámite explicadas en una frase simple, con un ejemplo cuando ayuda.
 * Se muestran al tocar el botón «?» junto a cada palabra.
 */
export const glosario = {
  memo: 'Es el Memorándum que imprime el MOP con los m³ autorizados y el total a pagar. Vale 15 días: en ese plazo el cliente paga en el banco.',
  cim: 'Es el Formulario de Ingreso de Tesorería que emite la Municipalidad cuando el cliente presenta el memo y el comprobante del banco. Tiene un folio, por ejemplo 95863.',
  giro: 'Es la orden de pago. La entrega Atención municipal para que el vecino pague en la Caja municipal.',
  comprobanteCaja: 'Es el papel que entrega la Caja municipal cuando el vecino paga. Tiene un número, la fecha y el monto.',
  folio: 'Es el número del trámite, como el número de una boleta. Sirve para encontrarlo rápido.',
  folioRetiro: 'Es el número del comprobante de retiro que entrega el MOP. La planta lo pide para cargar el material.',
  m3: 'Metro cúbico: una caja de 1 metro de largo, 1 de ancho y 1 de alto llena de material.',
  camionadas: 'Es una idea aproximada para imaginar la cantidad. Se calcula con un camión de 7 m³ (valor por confirmar con el MOP).',
  planta: 'Es el lugar donde se guarda y se carga el material, por ejemplo la chancadora.',
  visacion: 'Es cuando el MOP revisa la cédula y el pago, y entrega el comprobante de retiro timbrado.',
  comprobanteRetiro: 'Es el papel timbrado que entrega el MOP. Con él y la cédula el vecino retira en la planta.',
  entregaParcial: 'El vecino se llevó una parte. Lo que falta sigue guardado para él y puede volver a buscarlo.',
  saldo: 'Es lo que todavía falta por retirar: lo autorizado menos lo que ya se llevó.',
  anular: 'Cancelar el trámite. El material vuelve a quedar disponible y no se debe cobrar.',
  disponible: 'Es el material que hay en la planta y que nadie ha reservado todavía.',
  reservado: 'Es material guardado para trámites ya autorizados. No se puede dar a otra persona.',
  rut: 'Es el número de la cédula de identidad. Se compara para asegurarse de que es la misma persona.',
  carga: 'Es cada vez que la planta pone material en un camión y lo registra en el sistema.',
  costoOperacion: 'Lo que costó operar la planta en un mes, en pesos. Se divide por los m³ producidos ese mes para saber cuánto cuesta cada m³ y compararlo con la tarifa.',
  repuestoCritico: 'Repuesto sin el cual la chancadora se detiene. Queda en riesgo cuando lo que hay en bodega alcanza para menos días de los que demora traerlo.',
  presupuesto: 'Monto asignado a cada ítem en el año y lo gastado a la fecha. Carga también el del año siguiente para compararlo con los recursos estimados.',
} as const;

export type TerminoGlosario = keyof typeof glosario;
