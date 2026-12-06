import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { correoValido } from '../../shared/formato.directive';

type ListaCorreos = {
  correos: string[];
  disponible: boolean;
};

@Component({
  selector: 'app-correos-copia',
  imports: [FormsModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="tarjeta tarjeta__contenido correos" aria-label="Destinatarios en copia" [attr.aria-busy]="ocupado()">
      @if (cargando()) {
        <p role="status">Cargando correos…</p>
      } @else {
        @if (error()) {
          <p class="alerta alerta--error" role="alert">{{ error() }}</p>
        }
        @if (aviso()) {
          <p class="alerta alerta--exito" role="status">{{ aviso() }}</p>
        }
        @if (!original()) {
          <button type="button" class="boton boton--secundario" (click)="cargar()">Reintentar</button>
        } @else {
          @if (!disponible()) {
            <p class="alerta alerta--info">La lista actual se puede consultar. Para editarla, aplica la migración de correos de compra.</p>
          }
          @if (disponible()) {
            <form class="agregar-correo" (ngSubmit)="agregar(campoCorreo)">
              <label class="campo">
                <span class="campo__etiqueta">Correo electrónico</span>
                <input #campoCorreo type="email" inputmode="email" name="correo" maxlength="254"
                  [ngModel]="nuevo()" (ngModelChange)="nuevo.set($event); errorCampo.set('')"
                  [attr.aria-describedby]="errorCampo() ? 'error-correo-copia' : null" [disabled]="guardando()"
                  placeholder="nombre@institucion.cl" autocomplete="off">
              </label>
              <button type="submit" class="boton boton--secundario" [disabled]="guardando() || !nuevo().trim()">Agregar correo</button>
            </form>
            @if (errorCampo()) {
              <p id="error-correo-copia" class="error-campo" role="alert">{{ errorCampo() }}</p>
            }
          }
          @if (correos().length) {
            <ul class="lista-correos">
              @for (correo of correos(); track correo) {
                <li>
                  <span>{{ correo }}</span>
                  @if (disponible()) {
                    <button type="button" class="boton boton--texto" [disabled]="guardando()"
                      [attr.aria-label]="'Quitar ' + correo" (click)="quitar(correo)">Quitar</button>
                  }
                </li>
              }
            </ul>
          } @else {
            <p>El comprobante se enviará al cliente. Puedes agregar correos para recibir una copia.</p>
          }
          @if (disponible()) {
            <div class="acciones">
              <button type="button" class="boton" [disabled]="ocupado() || !hayCambios()"
                (click)="guardar()">{{ guardando() ? 'Guardando…' : 'Guardar correos' }}</button>
              @if (hayCambios()) {
                <button type="button" class="boton boton--secundario" [disabled]="guardando()" (click)="cancelar()">Cancelar cambios</button>
              }
              @if (error()) {
                <button type="button" class="boton boton--texto" [disabled]="guardando()" (click)="cargar()">Recargar lista</button>
              }
            </div>
          }
        }
      }
    </section>
  `,
  styles: `
    .correos { display: grid; gap: .8rem; max-width: 48rem; }
    .correos p { margin: 0; }
    .agregar-correo { display: flex; flex-wrap: wrap; align-items: end; gap: .65rem; }
    .agregar-correo .campo { flex: 1 1 17rem; min-width: 0; }
    .lista-correos { list-style: none; margin: 0; padding: 0; border-block: 1px solid var(--borde); }
    .lista-correos li { display: flex; align-items: center; justify-content: space-between; gap: .6rem; padding: .25rem 0; }
    .lista-correos li + li { border-top: 1px solid var(--borde-suave); }
    .lista-correos span { overflow-wrap: anywhere; }
    .acciones { flex-wrap: wrap; }
  `,
})
export class CorreosCopiaComponent {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly ruta = '/api/administracion/correos-copia';
  readonly original = signal<string[] | null>(null);
  readonly correos = signal<string[]>([]);
  readonly nuevo = signal('');
  readonly disponible = signal(false);
  readonly cargando = signal(false);
  readonly guardando = signal(false);
  readonly error = signal('');
  readonly errorCampo = signal('');
  readonly aviso = signal('');
  readonly ocupado = computed(() => this.cargando() || this.guardando());
  readonly hayCambios = computed(() => {
    const base = this.original();
    const lista = this.correos();
    return !!base && (base.length !== lista.length || base.some((correo) => !lista.includes(correo)));
  });

  constructor() {
    this.cargar();
  }

  cargar(): void {
    if (this.ocupado()) return;
    this.cargando.set(true);
    this.error.set('');
    this.aviso.set('');
    this.http.get<ListaCorreos>(this.ruta)
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
        next: (lista) => this.aplicar(lista),
        error: (err) => this.error.set(mensajeError(err, 'No se pudieron cargar los correos.')),
      });
  }

  agregar(campo: HTMLInputElement): void {
    if (this.ocupado() || !this.disponible()) return;
    const correo = this.nuevo().trim().toLowerCase();
    this.aviso.set('');
    if (!correo || !campo.validity.valid || !correoValido(correo)) {
      this.errorCampo.set('Escribe un correo electrónico válido.');
    } else if (this.correos().includes(correo)) {
      this.errorCampo.set('Ese correo ya está en la lista.');
    } else {
      this.correos.update((lista) => [...lista, correo]);
      this.nuevo.set('');
      this.errorCampo.set('');
    }
    campo.focus();
  }

  quitar(correo: string): void {
    this.aviso.set('');
    this.correos.update((lista) => lista.filter((valor) => valor !== correo));
  }

  cancelar(): void {
    this.correos.set(this.original() ?? []);
    this.nuevo.set('');
    this.errorCampo.set('');
    this.error.set('');
  }

  guardar(): void {
    const anteriores = this.original();
    if (this.ocupado() || !this.disponible() || !this.hayCambios() || !anteriores) return;
    this.guardando.set(true);
    this.error.set('');
    this.aviso.set('');
    this.http.put<ListaCorreos>(this.ruta, { correos: this.correos(), anteriores })
      .pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.guardando.set(false))).subscribe({
        next: (lista) => {
          this.aplicar(lista);
          this.aviso.set('Correos de copia actualizados.');
        },
        error: (err) => this.error.set(mensajeError(err, 'No se pudieron guardar los correos.')),
      });
  }

  private aplicar(lista: ListaCorreos): void {
    this.original.set(lista.correos);
    this.correos.set(lista.correos);
    this.disponible.set(lista.disponible);
    this.nuevo.set('');
    this.errorCampo.set('');
  }
}
