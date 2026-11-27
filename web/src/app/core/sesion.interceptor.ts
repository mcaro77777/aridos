import { HttpErrorResponse, HttpInterceptorFn } from '@angular/common/http';
import { inject } from '@angular/core';
import { Router } from '@angular/router';
import { catchError, throwError } from 'rxjs';
import { AuthService } from './auth.service';

export const sesionInterceptor: HttpInterceptorFn = (request, next) => {
  const router = inject(Router);
  const auth = inject(AuthService);
  return next(request.clone({ withCredentials: true })).pipe(
    catchError((error: unknown) => {
      const autenticacion = request.url === '/api/auth/login' || request.url === '/api/auth/session'
        || request.url.startsWith('/api/auth/registro');
      if (error instanceof HttpErrorResponse && error.status === 401 && !autenticacion) {
        const retorno = router.url;
        const entrada = auth.esCliente() || /^\/portal\/cuenta(?:[/?#]|$)/.test(retorno) ? '/portal' : '/acceso';
        auth.limpiar();
        void router.navigate([entrada], { queryParams: { retorno } });
      }
      return throwError(() => error);
    }),
  );
};
