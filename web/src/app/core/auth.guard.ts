import { inject } from '@angular/core';
import { CanActivateFn, CanMatchFn, RedirectFunction, Router } from '@angular/router';
import { map } from 'rxjs';
import { AuthService } from './auth.service';
import { ModuloPersonal, modulosDisponibles, seccionesAnterioresAtencion, seccionesAnterioresMop, seccionesAnterioresTesoreria } from './modulos';
import { secciones } from '../pages/flujo/flujo-menus';

export const moduloGuard: CanMatchFn = (route) => {
  const auth = inject(AuthService);
  const modulo = route.data?.['modulo'] as ModuloPersonal;
  return auth.comprobar().pipe(
    map((autenticado) => autenticado && modulosDisponibles(auth.sesion()?.roles ?? []).some((permitido) => permitido.ruta === modulo.ruta)),
  );
};

export const gestionAnterior: RedirectFunction = ({ queryParams }) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  const clave = typeof queryParams['seccion'] === 'string' ? queryParams['seccion'] : '';
  const accesoAnteriorAtencion = seccionesAnterioresAtencion.has(clave);
  const seccion = secciones.find((item) => item.clave === clave)
    ?? (accesoAnteriorAtencion ? secciones.find((item) => item.clave === 'seguimiento') : undefined);
  const parametros = seccion ? { seccion: clave } : {};

  return auth.comprobar().pipe(map((autenticado) => {
    if (!autenticado && seccion) {
      const retorno = router.serializeUrl(router.createUrlTree(['/gestion'], { queryParams: parametros }));
      return router.createUrlTree(['/acceso'], { queryParams: { retorno } });
    }
    if (auth.esCliente()) {
      return router.createUrlTree(['/portal/cuenta'], { queryParams: accesoAnteriorAtencion ? { seccion: 'mis-compras' } : parametros });
    }
    if (!seccion) return router.createUrlTree(['/acceso']);

    const roles = auth.sesion()?.roles ?? [];
    const compatibles = modulosDisponibles(roles).filter((modulo) =>
      seccion.roles.includes(modulo.rol) || (modulo.rol === 'administrador' && seccion.roles.length === 0),
    );
    const asignados = compatibles.filter((modulo) => roles.includes(modulo.rol));
    const disponibles = asignados.length ? asignados : compatibles;
    const rutaAnterior = clave === 'inventario' ? 'administracion' : clave === 'comprobantes-retiro' ? 'mop' : '';
    const destino = disponibles.find((modulo) => modulo.ruta === rutaAnterior)
      ?? disponibles.find((modulo) => modulo.seccionInicial === clave) ?? disponibles[0];
    if (!destino) return router.createUrlTree(['/acceso']);
    const seccionDestino = destino.rol === 'atencion_municipal' && accesoAnteriorAtencion ? 'tramites'
      : destino.rol === 'tesoreria' && seccionesAnterioresTesoreria.has(clave) ? 'tramites'
      : destino.rol === 'mop' && seccionesAnterioresMop.has(clave) ? 'comprobantes-retiro' : clave;
    return router.createUrlTree(['/' + destino.ruta], { queryParams: { seccion: seccionDestino } });
  }));
};

export const authGuard: CanActivateFn = (_route, state) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return auth.comprobar().pipe(
    map((autenticado) => {
      if (!autenticado) return router.createUrlTree(['/acceso'], { queryParams: { retorno: state.url } });
      return auth.esCliente() ? router.createUrlTree(['/portal/cuenta']) : true;
    }),
  );
};

export const retiroQrGuard: CanActivateFn = (_route, state) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return auth.comprobar().pipe(map((autenticado) => autenticado
    || router.createUrlTree(['/acceso'], { queryParams: { retorno: state.url } })));
};

export const portalGuard: CanActivateFn = (route, state) => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return auth.comprobar().pipe(
    map((autenticado) => {
      if (!autenticado) return router.createUrlTree(['/portal'], { queryParams: { retorno: state.url } });
      if (auth.tienePerfilCliente()) return true;
      return router.createUrlTree(['/gestion'], { queryParams: { seccion: route.queryParamMap.get('seccion') } });
    }),
  );
};

export const historicoGuard: CanActivateFn = () => {
  const auth = inject(AuthService);
  const router = inject(Router);
  return auth.comprobar().pipe(map((ok) => {
    if (!ok) return router.createUrlTree(['/acceso']);
    return auth.sesion()?.roles.some((rol) => rol === 'administrador' || rol === 'mop')
      || router.createUrlTree(['/acceso']);
  }));
};
