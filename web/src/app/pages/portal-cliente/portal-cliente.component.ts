import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { patronRutaRetiro } from '../../core/retiro-qr';
import { mensajeError } from '../../core/errores';

@Component({
  selector: 'app-portal-cliente',
  imports: [ReactiveFormsModule, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './portal-cliente.component.scss',
  template: `
    <header class="cabecera-portal">
      <div class="contenedor cabecera-portal__interior">
        <a class="marca-portal" routerLink="/portal">
          <span aria-hidden="true">A</span>
          Control de Áridos
        </a>
        @if (sesionPersonal()) {
          <a class="boton boton--secundario enlace-personal" routerLink="/acceso">Ir a mis módulos</a>
        } @else {
          <a class="boton boton--secundario enlace-personal" routerLink="/acceso">Acceso del personal</a>
        }
      </div>
    </header>

    <main class="contenedor contenido-portal">
      <section class="presentacion-portal" aria-labelledby="titulo-portal">
        <h1 id="titulo-portal">Compra áridos<br>en <em>Rapa Nui</em></h1>
        <p>Elige tus materiales, paga en línea y revisa cuándo puedes retirarlos.</p>
      </section>

      <section class="tarjeta tarjeta-acceso" aria-labelledby="titulo-acceso-cliente">
        <h2 id="titulo-acceso-cliente">Ingresar al portal</h2>
        <form [formGroup]="formulario" (ngSubmit)="ingresar()">
          @if (error()) {
            <p class="alerta alerta--error" role="alert">{{ error() }}</p>
          }
          <label class="campo">
            <span class="campo__etiqueta">Correo electrónico</span>
            <input type="email" formControlName="correo" autocomplete="username" maxlength="254" required>
            @if (formulario.controls.correo.touched && formulario.controls.correo.invalid) {
              <small class="error-campo">Escribe un correo válido.</small>
            }
          </label>
          <div class="campo">
            <label for="portal-contrasena">Contraseña</label>
            <div class="control-clave">
              <input id="portal-contrasena" [type]="mostrarClave() ? 'text' : 'password'" formControlName="contrasena"
                autocomplete="current-password" maxlength="256" required>
              <button type="button" aria-controls="portal-contrasena" [attr.aria-label]="mostrarClave() ? 'Ocultar contraseña' : 'Mostrar contraseña'"
                (click)="mostrarClave.set(!mostrarClave())">{{ mostrarClave() ? 'Ocultar' : 'Mostrar' }}</button>
            </div>
            @if (formulario.controls.contrasena.touched && formulario.controls.contrasena.invalid) {
              <small class="error-campo">Escribe tu contraseña.</small>
            }
          </div>
          <button class="boton boton--principal" type="submit" [disabled]="comprobandoSesion() || ingresando()">
            {{ ingresando() ? 'Ingresando…' : 'Ingresar' }}
          </button>
        </form>

        @if (registroHabilitado() === true) {
          <div class="opcion-registro">
            <p>¿Primera vez en el portal?</p>
            <a class="boton boton--secundario" routerLink="/registro">Crea una cuenta</a>
          </div>
        } @else if (registroHabilitado() === false) {
          <p class="opcion-registro texto-suave">
            Si aún no tienes cuenta, puedes solicitar áridos en la ventanilla de Atención municipal.
          </p>
        }
      </section>

      <section class="pasos-compra" aria-labelledby="titulo-compra">
        <h2 id="titulo-compra">Cómo comprar</h2>
        <ol>
          <li>
            <h3>Elige tus materiales</h3>
            <p>Escribe la cantidad que necesitas. El total se calcula automáticamente.</p>
          </li>
          <li>
            <h3>Paga en línea</h3>
            <p>Cuando se confirme el pago, recibirás por correo el comprobante y un código QR.</p>
          </li>
          <li>
            <h3>Retira tus áridos</h3>
            <p>Muestra el QR y tu cédula en el MOP. Lleva el comprobante timbrado y tu cédula a la planta.</p>
          </li>
        </ol>
      </section>
    </main>
  `,
})
export class PortalClienteComponent {
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly fb = inject(FormBuilder);
  private readonly router = inject(Router);
  private readonly ruta = inject(ActivatedRoute);
  private readonly destroyRef = inject(DestroyRef);

  readonly comprobandoSesion = signal(true);
  readonly ingresando = signal(false);
  readonly mostrarClave = signal(false);
  readonly error = signal('');
  readonly registroHabilitado = signal<boolean | null>(null);
  readonly sesionPersonal = computed(() =>
    this.auth.sesion()?.autenticado === true && !this.auth.tienePerfilCliente(),
  );
  readonly formulario = this.fb.nonNullable.group({
    correo: ['', [Validators.required, Validators.email]],
    contrasena: ['', Validators.required],
  });

  constructor() {
    this.auth.comprobar().pipe(
      takeUntilDestroyed(),
      finalize(() => this.comprobandoSesion.set(false)),
    ).subscribe((autenticado) => {
      if (autenticado && this.auth.tienePerfilCliente()) this.abrirCuenta();
    });

    this.http.get<{ habilitado: boolean }>('/api/auth/registro').pipe(takeUntilDestroyed()).subscribe({
      next: ({ habilitado }) => this.registroHabilitado.set(habilitado === true),
      error: () => this.registroHabilitado.set(false),
    });
  }

  ingresar(): void {
    if (this.ingresando() || this.comprobandoSesion()) return;
    this.error.set('');
    if (this.formulario.invalid) {
      this.formulario.markAllAsTouched();
      return;
    }

    const { correo, contrasena } = this.formulario.getRawValue();
    this.ingresando.set(true);
    this.auth.ingresar(correo.trim(), contrasena).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.ingresando.set(false)),
    ).subscribe({
      next: () => {
        if (this.auth.tienePerfilCliente()) {
          this.abrirCuenta();
        } else {
          void this.router.navigateByUrl('/acceso', { replaceUrl: true });
        }
      },
      error: (error) => this.error.set(mensajeError(error, 'Correo o contraseña incorrectos.')),
    });
  }

  private abrirCuenta(): void {
    const retorno = this.ruta.snapshot.queryParamMap.get('retorno') ?? '';
    const seccion = this.ruta.snapshot.queryParamMap.get('seccion');
    const destino = /^\/portal\/cuenta(?:[?#]|$)/.test(retorno) || patronRutaRetiro.test(retorno)
      ? retorno
      : this.router.createUrlTree(['/portal/cuenta'], { queryParams: { seccion } });
    void this.router.navigateByUrl(destino, { replaceUrl: true });
  }
}
