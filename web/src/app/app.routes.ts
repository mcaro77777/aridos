import { inject } from '@angular/core';
import { Router, Routes } from '@angular/router';
import { authGuard, gestionAnterior, historicoGuard, moduloGuard, portalGuard, retiroQrGuard } from './core/auth.guard';
import { modulosPersonal } from './core/modulos';

const cargarAcceso = () => import('./pages/acceso/acceso.component').then((m) => m.AccesoComponent);
const cargarShell = () => import('./layout/app-shell.component').then((m) => m.AppShellComponent);
const cargarFlujo = () => import('./pages/flujo/flujo.component').then((m) => m.FlujoComponent);
const cargarEstadisticas = () => import('./pages/dashboard/estadisticas.component').then((m) => m.EstadisticasComponent);

const rutasPersonal: Routes = modulosPersonal.flatMap((modulo): Routes => [
  {
    path: modulo.ruta,
    title: `Control de Áridos | ${modulo.nombre}`,
    data: { modulo },
    canMatch: [moduloGuard],
    loadComponent: cargarShell,
    children: [{ path: '', pathMatch: 'full', loadComponent: modulo.ruta === 'estadisticas' ? cargarEstadisticas : cargarFlujo }],
  },
  {
    path: modulo.ruta,
    pathMatch: 'full',
    title: `Control de Áridos | Acceso a ${modulo.nombre}`,
    data: { modulo },
    loadComponent: cargarAcceso,
  },
]);

export const routes: Routes = [
  { path: '', pathMatch: 'full', redirectTo: 'acceso' },
  {
    path: 'acceso',
    loadComponent: cargarAcceso,
  },
  {
    path: 'registro',
    loadComponent: () => import('./pages/acceso/registro.component').then((m) => m.RegistroComponent),
  },
  {
    path: 'portal',
    pathMatch: 'full',
    loadComponent: () => import('./pages/portal-cliente/portal-cliente.component').then((m) => m.PortalClienteComponent),
  },
  {
    path: 'portal/cuenta',
    canActivate: [portalGuard],
    data: { portalCliente: true },
    loadComponent: cargarShell,
    children: [{ path: '', pathMatch: 'full', loadComponent: cargarFlujo }],
  },
  {
    path: 'como-funciona',
    title: 'Control de Áridos | ¿Cómo pedir áridos?',
    loadComponent: () => import('./pages/como-funciona/como-funciona.component').then((m) => m.ComoFuncionaComponent),
  },
  {
    path: 'pantalla',
    title: 'Control de Áridos | Dashboard MOP',
    loadComponent: () => import('./pages/dashboard/pantalla-dashboard.component').then((m) => m.PantallaDashboardComponent),
  },
  {
    path: 'seguimiento/:clave',
    title: 'Control de Áridos | ¿En qué va mi trámite?',
    loadComponent: () => import('./pages/seguimiento/seguimiento.component').then((m) => m.SeguimientoComponent),
  },
  {
    path: 'retiro/:token',
    title: 'Control de Áridos | Ficha de retiro',
    canActivate: [retiroQrGuard],
    data: { fichaRetiro: true },
    loadComponent: cargarShell,
    children: [{
      path: '', pathMatch: 'full',
      loadComponent: () => import('./pages/retiro-qr/ficha-retiro.component').then((m) => m.FichaRetiroComponent),
    }],
  },
  ...rutasPersonal,
  { path: 'gestion', pathMatch: 'full', redirectTo: gestionAnterior },
  // Catálogos se mantiene desde el módulo Administrador; la dirección antigua lleva ahí.
  { path: 'catalogos', pathMatch: 'full', redirectTo: () => inject(Router).createUrlTree(['/administracion'], { queryParams: { seccion: 'catalogos' } }) },
  {
    path: '',
    canActivate: [authGuard],
    loadComponent: cargarShell,
    children: [
      {
        path: 'resumen',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/resumen/resumen.component').then((m) => m.ResumenComponent),
      },
      {
        path: 'solicitudes',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/solicitudes/solicitudes.component').then((m) => m.SolicitudesComponent),
      },
      {
        path: 'solicitudes/nueva',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/solicitud-formulario/solicitud-formulario.component').then((m) => m.SolicitudFormularioComponent),
      },
      {
        path: 'solicitudes/:id/editar',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/solicitud-formulario/solicitud-formulario.component').then((m) => m.SolicitudFormularioComponent),
      },
      {
        path: 'solicitudes/:id',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/solicitud-detalle/solicitud-detalle.component').then((m) => m.SolicitudDetalleComponent),
      },
    ],
  },
  { path: '**', redirectTo: 'acceso' },
];
