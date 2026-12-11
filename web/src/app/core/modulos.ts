export interface ModuloPersonal {
  ruta: string;
  rol: string;
  nombre: string;
  seccionInicial: string;
  descripcion: string;
  /** Nombre del icono de app-icono que representa el módulo. */
  icono: string;
  /** Otros perfiles que también entran a este módulo, además de su perfil propio. */
  otrosRoles?: readonly string[];
}

export const seccionesAnterioresAtencion = new Set(['pedidos', 'cotizaciones', 'ordenes', 'tramites-anteriores']);
export const seccionesTesoreria = new Set(['tramites', 'abonos', 'rendiciones']);
export const seccionesAnterioresTesoreria = new Set(['panel', 'ordenes', 'comprobantes-retiro', 'retiros', 'viajes', 'pagos', 'inventario']);
const seccionesMopEnPausa = ['panel', 'viajes', 'rendiciones', 'abonos'];
// El MOP parte en Trámites: ahí emite el memo y sigue cada trámite hasta el retiro.
// El stock se administra desde Administración.
export const seccionesMop = ['tramites', 'resumen-ventas', 'dashboard'];
export const seccionesAnterioresMop = new Set(['ordenes', 'pagos', 'retiros', 'clientes', 'precios-aridos', ...seccionesMopEnPausa]);

export const modulosPersonal: readonly ModuloPersonal[] = [
  {
    ruta: 'atencion', rol: 'atencion_municipal', nombre: 'Atención municipal', seccionInicial: 'tramites', icono: 'solicitudes',
    descripcion: 'Registra el giro municipal de las solicitudes autorizadas por el MOP.',
  },
  {
    ruta: 'tesoreria', rol: 'tesoreria', nombre: 'Tesorería', seccionInicial: 'tramites', icono: 'tesoreria',
    descripcion: 'Acredita los pagos de Caja municipal y consulta sus comprobantes.',
  },
  {
    ruta: 'chancadora', rol: 'operador_chancadora', nombre: 'Entregas', seccionInicial: 'comprobantes-retiro', icono: 'camion',
    descripcion: 'Consulta el stock de la planta y registra las entregas de áridos.',
  },
  {
    ruta: 'mop', rol: 'mop', nombre: 'Ventas', seccionInicial: 'tramites', icono: 'obras',
    descripcion: 'Emite el memo, registra el CIM y da la fecha de retiro.',
  },
  {
    ruta: 'administracion', rol: 'administrador', nombre: 'Administrador', seccionInicial: 'usuarios', icono: 'ajustes',
    descripcion: 'Administra usuarios, perfiles, plantas, precios, stock, catálogos y correos de copia.',
  },
  // Solo para mirar el dashboard. Lo usan el perfil Estadísticas y también Ventas (MOP) y el Administrador.
  {
    ruta: 'estadisticas', rol: 'estadisticas', otrosRoles: ['mop', 'administrador'], nombre: 'Estadísticas', seccionInicial: 'dashboard', icono: 'grafico',
    descripcion: 'Mira cómo vamos: los indicadores del mes en gráficos, también en modo televisor.',
  },
];

export function modulosAsignados(roles: readonly string[]): readonly ModuloPersonal[] {
  return modulosPersonal.filter((modulo) => roles.includes(modulo.rol) || modulo.otrosRoles?.some((rol) => roles.includes(rol)));
}

/** Módulos del perfil propio de la persona, sin los que solo comparte (por ejemplo, Estadísticas para Ventas). */
export function modulosPropios(roles: readonly string[]): readonly ModuloPersonal[] {
  return modulosPersonal.filter((modulo) => roles.includes(modulo.rol));
}

export function modulosDisponibles(roles: readonly string[]): readonly ModuloPersonal[] {
  return roles.includes('administrador') ? modulosPersonal : modulosAsignados(roles);
}
