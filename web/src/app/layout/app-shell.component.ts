import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, Injector, signal, viewChild } from '@angular/core';
import { ActivatedRoute, Router, RouterLink, RouterLinkActive, RouterOutlet } from '@angular/router';
import { AuthService } from '../core/auth.service';
import { ModuloPersonal, modulosAsignados } from '../core/modulos';
import { BienvenidaComponent, recorridos } from '../shared/bienvenida.component';
import { IconoComponent } from '../shared/icono.component';

@Component({
  selector: 'app-shell',
  imports: [RouterOutlet, RouterLink, RouterLinkActive, IconoComponent, BienvenidaComponent],
  template: `
    <div class="shell" [class.shell--abierto]="menuAbierto()" (keydown.escape)="cerrarMenu(true)">
      <a class="saltar" href="#contenido" [attr.tabindex]="menuAbierto() ? -1 : null">Saltar al contenido</a>
      <aside class="lateral" id="menu-principal" aria-label="Menú de Áridos" [attr.role]="menuAbierto() ? 'dialog' : null" [attr.aria-modal]="menuAbierto() ? 'true' : null">
        <div class="lateral__cabecera">
          <a [routerLink]="inicio()" class="marca" (click)="cerrarMenu()">
            <span class="marca__simbolo" aria-hidden="true">A</span><strong>Control de Áridos</strong>
          </a>
          <button #cierreMenu class="boton-icono lateral__cerrar" type="button" (click)="cerrarMenu(true)" aria-label="Cerrar navegación"><app-icono nombre="cerrar" /></button>
        </div>
        <nav class="navegacion" aria-label="Navegación principal">
          @if (enPortal) {
            <a routerLink="/portal/cuenta" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="inicio" /><span>Mi portal</span></a>
            @if (modulos().length) {
              <a routerLink="/acceso" (click)="cerrarMenu()"><app-icono nombre="catalogos" /><span>Ir a mis módulos</span></a>
            }
          } @else {
            <span class="navegacion__etiqueta">Módulos</span>
            @for (item of modulos(); track item.ruta) {
              <a [routerLink]="['/', item.ruta]" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono [nombre]="iconosModulos[item.ruta] ?? 'catalogos'" /><span>{{ item.nombre }}</span></a>
            }
            @if (auth.tienePerfilCliente()) {
              <a routerLink="/portal/cuenta" (click)="cerrarMenu()"><app-icono nombre="inicio" /><span>Ir a mi portal</span></a>
            }
          }
          @if (catalogos()) {
            <span class="navegacion__etiqueta">Configuración</span>
            <a routerLink="/catalogos" routerLinkActive="activo" ariaCurrentWhenActive="page" (click)="cerrarMenu()"><app-icono nombre="catalogos" /><span>Catálogos</span></a>
          }
        </nav>
        @if (areaRecorrido) {
          <button class="como-funciona" type="button" (click)="cerrarMenu(); verRecorrido.set(true)"><span aria-hidden="true">?</span> ¿Cómo funciona?</button>
        }
        <div class="usuario">
          <span class="usuario__avatar" aria-hidden="true">{{ inicialUsuario() }}</span>
          <span class="usuario__datos">
            <strong>{{ auth.sesion()?.nombre || auth.sesion()?.usuario || 'Usuario' }}</strong>
            <small class="usuario__perfiles">{{ enPortal ? 'Cuenta de cliente' : perfilesSesion() ? 'Perfiles: ' + perfilesSesion() : 'Sesión activa' }}</small>
          </span>
          <button class="boton-icono" type="button" (click)="salir()" aria-label="Cerrar sesión" title="Cerrar sesión"><app-icono nombre="salir" /></button>
        </div>
      </aside>
      @if (menuAbierto()) { <button class="velo" type="button" (click)="cerrarMenu(true)" tabindex="-1" aria-hidden="true"></button> }
      <div class="espacio" [attr.inert]="menuAbierto() ? '' : null">
        <header class="barra-superior barra-movil">
          <button #aperturaMenu class="boton-icono barra-superior__menu" type="button" (click)="abrirMenu()" aria-label="Abrir navegación" [attr.aria-expanded]="menuAbierto()" aria-controls="menu-principal"><app-icono nombre="menu" /></button>
          <a [routerLink]="inicio()" class="barra-superior__area">{{ nombreArea }}</a>
          @if (areaRecorrido) { <button class="boton-icono" type="button" (click)="verRecorrido.set(true)" aria-label="¿Cómo funciona?" title="¿Cómo funciona?"><strong aria-hidden="true">?</strong></button> }
          <span class="usuario__avatar barra-superior__avatar" aria-hidden="true">{{ inicialUsuario() }}</span>
        </header>
        <main #contenido id="contenido" class="contenido" tabindex="-1"><router-outlet /></main>
      </div>
    </div>
    @if (verRecorrido()) { <app-bienvenida [area]="areaRecorrido" (cerrar)="cerrarRecorrido()" /> }
  `,
  styleUrl: './app-shell.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AppShellComponent {
  readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly injector = inject(Injector);
  private readonly datosRuta = inject(ActivatedRoute).snapshot.data;
  private readonly modulo = this.datosRuta['modulo'] as ModuloPersonal | undefined;
  readonly enPortal = this.datosRuta['portalCliente'] === true || (this.datosRuta['fichaRetiro'] === true && this.auth.esCliente());
  private readonly aperturaMenu = viewChild<ElementRef<HTMLButtonElement>>('aperturaMenu');
  private readonly cierreMenu = viewChild<ElementRef<HTMLButtonElement>>('cierreMenu');
  private readonly contenido = viewChild<ElementRef<HTMLElement>>('contenido');
  readonly menuAbierto = signal(false);
  readonly iconosModulos: Record<string, string> = {
    atencion: 'solicitudes', tesoreria: 'cheque', chancadora: 'camion', mop: 'inicio', administracion: 'catalogos',
  };
  readonly modulos = computed(() => modulosAsignados(this.auth.sesion()?.roles ?? []));
  readonly nombreArea = this.modulo?.nombre ?? (this.enPortal ? 'Portal de clientes' : 'Gestión de áridos');
  readonly perfilesSesion = computed(() => {
    const etiquetas: Record<string, string> = {
      administrador: 'Administrador', cliente: 'Cliente', atencion_municipal: 'Atención municipal',
      tesoreria: 'Tesorería', operador_chancadora: 'Operador de chancadora', mop: 'MOP',
    };
    return (this.auth.sesion()?.roles ?? []).map((rol) => etiquetas[rol] ?? rol).join(', ');
  });
  /** Recorrido de bienvenida de esta oficina; se muestra solo la primera vez en este equipo. */
  readonly areaRecorrido = (() => {
    const area = this.modulo?.ruta ?? (this.enPortal ? 'portal' : '');
    return recorridos[area] ? area : '';
  })();
  readonly verRecorrido = signal(false);
  readonly catalogos = computed(() => !this.enPortal && this.auth.sesion()?.roles.includes('administrador') === true);

  constructor() {
    const vistaMovil = window.matchMedia('(max-width: 900px)');
    const cerrarAlAmpliar = () => { if (!vistaMovil.matches) this.cerrarMenu(); };
    vistaMovil.addEventListener('change', cerrarAlAmpliar);
    inject(DestroyRef).onDestroy(() => vistaMovil.removeEventListener('change', cerrarAlAmpliar));
    if (this.areaRecorrido && !this.recorridoVisto()) this.verRecorrido.set(true);
  }

  private claveRecorrido(): string {
    return `aridos.recorrido.${this.areaRecorrido}.${this.auth.sesion()?.usuario ?? ''}`;
  }

  private recorridoVisto(): boolean {
    try { return localStorage.getItem(this.claveRecorrido()) === '1'; } catch { return true; }
  }

  cerrarRecorrido(): void {
    this.verRecorrido.set(false);
    try { localStorage.setItem(this.claveRecorrido(), '1'); } catch { /* Sin almacenamiento local, se vuelve a mostrar. */ }
  }

  inicio(): string {
    if (this.enPortal) return '/portal/cuenta';
    return this.modulo ? '/' + this.modulo.ruta : '/acceso';
  }
  inicialUsuario(): string { return (this.auth.sesion()?.nombre || this.auth.sesion()?.usuario || 'U').trim().charAt(0).toUpperCase(); }

  abrirMenu(): void {
    this.menuAbierto.set(true);
    afterNextRender(() => this.cierreMenu()?.nativeElement.focus({ preventScroll: true }), { injector: this.injector });
  }

  cerrarMenu(restaurarFoco = false): void {
    if (!this.menuAbierto()) return;
    this.menuAbierto.set(false);
    afterNextRender(() => {
      const destino = restaurarFoco ? this.aperturaMenu() : this.contenido();
      destino?.nativeElement.focus({ preventScroll: true });
    }, { injector: this.injector });
  }

  salir(): void {
    const entrada = this.enPortal ? '/portal' : this.inicio();
    this.auth.salir().subscribe(() => void this.router.navigateByUrl(entrada, { onSameUrlNavigation: 'reload', replaceUrl: true }));
  }
}
