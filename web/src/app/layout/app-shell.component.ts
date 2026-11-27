import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { AuthService } from '../core/auth.service';
import { ModuloPersonal, modulosDisponibles } from '../core/modulos';
import { IconoComponent } from '../shared/icono.component';

@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, IconoComponent],
  template: `
    <div class="shell" [class.shell--abierto]="menuAbierto()">
      <a class="saltar" href="#contenido">Saltar al contenido</a>
      <header class="barra-movil">
        <button class="boton-icono" type="button" (click)="alternarMenu()" aria-label="Abrir navegación"><app-icono nombre="menu" /></button>
        <a [routerLink]="inicio()" class="marca marca--movil" (click)="cerrarMenu()"><span class="marca__simbolo">A</span><span>{{ nombreArea() }}</span></a>
      </header>
      <aside class="lateral" aria-label="Navegación principal">
        <div class="lateral__cabecera">
          <a [routerLink]="inicio()" class="marca" (click)="cerrarMenu()">
            <span class="marca__simbolo">A</span><span><strong>Control de Áridos</strong><small>{{ nombreArea() }}</small></span>
          </a>
          <button class="boton-icono lateral__cerrar" type="button" (click)="cerrarMenu()" aria-label="Cerrar navegación"><app-icono nombre="cerrar" /></button>
        </div>
        <nav class="navegacion">
          @if (auth.esCliente()) {
            <a routerLink="/portal/cuenta" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="inicio" /><span>Mi portal</span></a>
          } @else {
            <span class="navegacion__etiqueta">Módulos</span>
            @for (item of modulos(); track item.ruta) {
              <a [routerLink]="['/', item.ruta]" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="catalogos" /><span>{{ item.nombre }}</span></a>
            }
          }
          @if (historico()) {
            <span class="navegacion__etiqueta">Histórico</span>
            <a routerLink="/resumen" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="inicio" /><span>Resumen</span></a>
            <a routerLink="/solicitudes" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="solicitudes" /><span>Solicitudes</span></a>
          }
          @if (catalogos()) {
            <span class="navegacion__etiqueta">Configuración</span>
            <a routerLink="/catalogos" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="catalogos" /><span>Catálogos</span></a>
          }
        </nav>
        <div class="usuario">
          <span class="usuario__avatar">{{ inicialUsuario() }}</span>
          <span class="usuario__datos"><strong>{{ auth.sesion()?.nombre || auth.sesion()?.usuario || 'Usuario' }}</strong><small>Sesión activa</small></span>
          <button class="boton-icono" type="button" (click)="salir()" aria-label="Cerrar sesión"><app-icono nombre="salir" /></button>
        </div>
      </aside>
      @if (menuAbierto()) { <button class="velo" type="button" (click)="cerrarMenu()" aria-label="Cerrar navegación"></button> }
      <main id="contenido" class="contenido" tabindex="-1"><router-outlet /></main>
    </div>
  `,
  styleUrl: './app-shell.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AppShellComponent {
  readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly modulo = inject(ActivatedRoute).snapshot.data['modulo'] as ModuloPersonal | undefined;
  readonly menuAbierto = signal(false);
  readonly modulos = computed(() => modulosDisponibles(this.auth.sesion()?.roles ?? []));
  readonly nombreArea = computed(() => this.modulo?.nombre ?? (this.auth.esCliente() ? 'Portal de clientes' : 'Gestión de áridos'));
  readonly historico = computed(() => {
    const roles = this.auth.sesion()?.roles ?? [];
    const rolModulo = this.modulo?.rol;
    return (!rolModulo || rolModulo === 'mop' || rolModulo === 'administrador')
      && (roles.includes('administrador') || roles.includes('mop'));
  });
  readonly catalogos = computed(() => (!this.modulo || this.modulo.rol === 'administrador')
    && this.auth.sesion()?.roles.includes('administrador') === true);
  inicio(): string {
    if (this.auth.esCliente()) return '/portal/cuenta';
    return this.modulo ? '/' + this.modulo.ruta : '/acceso';
  }
  inicialUsuario(): string { return (this.auth.sesion()?.nombre || this.auth.sesion()?.usuario || 'U').trim().charAt(0).toUpperCase(); }
  alternarMenu(): void { this.menuAbierto.update((valor) => !valor); }
  cerrarMenu(): void { this.menuAbierto.set(false); }
  salir(): void {
    const entrada = this.auth.esCliente() ? '/portal' : this.inicio();
    this.auth.salir().subscribe(() => void this.router.navigateByUrl(entrada, { onSameUrlNavigation: 'reload', replaceUrl: true }));
  }
}
