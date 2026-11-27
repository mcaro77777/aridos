import { Location } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';

@Component({
  selector: 'app-registro',
  imports: [ReactiveFormsModule, RouterLink],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrls: ['./acceso.component.scss', './registro.component.scss'],
  template: `
    <main class="acceso">
      <section class="presentacion" aria-label="Portal de clientes">
        <div class="presentacion__contenido">
          <h1>Compra de áridos<br><em>en Rapa Nui</em></h1>
          <p>Solicita una cotización, revisa tus pagos y consulta tus entregas desde el portal.</p>
        </div>
      </section>
      <section class="panel-acceso" aria-labelledby="titulo-registro">
        <div class="formulario">
          <div class="marca"><span>A</span><strong>Control de Áridos</strong></div>
          <div class="formulario__titulo">
            <h2 id="titulo-registro">{{ esConfirmacion ? 'Activa tu cuenta' : 'Crea tu cuenta' }}</h2>
            @if (resultado() === 'pendiente' && habilitado()) {
              <p>{{ esConfirmacion ? 'Elige la contraseña que usarás para entrar.' : 'Te enviaremos un enlace para verificar tu correo.' }}</p>
            }
          </div>
          @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
          @if (resultado() === 'enviado') {
            <div class="alerta alerta--info" role="status">
              Si podemos registrar tu correo, recibirás un enlace para activar tu cuenta. Revisa también la carpeta de correo no deseado.
            </div>
          } @else if (resultado() === 'activado') {
            <p class="alerta alerta--exito" role="status">Tu cuenta está activa. Ingresa con tu correo y la contraseña que elegiste.</p>
          } @else if (habilitado()) {
            @if (esConfirmacion) {
              <form class="formulario-registro" [formGroup]="confirmacion" (ngSubmit)="activar()">
                <label class="campo">
                  <span class="campo__etiqueta">Contraseña</span>
                  <input type="password" formControlName="contrasena" autocomplete="new-password" aria-describedby="requisito-clave"
                    minlength="12" maxlength="256" required>
                  <small id="requisito-clave">Usa al menos 12 caracteres.</small>
                </label>
                <label class="campo">
                  <span class="campo__etiqueta">Repite la contraseña</span>
                  <input type="password" formControlName="repetida" autocomplete="new-password" maxlength="256" required>
                </label>
                <button class="boton boton--acceso" type="submit" [disabled]="guardando()">{{ guardando() ? 'Activando…' : 'Activar mi cuenta' }}</button>
              </form>
              <p class="ayuda"><button class="boton boton--texto" type="button" (click)="nuevoEnlace()" [disabled]="guardando()">Solicitar otro enlace</button></p>
            } @else {
              <form class="formulario-registro" [formGroup]="solicitud" (ngSubmit)="enviar()">
                <label class="campo">
                  <span class="campo__etiqueta">Nombre completo</span>
                  <input type="text" formControlName="nombre" autocomplete="name" minlength="2" maxlength="255" required>
                </label>
                <label class="campo">
                  <span class="campo__etiqueta">Correo electrónico</span>
                  <input type="email" formControlName="correo" autocomplete="email" maxlength="254" required>
                </label>
                <button class="boton boton--acceso" type="submit" [disabled]="guardando()">{{ guardando() ? 'Enviando…' : 'Enviar enlace de activación' }}</button>
              </form>
            }
          } @else if (habilitado() === null) {
            <p role="status">Cargando registro…</p>
          } @else {
            <p class="alerta alerta--info">El registro en línea no está disponible. Puedes solicitar áridos en Atención municipal.</p>
          }
          <p class="ayuda"><a routerLink="/portal">{{ resultado() === 'activado' ? 'Ingresar al portal' : 'Volver al portal de clientes' }}</a></p>
        </div>
      </section>
    </main>
  `,
})
export class RegistroComponent {
  private readonly http = inject(HttpClient);
  private readonly fb = inject(FormBuilder);
  private readonly route = inject(ActivatedRoute);
  private readonly location = inject(Location);
  private readonly destroyRef = inject(DestroyRef);
  private token = this.route.snapshot.queryParamMap.get('token') ?? '';
  esConfirmacion = this.route.snapshot.queryParamMap.has('token');
  readonly habilitado = signal<boolean | null>(null);
  readonly guardando = signal(false);
  readonly error = signal('');
  readonly resultado = signal<'pendiente' | 'enviado' | 'activado'>('pendiente');
  readonly solicitud = this.fb.nonNullable.group({
    nombre: ['', [Validators.required, Validators.minLength(2), Validators.maxLength(255)]],
    correo: ['', [Validators.required, Validators.email, Validators.maxLength(254)]],
  });
  readonly confirmacion = this.fb.nonNullable.group({
    contrasena: ['', [Validators.required, Validators.minLength(12), Validators.maxLength(256)]],
    repetida: ['', Validators.required],
  });

  constructor() {
    if (this.esConfirmacion) {
      this.location.replaceState('/registro', '', this.location.getState());
      this.habilitado.set(true);
    } else {
      this.comprobarHabilitacion();
    }
  }

  enviar(): void {
    if (this.guardando() || !this.habilitado()) return;
    this.error.set('');
    const { nombre, correo } = this.solicitud.getRawValue();
    if (this.solicitud.invalid || nombre.trim().length < 2) {
      this.error.set('Escribe tu nombre y un correo electrónico válido.');
      return;
    }
    this.guardando.set(true);
    this.http.post('/api/auth/registro', { nombre: nombre.trim(), correo: correo.trim() }).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.solicitud.reset();
        this.resultado.set('enviado');
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo solicitar el enlace. Inténtalo nuevamente.')),
    });
  }

  activar(): void {
    if (this.guardando()) return;
    this.error.set('');
    const { contrasena, repetida } = this.confirmacion.getRawValue();
    if (this.confirmacion.controls.contrasena.invalid || !contrasena.trim()) {
      this.error.set('Elige una contraseña de al menos 12 caracteres.');
      return;
    }
    if (contrasena !== repetida) {
      this.error.set('Las contraseñas deben coincidir.');
      return;
    }
    this.guardando.set(true);
    this.http.post('/api/auth/registro/confirmar', { token: this.token, contrasena }).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.token = '';
        this.confirmacion.reset();
        this.resultado.set('activado');
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo activar la cuenta. Solicita un nuevo enlace.')),
    });
  }

  nuevoEnlace(): void {
    if (this.guardando()) return;
    this.token = '';
    this.esConfirmacion = false;
    this.error.set('');
    this.confirmacion.reset();
    this.comprobarHabilitacion();
  }

  private comprobarHabilitacion(): void {
    this.habilitado.set(null);
    this.http.get<{ habilitado: boolean }>('/api/auth/registro').pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: ({ habilitado }) => this.habilitado.set(habilitado === true),
      error: () => this.habilitado.set(false),
    });
  }
}
