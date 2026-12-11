import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, PRIMARY_OUTLET, Router, RouterLink, UrlTree } from '@angular/router';
import { finalize } from 'rxjs';
import { IconoComponent } from '../../shared/icono.component';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { ModuloPersonal, modulosAsignados, modulosDisponibles, modulosPropios } from '../../core/modulos';
import { patronRutaRetiro } from '../../core/retiro-qr';

@Component({
  selector: 'app-acceso',
  imports: [ReactiveFormsModule, RouterLink, IconoComponent],
  template: `
    <main class="acceso">
      <section class="presentacion" aria-labelledby="titulo-presentacion">
        <div class="presentacion__contenido">
          <div class="marca marca--presentacion"><span aria-hidden="true">A</span><strong>Control de Áridos</strong></div>
          <div class="presentacion__texto">
            <h1 id="titulo-presentacion">Gestión de áridos<br><em>en Rapa Nui</em></h1>
            <p>Gestiona solicitudes, pagos y despachos desde tu módulo de trabajo.</p>
          </div>
        </div>
      </section>
      <section class="panel-acceso" aria-labelledby="titulo-acceso">
        <div class="formulario">
          <img class="logo-mop" src="logo-mop-horizontal.png" alt="Ministerio de Obras Públicas" width="646" height="216" />
          <div class="marca marca--movil"><span aria-hidden="true">A</span><strong>Control de Áridos</strong></div>
          @if (error()) { <div class="alerta alerta--error" role="alert">{{ error() }}</div> }
          @if (comprobandoSesion() || continuando()) {
            <div class="formulario__titulo">
              <h2 id="titulo-acceso">{{ modulo ? 'Acceso a ' + modulo.nombre : 'Acceso del personal' }}</h2>
              <p role="status">{{ continuando() ? 'Abriendo tu módulo…' : 'Comprobando tu sesión…' }}</p>
            </div>
          } @else if (sesionActiva()) {
            <div class="formulario__titulo">
              <h2 id="titulo-acceso">{{ modulo ? 'Acceso a ' + modulo.nombre : 'Elige un módulo' }}</h2>
              @if (modulo && esCliente()) {
                <p class="alerta alerta--info" role="status">Ingresaste con una cuenta de cliente. Para entrar a {{ modulo.nombre }}, cambia a una cuenta del personal con acceso a esta área.</p>
              } @else if (modulo) {
                <p class="alerta alerta--info">Este módulo requiere el perfil de {{ modulo.nombre }}.</p>
              } @else if (asignados().length) {
                <p>Selecciona el área en la que quieres trabajar.</p>
              }
              @if (!esCliente() && !asignados().length) {
                <p>Contacta a Administración para que asigne un perfil a tu cuenta.</p>
              }
            </div>
            @if (asignados().length) {
              <nav aria-label="Módulos de tu cuenta">
                <ul class="lista-modulos">
                  @for (area of asignados(); track area.ruta) {
                    <li>
                      <a class="enlace-modulo" [routerLink]="['/', area.ruta]">
                        <span class="enlace-modulo__icono"><app-icono [nombre]="area.icono" /></span>
                        <strong>{{ area.nombre }}</strong>
                        <span>{{ area.descripcion }}</span>
                      </a>
                    </li>
                  }
                </ul>
              </nav>
            }
            <button class="boton boton--secundario boton--acceso" type="button" (click)="cambiarCuenta()" [disabled]="guardando()">
              {{ guardando() ? 'Cerrando sesión…' : 'Cambiar de cuenta' }}
            </button>
          } @else {
            <div class="formulario__titulo">
              <small>Acceso del personal</small>
              <h2 id="titulo-acceso">{{ modulo ? 'Acceso a ' + modulo.nombre : 'Inicia sesión' }}</h2>
              <p>{{ retornoRetiro ? 'Ingresa para consultar la compra asociada al código QR.' : modulo ? modulo.descripcion : 'Ingresa tus credenciales para continuar.' }}</p>
            </div>
            <form class="formulario-ingreso" [formGroup]="formulario" (ngSubmit)="ingresar()">
              <div class="campo">
                <label for="usuario">Usuario o correo electrónico</label>
                <input id="usuario" type="text" formControlName="usuario" autocomplete="username"
                  [class.invalido]="enviado() && formulario.controls.usuario.invalid" />
                @if (enviado() && formulario.controls.usuario.invalid) { <small class="error-campo">Ingresa tu usuario o correo electrónico.</small> }
              </div>
              <div class="campo">
                <label for="contrasena">Contraseña</label>
                <div class="control-clave">
                  <input id="contrasena" [type]="mostrarClave() ? 'text' : 'password'" formControlName="contrasena"
                    autocomplete="current-password" [class.invalido]="enviado() && formulario.controls.contrasena.invalid" />
                  <button type="button" aria-controls="contrasena" [attr.aria-label]="mostrarClave() ? 'Ocultar contraseña' : 'Mostrar contraseña'"
                    (click)="mostrarClave.set(!mostrarClave())">{{ mostrarClave() ? 'Ocultar' : 'Mostrar' }}</button>
                </div>
                @if (enviado() && formulario.controls.contrasena.invalid) { <small class="error-campo">Ingresa tu contraseña.</small> }
              </div>
              <button class="boton boton--principal" type="submit" [disabled]="guardando()">{{ guardando() ? 'Ingresando…' : 'Ingresar al sistema' }}</button>
            </form>
          }
          @if (sesionActiva() && tienePerfilCliente()) {
            <p class="ayuda"><a routerLink="/portal/cuenta">Ir a mi portal</a></p>
          } @else if (mostrarEnlacePortal) {
            <p class="ayuda">¿Quieres consultar tus áridos? <a routerLink="/portal" [queryParams]="retornoRetiro ? { retorno: retornoRetiro } : null">Portal de clientes</a></p>
          }
        </div>
      </section>
    </main>
  `,
  styleUrl: './acceso.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AccesoComponent {
  private readonly fb = inject(FormBuilder);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);
  private readonly destroyRef = inject(DestroyRef);
  // Oculto por ahora el enlace "¿Quieres consultar tus áridos? Portal de clientes".
  // Para volver a mostrarlo, cambiar a true. El portal y su ruta siguen activos.
  readonly mostrarEnlacePortal = false;
  readonly modulo = this.route.snapshot.data['modulo'] as ModuloPersonal | undefined;
  readonly retornoRetiro = this.retornoDeRetiro();
  readonly esCliente = this.auth.esCliente;
  readonly tienePerfilCliente = this.auth.tienePerfilCliente;
  readonly sesionActiva = computed(() => this.auth.sesion()?.autenticado === true);
  readonly asignados = computed(() => modulosAsignados(this.auth.sesion()?.roles ?? []));
  readonly comprobandoSesion = signal(true);
  readonly continuando = signal(false);
  readonly guardando = signal(false);
  readonly mostrarClave = signal(false);
  readonly enviado = signal(false);
  readonly error = signal('');
  readonly formulario = this.fb.nonNullable.group({ usuario: ['', Validators.required], contrasena: ['', Validators.required] });

  constructor() {
    this.auth.comprobar().pipe(
      takeUntilDestroyed(),
      finalize(() => this.comprobandoSesion.set(false)),
    ).subscribe((autenticado) => {
      if (autenticado) this.continuar();
    });
  }

  ingresar(): void {
    if (this.guardando()) return;
    this.enviado.set(true);
    this.error.set('');
    if (this.formulario.invalid) {
      this.formulario.markAllAsTouched();
      return;
    }
    this.guardando.set(true);
    const { usuario, contrasena } = this.formulario.getRawValue();
    this.auth.ingresar(usuario.trim(), contrasena).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.formulario.controls.contrasena.reset();
        this.mostrarClave.set(false);
        this.continuar();
      },
      error: (error) => this.error.set(mensajeError(error, 'Usuario o contraseña incorrectos.')),
    });
  }

  cambiarCuenta(): void {
    if (this.guardando()) return;
    this.guardando.set(true);
    this.auth.salir().pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe(() => {
      this.formulario.reset();
      this.mostrarClave.set(false);
      this.enviado.set(false);
      this.error.set('');
    });
  }

  private continuar(): void {
    const destino = this.destino();
    if (!destino) return;
    this.continuando.set(true);
    void this.router.navigateByUrl(destino, { replaceUrl: true, onSameUrlNavigation: 'reload' })
      .catch(() => this.error.set('No se pudo abrir el módulo. Elige un módulo para continuar.'))
      .finally(() => this.continuando.set(false));
  }

  private destino(): string | UrlTree | undefined {
    const modulo = this.modulo;
    if (!modulo && this.retornoRetiro) return this.retornoRetiro;
    if (this.esCliente()) return modulo ? undefined : '/portal/cuenta';

    const roles = this.auth.sesion()?.roles ?? [];
    const disponibles = modulosDisponibles(roles);
    if (modulo) {
      if (!disponibles.some((area) => area.ruta === modulo.ruta)) return undefined;
      const retorno = this.retornoPermitido([modulo], []);
      if (retorno) return retorno;
      const parametros = this.route.snapshot.queryParamMap;
      const seccion = parametros.get('seccion');
      return this.router.createUrlTree(['/', modulo.ruta], {
        queryParams: {
          seccion,
          folio: modulo.rol === 'mop' && seccion === 'venta-presencial' ? parametros.get('folio') : null,
          retiro: (modulo.rol === 'operador_chancadora' || modulo.rol === 'mop') && seccion === 'comprobantes-retiro' ? parametros.get('retiro') : null,
        },
      });
    }

    const retorno = this.retornoPermitido(disponibles, roles);
    if (retorno) return retorno;
    // Con un solo perfil se entra directo a su módulo; Estadísticas, que Ventas también ve, no cuenta para elegir.
    const propios = modulosPropios(roles);
    return propios.length === 1 ? '/' + propios[0].ruta : undefined;
  }

  private retornoDeRetiro(): string | undefined {
    const retorno = this.route.snapshot.queryParamMap.get('retorno') ?? '';
    return patronRutaRetiro.test(retorno) ? retorno : undefined;
  }

  private retornoPermitido(modulos: readonly ModuloPersonal[], roles: readonly string[]): UrlTree | undefined {
    const retorno = this.route.snapshot.queryParamMap.get('retorno') ?? '';
    if (!retorno.startsWith('/') || retorno.startsWith('//')) return undefined;

    const url = this.router.parseUrl(retorno);
    const rutaPrincipal = url.root.children[PRIMARY_OUTLET];
    if (!rutaPrincipal || Object.keys(url.root.children).length !== 1 || rutaPrincipal.hasChildren()
      || rutaPrincipal.segments.some((segmento) => Object.keys(segmento.parameters).length)) {
      return undefined;
    }

    const ruta = rutaPrincipal.segments.map((segmento) => segmento.path).join('/');
    if (modulos.some((area) => area.ruta === ruta) || (ruta === 'gestion' && roles.length)) return url;
    const historico = roles.includes('administrador') || roles.includes('mop');
    return historico && /^(?:resumen|catalogos|solicitudes(?:\/(?:nueva|[1-9]\d*(?:\/editar)?))?)$/.test(ruta)
      ? url
      : undefined;
  }
}
