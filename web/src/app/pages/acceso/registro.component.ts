import { Location } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { AbstractControl, FormBuilder, ReactiveFormsModule, Validators } from '@angular/forms';
import { correoValido } from '../../shared/formato.directive';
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
          <div class="marca marca--presentacion"><span aria-hidden="true">A</span><strong>Control de Áridos</strong></div>
          <div class="presentacion__texto">
            <h1>Portal de áridos<br><em>de Rapa Nui</em></h1>
            <p>Crea tu cuenta para consultar tus trámites y seguir los retiros de material.</p>
          </div>
        </div>
      </section>
      <section class="panel-acceso" aria-labelledby="titulo-registro">
        <div class="formulario">
          <div class="marca marca--movil"><span aria-hidden="true">A</span><strong>Control de Áridos</strong></div>
          <div class="formulario__titulo">
            <h2 id="titulo-registro">{{ esConfirmacion ? 'Activa tu cuenta' : 'Crea tu cuenta' }}</h2>
            @if (resultado() === 'pendiente' && habilitado()) {
              @if (esConfirmacion) {
                <p>Elige la contraseña que usarás para entrar.</p>
              } @else if (modo() === 'directo') {
                <p>Ingresa tu nombre, correo y la contraseña que usarás para entrar.</p>
              } @else {
                <p>Te enviaremos un enlace para verificar tu correo.</p>
              }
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
            <form class="formulario-registro" [formGroup]="formulario" (ngSubmit)="esConfirmacion ? activar() : enviar()">
              @if (!esConfirmacion) {
                <label class="campo">
                  <span class="campo__etiqueta">Nombre completo</span>
                  <input type="text" formControlName="nombre" autocomplete="name" minlength="2" maxlength="255" required>
                </label>
                <label class="campo">
                  <span class="campo__etiqueta">Correo electrónico</span>
                  <input type="email" formControlName="correo" autocomplete="email" maxlength="254" required>
                </label>
              }
              @if (esConfirmacion || modo() === 'directo') {
                <div class="campo">
                  <label for="registro-contrasena">Contraseña</label>
                  <div class="control-clave">
                    <input id="registro-contrasena" [type]="mostrarClaves() ? 'text' : 'password'" formControlName="contrasena"
                      autocomplete="new-password" aria-describedby="requisito-clave" minlength="12" maxlength="256" required>
                    <button type="button" aria-controls="registro-contrasena registro-clave-repetida"
                      [attr.aria-label]="mostrarClaves() ? 'Ocultar contraseñas' : 'Mostrar contraseñas'"
                      (click)="mostrarClaves.set(!mostrarClaves())">{{ mostrarClaves() ? 'Ocultar' : 'Mostrar' }}</button>
                  </div>
                  <small id="requisito-clave">Usa al menos 12 caracteres.</small>
                </div>
                <label class="campo">
                  <span class="campo__etiqueta">Repite la contraseña</span>
                  <input id="registro-clave-repetida" [type]="mostrarClaves() ? 'text' : 'password'" formControlName="repetida"
                    autocomplete="new-password" maxlength="256" required>
                </label>
              }
              <button class="boton boton--principal" type="submit" [disabled]="guardando()">{{ textoBoton() }}</button>
            </form>
            @if (esConfirmacion) {
              <p class="ayuda"><button class="boton boton--texto" type="button" (click)="volverAlRegistro()" [disabled]="guardando()">Volver al registro</button></p>
            }
          } @else if (habilitado() === null) {
            <p role="status">Cargando registro…</p>
          } @else {
            <p class="alerta alerta--info">El registro en línea no está disponible. Puedes solicitar áridos en Atención municipal.</p>
          }
          @if (resultado() === 'activado') {
            <a class="boton boton--principal registro-listo" routerLink="/portal">Ingresar al portal</a>
          } @else {
            <p class="ayuda"><a routerLink="/portal">Volver al portal de clientes</a></p>
          }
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
  readonly modo = signal<'directo' | 'correo'>('correo');
  readonly guardando = signal(false);
  readonly mostrarClaves = signal(false);
  readonly error = signal('');
  readonly resultado = signal<'pendiente' | 'enviado' | 'activado'>('pendiente');
  readonly formulario = this.fb.nonNullable.group({
    nombre: ['', [Validators.required, Validators.minLength(2), Validators.maxLength(255)]],
    correo: ['', [Validators.required, Validators.email, Validators.maxLength(254), (c: AbstractControl) => !c.value || correoValido(c.value) ? null : { correo: true }]],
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
    const { nombre, correo, contrasena } = this.formulario.getRawValue();
    const { nombre: controlNombre, correo: controlCorreo } = this.formulario.controls;
    if (controlNombre.invalid || controlCorreo.invalid || nombre.trim().length < 2) {
      this.error.set('Escribe tu nombre y un correo electrónico válido.');
      return;
    }
    const directo = this.modo() === 'directo';
    if (directo && !this.validarContrasena()) return;
    const datos = { nombre: nombre.trim(), correo: correo.trim() };
    this.guardando.set(true);
    this.http.post('/api/auth/registro', directo ? { ...datos, contrasena } : datos).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.formulario.reset();
        this.mostrarClaves.set(false);
        this.resultado.set(directo ? 'activado' : 'enviado');
      },
      error: (err) => this.error.set(mensajeError(err, directo
        ? 'No se pudo crear la cuenta. Inténtalo nuevamente.'
        : 'No se pudo solicitar el enlace. Inténtalo nuevamente.')),
    });
  }

  activar(): void {
    if (this.guardando()) return;
    this.error.set('');
    if (!this.validarContrasena()) return;
    const contrasena = this.formulario.controls.contrasena.value;
    this.guardando.set(true);
    this.http.post('/api/auth/registro/confirmar', { token: this.token, contrasena }).pipe(
      takeUntilDestroyed(this.destroyRef),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.token = '';
        this.formulario.reset();
        this.mostrarClaves.set(false);
        this.resultado.set('activado');
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo activar la cuenta. Vuelve al registro para continuar.')),
    });
  }

  textoBoton(): string {
    if (this.esConfirmacion) return this.guardando() ? 'Activando…' : 'Activar mi cuenta';
    if (this.modo() === 'directo') return this.guardando() ? 'Creando…' : 'Crear mi cuenta';
    return this.guardando() ? 'Enviando…' : 'Enviar enlace de activación';
  }

  volverAlRegistro(): void {
    if (this.guardando()) return;
    this.token = '';
    this.esConfirmacion = false;
    this.error.set('');
    this.formulario.reset();
    this.mostrarClaves.set(false);
    this.comprobarHabilitacion();
  }

  private validarContrasena(): boolean {
    const { contrasena, repetida } = this.formulario.controls;
    if (contrasena.invalid || !contrasena.value.trim()) {
      this.error.set('Elige una contraseña de al menos 12 caracteres.');
      return false;
    }
    if (contrasena.value !== repetida.value) {
      this.error.set('Las contraseñas deben coincidir.');
      return false;
    }
    return true;
  }

  private comprobarHabilitacion(): void {
    this.habilitado.set(null);
    this.http.get<{ habilitado: boolean; modo?: 'directo' | 'correo' }>('/api/auth/registro').pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: ({ habilitado, modo }) => {
        this.modo.set(modo === 'directo' ? 'directo' : 'correo');
        this.habilitado.set(habilitado === true);
      },
      error: () => this.habilitado.set(false),
    });
  }
}
