export interface ModuloPersonal {
  ruta: string;
  rol: string;
  nombre: string;
  seccionInicial: string;
  descripcion: string;
}

export const seccionesAnterioresAtencion = new Set(['pedidos', 'cotizaciones', 'ordenes', 'tramites-anteriores']);
export const seccionesTesoreria = new Set(['tramites', 'abonos', 'rendiciones']);
export const seccionesAnterioresTesoreria = new Set(['panel', 'ordenes', 'comprobantes-retiro', 'retiros', 'viajes', 'pagos', 'inventario']);
const seccionesMopEnPausa = ['panel', 'viajes', 'rendiciones', 'abonos'];
// El MOP parte en el resumen del día, que muestra lo que requiere su acción.
export const seccionesMop = ['resumen-ventas', 'dashboard', 'tramites', 'inventario'];
export const seccionesAnterioresMop = new Set(['ordenes', 'pagos', 'retiros', 'clientes', 'precios-aridos', ...seccionesMopEnPausa]);

export const modulosPersonal: readonly ModuloPersonal[] = [
  {
    ruta: 'atencion', rol: 'atencion_municipal', nombre: 'Atención municipal', seccionInicial: 'tramites',
    descripcion: 'Registra el giro municipal de las solicitudes autorizadas por el MOP.',
  },
  {
    ruta: 'tesoreria', rol: 'tesoreria', nombre: 'Tesorería', seccionInicial: 'tramites',
    descripcion: 'Acredita los pagos de Caja municipal y consulta sus comprobantes.',
  },
  {
    ruta: 'chancadora', rol: 'operador_chancadora', nombre: 'Chancadora', seccionInicial: 'comprobantes-retiro',
    descripcion: 'Consulta el stock de la planta y registra las entregas de áridos.',
  },
  {
    ruta: 'mop', rol: 'mop', nombre: 'MOP', seccionInicial: 'resumen-ventas',
    descripcion: 'Autoriza la disponibilidad de material y habilita los retiros pagados.',
  },
  {
    ruta: 'administracion', rol: 'administrador', nombre: 'Administración', seccionInicial: 'usuarios',
    descripcion: 'Administra usuarios, perfiles, plantas, precios y correos de copia.',
  },
];

export function modulosAsignados(roles: readonly string[]): readonly ModuloPersonal[] {
  return modulosPersonal.filter((modulo) => roles.includes(modulo.rol));
}

export function modulosDisponibles(roles: readonly string[]): readonly ModuloPersonal[] {
  return roles.includes('administrador') ? modulosPersonal : modulosAsignados(roles);
}
