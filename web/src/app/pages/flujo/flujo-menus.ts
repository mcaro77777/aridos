export type Campo = [clave: string, titulo: string, tipo: string, obligatorio?: boolean];
export interface Accion {
  clave: string;
  titulo: string;
  roles: string[];
  campos: Campo[];
  lineas?: 'pedido' | 'despacho' | 'comision';
}
export interface Seccion {
  clave: string;
  titulo: string;
  ayuda: string;
  roles: string[];
  acciones: Accion[];
}

const cliente = 'cliente';
const atencion = 'atencion_municipal';
const tesoreria = 'tesoreria';
const operador = 'operador_chancadora';
const mop = 'mop';
export const tiposCliente = ['persona', 'empresa', 'institucion'] as const;

export const secciones: Seccion[] = [
  { clave: 'tramites', titulo: 'Trámites', ayuda: 'Autoriza el material disponible y revisa cuándo puede retirarse.', roles: [mop, atencion, tesoreria], acciones: [] },
  { clave: 'venta-presencial', titulo: 'Venta presencial', ayuda: 'Registra al cliente, elige los áridos y selecciona el medio de pago.', roles: [mop], acciones: [] },
  { clave: 'resumen-ventas', titulo: 'Resumen', ayuda: 'Sigue los memos desde su emisión hasta la entrega en planta.', roles: [mop], acciones: [] },
  { clave: 'dashboard', titulo: 'Dashboard', ayuda: 'Los indicadores con gráficos para la pantalla de la oficina, con la carga de costos, repuestos y presupuesto.', roles: [mop, 'administrador'], acciones: [] },
  { clave: 'panel', titulo: 'Panel ejecutivo', ayuda: 'Compara órdenes, pagos, abonos y despachos con el período inmediatamente anterior.', roles: [mop, tesoreria], acciones: [] },
  { clave: 'comprar', titulo: 'Comprar áridos', ayuda: 'Elige cuánto necesitas de cada material y revisa el total antes de pagar.', roles: [cliente], acciones: [] },
  { clave: 'mis-compras', titulo: 'Mis trámites', ayuda: 'Consulta el estado, los documentos y el material que queda por retirar.', roles: [cliente], acciones: [] },
  { clave: 'seguimiento', titulo: 'Compras', ayuda: 'Busca la compra del vecino y consulta qué debe hacer para retirar sus áridos.', roles: [atencion], acciones: [] },
  { clave: 'pedidos', titulo: 'Solicitudes', ayuda: 'Solicita áridos o revisa los pedidos pendientes de cotizar.', roles: [cliente, atencion], acciones: [
    { clave: 'pedido', titulo: 'Nueva solicitud', roles: [cliente, atencion], lineas: 'pedido', campos: [
      ['cliente', 'Cliente', 'clientes', true], ['referencia', 'Datos de contacto', 'text'], ['nota', 'Observaciones', 'text'],
    ] },
    { clave: 'cotizar', titulo: 'Preparar cotización', roles: [atencion], campos: [] },
  ] },
  { clave: 'disponibilidad', titulo: 'Disponibilidad', ayuda: 'Consulta los áridos disponibles por planta. La disponibilidad se confirma al autorizar el retiro.', roles: [cliente], acciones: [] },
  { clave: 'como-va', titulo: '¿Cómo va?', ayuda: 'Mira cuánto demora cada paso, dónde esperan los vecinos y qué opinan al terminar.', roles: [], acciones: [] },
  { clave: 'clientes', titulo: 'Clientes', ayuda: 'Consulta las fichas que se usan para las solicitudes y el acceso al portal.', roles: [], acciones: [
    { clave: 'cliente', titulo: 'Registrar cliente', roles: [atencion], campos: [
      ['nombre', 'Nombre o razón social', 'text', true], ['tipo', 'Tipo de cliente', tiposCliente.join('|'), true],
    ] },
    { clave: 'editar-cliente', titulo: 'Editar cliente', roles: [], campos: [
      ['nombre', 'Nombre o razón social', 'text', true], ['tipo', 'Tipo de cliente', [...tiposCliente, 'sin_clasificar'].join('|'), true],
    ] },
    { clave: 'habilitar-portal', titulo: 'Habilitar portal', roles: [], campos: [
      ['id', 'Cliente', 'clientes', true], ['correo', 'Correo del cliente', 'email', true], ['clave', 'Contraseña inicial (mínimo 12 caracteres)', 'password', true],
    ] },
    { clave: 'vincular-historial', titulo: 'Vincular historial', roles: [], campos: [
      ['id', 'Ficha histórica', 'clientes', true], ['correo', 'Correo de la cuenta del portal', 'email', true],
    ] },
  ] },
  { clave: 'historico-cliente', titulo: 'Compras anteriores', ayuda: 'Consulta las compras históricas vinculadas a tu cuenta y el avance de sus entregas.', roles: [cliente], acciones: [] },
  { clave: 'cotizaciones', titulo: 'Cotizaciones', ayuda: 'Revisa el detalle por material y registra la decisión del cliente.', roles: [cliente, atencion], acciones: [
    { clave: 'aceptar', titulo: 'Aceptar cotización', roles: [cliente, atencion], campos: [['id', 'Cotización emitida', 'cotizaciones', true]] },
    { clave: 'rechazar', titulo: 'Rechazar cotización', roles: [cliente, atencion], campos: [['id', 'Cotización emitida', 'cotizaciones', true]] },
    { clave: 'orden', titulo: 'Emitir orden de pago', roles: [atencion], campos: [
      ['id', 'Cotización aceptada', 'cotizaciones', true], ['cuenta', 'Cuenta recaudadora', 'cuentas', true], ['nota', 'Instrucciones adicionales', 'text'],
    ] },
  ] },
  { clave: 'ordenes', titulo: 'Compras y órdenes de pago', ayuda: 'Consulta el folio, el monto, las instrucciones bancarias y los materiales.', roles: [cliente, atencion, tesoreria, mop], acciones: [
    { clave: 'informar-pago', titulo: 'Informar pago bancario', roles: [cliente, tesoreria], campos: [
      ['id', 'Orden', 'ordenes', true], ['referencia', 'Referencia del comprobante', 'text', true], ['monto', 'Monto pagado en pesos', 'number', true], ['fecha', 'Fecha del pago', 'date', true],
    ] },
    { clave: 'flow', titulo: 'Pagar en línea con Flow', roles: [cliente], campos: [['id', 'Orden', 'ordenes', true]] },
    { clave: 'autorizar', titulo: 'Autorizar retiro y reservar áridos', roles: [tesoreria], campos: [
      ['id', 'Orden pagada', 'ordenes', true], ['planta', 'Chancadora', 'plantas', true],
      ['tipo', 'Tipo de referencia', 'cim|centro_costo', true], ['nombre', 'Código CIM o centro de costo', 'text', true],
      ['referencia', 'Número de memo', 'text'], ['codigo', 'Número CEA', 'text'],
    ] },
  ] },
  { clave: 'pagos', titulo: 'Pagos y comprobantes', ayuda: 'Consulta el estado del pago. Tesorería verifica la cartola antes de confirmar.', roles: [cliente, tesoreria, mop], acciones: [
    { clave: 'confirmar-pago', titulo: 'Confirmar abono bancario', roles: [tesoreria], campos: [
      ['id', 'Pago informado', 'pagos', true], ['referencia', 'Identificador único de la cartola', 'text', true], ['monto', 'Monto en cartola', 'number', true], ['fecha', 'Fecha del abono', 'date', true],
    ] },
    { clave: 'rechazar-pago', titulo: 'Rechazar comprobante', roles: [tesoreria], campos: [['id', 'Pago informado', 'pagos', true], ['nota', 'Motivo', 'text', true]] },
  ] },
  { clave: 'inventario', titulo: 'Inventario', ayuda: 'Consulta el saldo y el historial de cada material por planta.', roles: [operador, atencion, tesoreria, mop, 'administrador'], acciones: [] },
  // Conserva el destino de los enlaces antiguos de /gestion.
  { clave: 'movimientos', titulo: 'Movimientos de stock', ayuda: 'Consulta producción, ingresos, ajustes, reservas y salidas.', roles: [operador, mop], acciones: [] },
  { clave: 'comprobantes-retiro', titulo: 'Entregas', ayuda: 'Busca el CIM del cliente, revisa su cédula y registra qué camión se lleva el material.', roles: [mop, operador, tesoreria], acciones: [] },
  { clave: 'retiros', titulo: 'Retiros autorizados', ayuda: 'Coordina la llegada del camión para cargar los materiales reservados.', roles: [operador, tesoreria, mop], acciones: [
    { clave: 'coordinar', titulo: 'Programar viaje', roles: [operador], campos: [
      ['id', 'Retiro autorizado', 'retiros', true], ['planta', 'Planta', 'plantas', true], ['fecha', 'Fecha del viaje', 'date', true], ['nota', 'Horario o indicaciones', 'text'],
    ] },
  ] },
  { clave: 'viajes', titulo: 'Viajes y despachos', ayuda: 'Consulta retiros programados y entregas realizadas.', roles: [cliente, operador, tesoreria, mop], acciones: [
    { clave: 'despachar', titulo: 'Registrar carga efectiva', roles: [operador], lineas: 'despacho', campos: [
      ['id', 'Viaje programado', 'viajes', true], ['fecha', 'Fecha de carga', 'date', true], ['chofer', 'Chofer', 'choferes', true], ['vehiculo', 'Vehículo', 'vehiculos', true],
    ] },
    { clave: 'revertir-despacho', titulo: 'Corregir despacho y reintegrar stock', roles: [operador], campos: [
      ['id', 'Viaje despachado', 'viajes', true], ['nota', 'Motivo de corrección o devolución física', 'text', true],
    ] },
  ] },
  { clave: 'abonos', titulo: 'Conciliación', ayuda: 'Compara los depósitos de la cartola con los pagos y comisiones de Flow.', roles: [tesoreria, mop], acciones: [
    { clave: 'conciliar-flow', titulo: 'Conciliar liquidación Flow', roles: [tesoreria], lineas: 'comision', campos: [
      ['cuenta', 'Cuenta recaudadora', 'cuentas', true], ['referencia', 'Identificador único de cartola', 'text', true],
      ['codigo', 'Folio de liquidación', 'text', true], ['fecha', 'Fecha del abono', 'date', true], ['neto', 'Depósito neto en pesos', 'number', true],
    ] },
  ] },
  { clave: 'rendiciones', titulo: 'Rendiciones MOP', ayuda: 'Agrupa los abonos conciliados de un período y registra su revisión.', roles: [tesoreria, mop], acciones: [
    { clave: 'rendir', titulo: 'Emitir rendición', roles: [tesoreria], campos: [
      ['cuenta', 'Cuenta recaudadora', 'cuentas', true], ['fecha', 'Desde', 'date', true], ['hasta', 'Hasta', 'date', true], ['ids', 'Abonos conciliados', 'multi:abonos', true], ['nota', 'Observaciones', 'text'],
    ] },
    { clave: 'revisar-rendicion', titulo: 'Revisar rendición', roles: [mop], campos: [
      ['id', 'Rendición', 'rendiciones', true], ['tipo', 'Resultado', 'revisada|observada', true], ['nota', 'Observación', 'text'],
    ] },
  ] },
  { clave: 'usuarios', titulo: 'Usuarios y roles', ayuda: 'Consulta, agrega o quita perfiles desde la fila de cada cuenta.', roles: [], acciones: [
    { clave: 'usuario', titulo: 'Crear cuenta', roles: [], campos: [
      ['nombre', 'Nombre', 'text', true], ['correo', 'Correo', 'email', true], ['clave', 'Contraseña inicial de 12 caracteres o más', 'password', true],
      ['rol', 'Perfil', 'roles', true], ['planta', 'Planta asignada', 'plantas', true],
    ] },
    { clave: 'desactivar', titulo: 'Desactivar cuenta', roles: [], campos: [['id', 'Usuario', 'usuarios', true]] },
  ] },
  { clave: 'plantas', titulo: 'Plantas', ayuda: 'Registra las chancadoras que llevarán su propio saldo de áridos.', roles: [], acciones: [
    { clave: 'planta', titulo: 'Registrar planta', roles: [], campos: [['codigo', 'Código', 'text', true], ['nombre', 'Nombre', 'text', true], ['nota', 'Ubicación', 'text']] },
  ] },
  { clave: 'cuentas', titulo: 'Cuentas recaudadoras', ayuda: 'Registra cuentas institucionales autorizadas para las órdenes de pago.', roles: [], acciones: [
    { clave: 'cuenta', titulo: 'Registrar cuenta', roles: [], campos: [
      ['codigo', 'Código interno', 'text', true], ['nombre', 'Titular', 'text', true], ['nota', 'Banco', 'text', true], ['tipo', 'Tipo de cuenta', 'text', true],
      ['referencia', 'Número de cuenta', 'text', true], ['rut', 'RUT del titular', 'text'],
      ['monto', 'Habilitar Flow en esta cuenta', 'boolean'],
    ] },
  ] },
  { clave: 'precios-aridos', titulo: 'Precios', ayuda: 'Actualiza el precio por m³ y consulta el historial de cambios.', roles: [], acciones: [] },
  { clave: 'catalogos', titulo: 'Catálogos', ayuda: 'Mantén los materiales, choferes y camiones que se eligen al registrar solicitudes y entregas.', roles: [], acciones: [] },
  { clave: 'correos-copia', titulo: 'Correos de copia', ayuda: 'Define quién recibe una copia del comprobante de compra y su QR.', roles: [], acciones: [] },
  { clave: 'auditoria', titulo: 'Historial de cambios', ayuda: 'Consulta quién registró cada cambio y cuándo se hizo.', roles: [], acciones: [] },
];
