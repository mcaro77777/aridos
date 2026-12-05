export interface ModuloPersonal {
  ruta: string;
  rol: string;
  nombre: string;
  seccionInicial: string;
  descripcion: string;
}

export const seccionesAnterioresAtencion = new Set(['pedidos', 'cotizaciones', 'ordenes', 'tramites-anteriores']);
export const seccionesTesoreria = new Set(['pagos', 'abonos', 'rendiciones', 'inventario']);
export const seccionesAnterioresTesoreria = new Set(['panel', 'ordenes', 'comprobantes-retiro', 'retiros', 'viajes']);
const seccionesMopEnPausa = ['panel', 'viajes', 'rendiciones', 'abonos'];
export const seccionesMop = ['comprobantes-retiro', 'inventario', 'resumen-ventas'];
export const seccionesAnterioresMop = new Set(['ordenes', 'pagos', 'retiros', 'clientes', 'precios-aridos', ...seccionesMopEnPausa]);

export const modulosPersonal: readonly ModuloPersonal[] = [
  {
    ruta: 'atencion', rol: 'atencion_municipal', nombre: 'Atención municipal', seccionInicial: 'seguimiento',
    descripcion: 'Ayuda a los vecinos a comprar y a saber cuándo pueden retirar sus áridos.',
  },
  {
    ruta: 'tesoreria', rol: 'tesoreria', nombre: 'Tesorería', seccionInicial: 'pagos',
    descripcion: 'Consulta los pagos de las compras y prepara las conciliaciones y rendiciones.',
  },
  {
    ruta: 'chancadora', rol: 'operador_chancadora', nombre: 'Chancadora', seccionInicial: 'comprobantes-retiro',
    descripcion: 'Registra las entregas de áridos y controla el stock de la planta.',
  },
  {
    ruta: 'mop', rol: 'mop', nombre: 'MOP', seccionInicial: 'comprobantes-retiro',
    descripcion: 'Registra ventas presenciales, autoriza retiros y consulta las entregas.',
  },
  {
    ruta: 'administracion', rol: 'administrador', nombre: 'Administración', seccionInicial: 'usuarios',
    descripcion: 'Administra cuentas, perfiles, plantas y cuentas recaudadoras.',
  },
];

export function modulosAsignados(roles: readonly string[]): readonly ModuloPersonal[] {
  return modulosPersonal.filter((modulo) => roles.includes(modulo.rol));
}

export function modulosDisponibles(roles: readonly string[]): readonly ModuloPersonal[] {
  return roles.includes('administrador') ? modulosPersonal : modulosAsignados(roles);
}
