import { HttpErrorResponse } from '@angular/common/http';
import { ErrorApi } from './modelos';

/**
 * Mensajes para los errores técnicos: dicen qué pasó y qué hacer, sin palabras de sistema.
 * Los mensajes de reglas del trámite ya vienen escritos así desde el servidor.
 */
const mensajesPorCodigo: Record<string, string> = {
  sin_permiso: 'Tu usuario no puede hacer esto. Si crees que deberías poder, pide ayuda a quien administra el sistema.',
  json_invalido: 'Algo en el formulario no se pudo leer. Recarga la página y vuelve a intentarlo.',
  ruta_no_encontrada: 'Esta parte del sistema no existe. Recarga la página; si sigue igual, avisa a quien administra el sistema.',
  actualizacion_pendiente: 'El sistema está a medio actualizar. Avisa a quien administra el sistema para que termine la actualización.',
  error_interno: 'Algo falló de nuestro lado. No se guardó nada. Espera un momento y vuelve a intentarlo.',
  error_base_datos: 'Algo falló de nuestro lado. No se guardó nada. Espera un momento y vuelve a intentarlo.',
  no_encontrado: 'No encontramos lo que buscas. Puede que se haya anulado o que el número esté mal escrito.',
  registro_duplicado: 'Ese dato ya está registrado en otro lugar. Busca primero si ya existe antes de crearlo de nuevo.',
  referencia_invalida: 'Este registro está unido a otros datos y no se puede cambiar así. Actualiza la pantalla y revisa.',
  datos_invalidos: 'Algún dato no cumple las reglas. Revisa los campos marcados y vuelve a intentarlo.',
};

/** Palabras técnicas que no deben llegar a la pantalla tal cual. */
const textoTecnico = /\b(sql|mysql|json|null|undefined|nil|token|http|stack|panic|exception|constraint|foreign key|deadlock)\b/i;

export function mensajeError(error: unknown, alternativo = 'No pudimos completar lo que pediste. Vuelve a intentarlo.'): string {
  if (error instanceof HttpErrorResponse) {
    const cuerpo = error.error as ErrorApi | string | null;
    let mensaje = '';
    let codigo = '';
    if (typeof cuerpo === 'string' && cuerpo.trim() && !cuerpo.trimStart().startsWith('<')) mensaje = cuerpo.trim();
    if (cuerpo && typeof cuerpo === 'object') {
      if (typeof cuerpo.error === 'string') mensaje = cuerpo.error;
      else if (cuerpo.error && typeof cuerpo.error === 'object') {
        mensaje = cuerpo.error.mensaje ?? '';
        codigo = cuerpo.error.codigo ?? '';
      } else if (cuerpo.mensaje) mensaje = cuerpo.mensaje;
    }
    if (codigo && mensajesPorCodigo[codigo]) return mensajesPorCodigo[codigo];
    if (error.status === 0) return 'No hay conexión con el sistema. Revisa el internet o el Wi‑Fi y vuelve a intentarlo.';
    if (error.status >= 500) return mensajesPorCodigo['error_interno'];
    if (mensaje && !textoTecnico.test(mensaje)) return mensaje;
    if (error.status === 401) return 'Tu sesión terminó. Vuelve a entrar con tu usuario y clave.';
    if (error.status === 403) return mensajesPorCodigo['sin_permiso'];
    if (error.status === 404) return 'No encontramos lo que buscas. Puede que se haya borrado o que el número esté mal escrito.';
    if (error.status === 409) return 'Alguien cambió este registro mientras lo veías. Actualiza la pantalla y revisa antes de seguir.';
    if (error.status === 413) return 'El archivo es demasiado grande. Prueba con uno más liviano.';
    if (error.status === 429) return 'Hiciste muchas pruebas seguidas. Espera un minuto y vuelve a intentarlo.';
  }
  return alternativo;
}
