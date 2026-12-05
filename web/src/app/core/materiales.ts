/**
 * Cada material tiene siempre el mismo color y dibujo en pantallas e impresiones,
 * para reconocerlo de un vistazo sin leer.
 */
export type FormaMaterial = 'arena' | 'gravilla' | 'grava' | 'otro';

export interface EstiloMaterial {
  forma: FormaMaterial;
  color: string;
  fondo: string;
}

const estilos: Record<FormaMaterial, EstiloMaterial> = {
  arena: { forma: 'arena', color: '#9a6b00', fondo: '#fdf1cf' },
  gravilla: { forma: 'gravilla', color: '#8a4b2a', fondo: '#f6e3d8' },
  grava: { forma: 'grava', color: '#4b5563', fondo: '#e7e9ee' },
  otro: { forma: 'otro', color: '#3d6b8f', fondo: '#e2edf5' },
};

/** Reconoce el material por su nombre. «Gravilla» se revisa antes que «grava». */
export function estiloMaterial(nombre: string): EstiloMaterial {
  const texto = nombre.normalize('NFD').replace(/[̀-ͯ]/g, '').toLocaleLowerCase('es-CL');
  if (texto.includes('arena')) return estilos.arena;
  if (texto.includes('gravilla') || texto.includes('ripio')) return estilos.gravilla;
  if (texto.includes('grava') || texto.includes('piedra') || texto.includes('bolon')) return estilos.grava;
  return estilos.otro;
}

/**
 * Capacidad de un camión habitual, para decir los m³ como camionadas.
 * Valor provisional: falta confirmar con el MOP la capacidad del camión que usan los vecinos.
 */
export const M3_POR_CAMION = 7;

/** Convierte m³ a una idea simple: «unos 2 camiones y medio». Redondea a medio camión. */
export function camionadas(m3: number, porCamion = M3_POR_CAMION): string {
  if (!(m3 > 0) || !(porCamion > 0)) return '';
  const medios = Math.round((m3 / porCamion) * 2);
  if (medios < 1) return 'menos de medio camión';
  const enteros = Math.floor(medios / 2);
  const medio = medios % 2 === 1;
  if (enteros === 0) return 'medio camión';
  if (enteros === 1) return medio ? '1 camión y medio' : '1 camión';
  return `${enteros} camiones${medio ? ' y medio' : ''}`;
}
