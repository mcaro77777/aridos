/**
 * Textos para el vecino en español y rapanui.
 *
 * La traducción al rapanui está PENDIENTE: debe escribirla o revisarla alguien de la comunidad
 * o de la Municipalidad. Mientras falte algún texto, el botón para cambiar de idioma no aparece
 * y todo se muestra en español. Para activarlo, completa cada campo `rap`.
 * Las marcas {monto} y {planta} se reemplazan por el valor del trámite.
 */
export type Idioma = 'es' | 'rap';

export const textos = {
  titulo: { es: '¿En qué va mi trámite?', rap: '' },
  cargando: { es: 'Buscando tu trámite…', rap: '' },
  errorTitulo: { es: 'No pudimos mostrar tu trámite', rap: '' },
  reintentar: { es: 'Intentar de nuevo', rap: '' },
  folio: { es: 'Folio', rap: '' },
  ahoraTeToca: { es: 'Ahora te toca', rap: '' },
  queLlevar: { es: 'Qué llevar', rap: '' },
  tuMaterial: { es: 'Tu material', rap: '' },
  datos: { es: 'Datos del trámite', rap: '' },
  dondeRetiras: { es: 'Dónde retiras', rap: '' },
  fechaRetiro: { es: 'Fecha de retiro acordada', rap: '' },
  totalPagar: { es: 'Total a pagar', rap: '' },
  giro: { es: 'Giro', rap: '' },
  memo: { es: 'Memo del MOP', rap: '' },
  venceEl: { es: 'Vence el', rap: '' },
  plazoRetiro: { es: 'Plazo para retirar hasta el', rap: '' },
  pagasteEl: { es: 'Pagaste el', rap: '' },
  solicitudEl: { es: 'Solicitud hecha el', rap: '' },
  notaFinal: { es: 'Lleva siempre tu cédula. Si tienes dudas, acércate al MOP y muestra este folio.', rap: '' },
  actualizar: { es: 'Actualizar', rap: '' },
  imprimir: { es: 'Imprimir', rap: '' },
  escuchar: { es: 'Escuchar', rap: '' },
  detener: { es: 'Detener', rap: '' },
  masOMenos: { es: 'más o menos', rap: '' },
  todaviaNo: { es: 'Todavía no retiras este material.', rap: '' },
  todoRetirado: { es: '✓ Ya lo retiraste todo.', rap: '' },
  yaRetiraste: { es: 'Ya retiraste {retirado} m³. Te quedan {pendiente} m³.', rap: '' },
  comoTeFue: { es: '¿Cómo te fue con el trámite?', rap: '' },
  gracias: { es: '¡Gracias por contarnos!', rap: '' },
  malo: { es: 'Mal', rap: '' },
  regular: { es: 'Más o menos', rap: '' },
  bueno: { es: 'Bien', rap: '' },
  estado_entregado: { es: 'Trámite terminado', rap: '' },
  estado_anulado: { es: 'Trámite anulado', rap: '' },
  estado_autorizado: { es: '¡Ya puedes retirar tu material!', rap: '' },
  estado_memo_emitido: { es: 'Falta pagar y traer el CIM', rap: '' },
  estado_memo_vencido: { es: 'El memo venció', rap: '' },
  estado_retiro_vencido: { es: 'Pasó el plazo para retirar', rap: '' },
  estado_pendiente_giro: { es: 'Trámite antiguo sin pagar', rap: '' },
  estado_pendiente_pago: { es: 'Trámite antiguo sin pagar', rap: '' },
  estado_pendiente_visacion: { es: 'Pagado · falta pasar por el MOP', rap: '' },
  estado_parcial: { es: 'Entrega parcial', rap: '' },
  hacer_memo_emitido: { es: 'Paga {monto} en el banco antes del {vence}. Lleva el comprobante del banco y el memo a la Municipalidad para que te den el CIM. Después vuelve al MOP con el CIM y dile qué camión y qué conductor irán a retirar.', rap: '' },
  hacer_memo_vencido: { es: 'Tu memo venció. Si pagaste antes del vencimiento, vuelve al MOP con el CIM. Si no, pide un memo nuevo en el MOP.', rap: '' },
  hacer_retiro_vencido: { es: 'Pasó el plazo de 21 días para retirar. Acércate al MOP con tu CIM timbrado para que te den una nueva fecha.', rap: '' },
  hacer_autorizado_cim: { es: 'Ve a {planta} el {retiro} con tu cédula y el CIM timbrado, en el camión y con el conductor que anotó el MOP.', rap: '' },
  hacer_parcial_cim: { es: 'Ya te llevaste una parte. Vuelve a {planta} con tu cédula y el CIM timbrado para llevar lo que falta.', rap: '' },
  hacer_pendiente_giro: { es: 'Este trámite es anterior al memo. Acércate al MOP con tu cédula para que te emitan un memo nuevo.', rap: '' },
  hacer_pendiente_pago: { es: 'Este trámite es anterior al memo. Acércate al MOP con tu cédula para que te emitan un memo nuevo.', rap: '' },
  hacer_pendiente_visacion: { es: 'Tu pago ya está registrado. Vuelve al MOP con tu cédula para que autoricen el retiro.', rap: '' },
  hacer_autorizado: { es: 'Ve a {planta} con tu cédula y el comprobante de retiro. Ahí cargan tu material.', rap: '' },
  hacer_parcial: { es: 'Ya te llevaste una parte. Vuelve a {planta} con tu cédula y el comprobante de retiro para llevar lo que falta.', rap: '' },
  hacer_entregado: { es: '¡Listo! Ya retiraste todo tu material. No tienes que hacer nada más.', rap: '' },
  hacer_anulado: { es: 'Este trámite fue anulado. No lo pagues. Si tienes dudas, acércate al MOP.', rap: '' },
  hacer_otro: { es: 'Si tienes dudas, acércate al MOP con el folio de tu trámite.', rap: '' },
  llevar_cedula: { es: 'Tu cédula', rap: '' },
  llevar_autorizacion: { es: 'La autorización del MOP', rap: '' },
  llevar_giro: { es: 'El giro de Atención municipal', rap: '' },
  llevar_dinero: { es: '{monto} para pagar', rap: '' },
  llevar_comprobanteCaja: { es: 'El comprobante de Caja', rap: '' },
  llevar_comprobanteRetiro: { es: 'El comprobante de retiro timbrado', rap: '' },
  llevar_camion: { es: 'Un camión para cargar', rap: '' },
  llevar_memo: { es: 'El memo del MOP', rap: '' },
  llevar_dineroBanco: { es: '{monto} para pagar en el banco', rap: '' },
  llevar_cimTimbrado: { es: 'El CIM timbrado por el MOP', rap: '' },
  llevar_patenteConductor: { es: 'El camión y el conductor que anotó el MOP', rap: '' },
} as const;

export type ClaveTexto = keyof typeof textos;

/** El rapanui se ofrece solo cuando todos los textos están traducidos. */
export const rapanuiDisponible = Object.values(textos).every((t) => t.rap.trim() !== '');

export function texto(clave: ClaveTexto, idioma: Idioma = 'es', valores: Record<string, string> = {}): string {
  const t = textos[clave];
  const base = idioma === 'rap' && t.rap.trim() ? t.rap : t.es;
  return base.replace(/\{(\w+)\}/g, (marca, nombre: string) => valores[nombre] ?? marca);
}
