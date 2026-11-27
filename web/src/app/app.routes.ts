import { Routes } from '@angular/router';
import { authGuard, historicoGuard, portalGuard } from './core/auth.guard';

export const routes: Routes = [
  {
    path: 'acceso',
    loadComponent: () => import('./pages/acceso/acceso.component').then((m) => m.AccesoComponent),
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
    loadComponent: () => import('./layout/app-shell.component').then((m) => m.AppShellComponent),
    children: [
      {
        path: '',
        loadComponent: () => import('./pages/flujo/flujo.component').then((m) => m.FlujoComponent),
      },
    ],
  },
  {
    path: '',
    canActivate: [authGuard],
    loadComponent: () => import('./layout/app-shell.component').then((m) => m.AppShellComponent),
    children: [
      { path: '', pathMatch: 'full', redirectTo: 'gestion' },
      {
        path: 'gestion',
        loadComponent: () => import('./pages/flujo/flujo.component').then((m) => m.FlujoComponent),
      },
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
      {
        path: 'catalogos',
        canActivate: [historicoGuard],
        loadComponent: () => import('./pages/catalogos/catalogos.component').then((m) => m.CatalogosComponent),
      },
    ],
  },
  { path: '**', redirectTo: 'gestion' },
];
