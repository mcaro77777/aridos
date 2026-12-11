import { HttpClient } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, effect, ElementRef, inject, Injector, input, output, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { finalize, forkJoin, of, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';

export interface CuentaAcceso {
  id: number;
  nombre: string;
  correo: string;
}

export type OperacionCuenta = 'perfiles' | 'clave';

export interface CambioPerfiles {
  perfiles: string[];
  plantas: number[];
  confirmar_cambio_cliente: boolean;
}

interface AsignacionPerfiles {
  perfiles: string[];
  plantas: number[];
  vinculado_cliente: boolean;
  puede_editar: boolean;
}

interface OpcionPerfil { codigo: string; nombre: string }
interface OpcionPlanta { id: number; nombre: string }
interface Opciones<T> { filas: T[] }

const longitudClave = { minima: 12, maxima: 256 };

@Component({
  selector: 'app-acceso-cuenta',
  imports: [FormsModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <form id="editor-acceso-cuenta" class="tarjeta editor-perfiles" aria-labelledby="titulo-acceso-cuenta" (ngSubmit)="guardar()">
      <h2 id="titulo-acceso-cuenta" #titulo tabindex="-1">{{ cambiaClave() ? 'Cambiar contraseña' : 'Editar perfiles' }}</h2>
      <p class="editor-perfiles__cuenta"><strong>{{ cuenta().nombre }}</strong> <span>{{ cuenta().correo }}</span></p>

      @if (cargando()) { <p role="status">Cargando datos de la cuenta…</p> }
      @if (errorCarga()) {
        <p class="alerta alerta--error" role="alert">{{ errorCarga() }}</p>
        <button class="boton boton--texto" type="button" (click)="cargar(cuenta().id, operacion())">Reintentar</button>
      }
      @if (asignacion(); as actual) {
        @if (!actual.puede_editar) {
          <p class="alerta alerta--info">Para editar esta cuenta, inicia sesión como administrador.</p>
        } @else if (cambiaClave()) {
          <div class="rejilla-formulario">
            <label class="campo">
              <span class="campo__etiqueta">Nueva contraseña</span>
              <input name="clave" [type]="mostrarClave() ? 'text' : 'password'" autocomplete="new-password"
                [ngModel]="clave()" (ngModelChange)="clave.set($event)" [disabled]="guardando()"
                [minlength]="longitudClave.minima" [maxlength]="longitudClave.maxima" aria-describedby="ayuda-clave-cuenta" required>
            </label>
            <label class="campo">
              <span class="campo__etiqueta">Confirmar contraseña</span>
              <input name="confirmacion" [type]="mostrarClave() ? 'text' : 'password'" autocomplete="new-password"
                [ngModel]="confirmacionClave()" (ngModelChange)="confirmacionClave.set($event)" [disabled]="guardando()"
                [maxlength]="longitudClave.maxima" [attr.aria-invalid]="clavesDistintas() || null"
                [attr.aria-describedby]="clavesDistintas() ? 'error-confirmacion-clave' : null" required>
            </label>
          </div>
          <p id="ayuda-clave-cuenta" class="ayuda-clave">Usa al menos {{ longitudClave.minima }} caracteres.</p>
          @if (claveMuyLarga()) { <p class="error-campo" role="alert">Reduce el largo de la contraseña.</p> }
          @if (clavesDistintas()) { <p id="error-confirmacion-clave" class="error-campo" role="alert">Las contraseñas deben coincidir.</p> }
          <label class="verificar-cuenta">
            <input type="checkbox" #visible [checked]="mostrarClave()" [disabled]="guardando()" (change)="mostrarClave.set(visible.checked)">
            Mostrar contraseñas
          </label>
          <p class="alerta alerta--info">{{ cuentaPropia() ? 'Al guardar, tendrás que volver a iniciar sesión.' : 'Al guardar, se cerrarán las sesiones abiertas de esta cuenta.' }}</p>
        } @else {
          <fieldset class="seleccion-perfiles" [disabled]="ocupado()">
            <legend>Perfiles de la cuenta</legend>
            <p>Marca los perfiles que quieres agregar y desmarca los que quieras quitar.</p>
            <div class="opciones-perfiles">
              @for (rol of roles(); track rol.codigo) {
                <label class="opcion-perfil" [class.seleccionada]="perfiles().includes(rol.codigo)">
                  <input type="checkbox" #perfil [checked]="perfiles().includes(rol.codigo)"
                    [disabled]="cuentaPropia() && rol.codigo === 'administrador'"
                    (change)="alternarPerfil(rol.codigo, perfil.checked)">
                  {{ rol.nombre }}
                </label>
              }
            </div>
          </fieldset>
          @if (perfiles().includes('cliente') && !actual.vinculado_cliente && !actual.perfiles.includes('cliente')) {
            <p class="ayuda-clave">Se creará una ficha para que esta cuenta pueda consultar sus trámites en el portal.</p>
          }
          @if (permitePlantas()) {
            <fieldset class="seleccion-perfiles" [disabled]="ocupado()">
              <legend>Plantas asignadas</legend>
              @if (plantas().length) {
                <p>{{ requierePlantas() ? 'Selecciona al menos una planta para el operador.' : 'Selecciona las plantas donde esta cuenta de Ventas (MOP) podrá gestionar stock y autorizar retiros.' }}</p>
                <div class="opciones-perfiles">
                  @for (planta of plantas(); track planta.id) {
                    <label class="opcion-perfil" [class.seleccionada]="seleccionPlantas().includes(planta.id)">
                      <input type="checkbox" #seleccionada [checked]="seleccionPlantas().includes(planta.id)"
                        (change)="alternarPlanta(planta.id, seleccionada.checked)">
                      {{ planta.nombre }}
                    </label>
                  }
                </div>
              } @else {
                <p>Todavía no hay plantas activas.</p>
                @if (nuevaPlanta(); as planta) {
                  <div class="registro-planta">
                    <div class="rejilla-formulario">
                      <label class="campo">
                        <span class="campo__etiqueta">Nombre de la planta</span>
                        <input #nombrePlanta name="nombrePlanta" [ngModel]="planta.nombre" maxlength="160"
                          (ngModelChange)="editarNuevaPlanta('nombre', $event)"
                          (keydown.enter)="$event.preventDefault(); registrarPlanta()">
                      </label>
                      <label class="campo">
                        <span class="campo__etiqueta">Código de la planta</span>
                        <input name="codigoPlanta" [ngModel]="planta.codigo" maxlength="32" placeholder="Ej. CH-01"
                          (ngModelChange)="editarNuevaPlanta('codigo', $event)"
                          (keydown.enter)="$event.preventDefault(); registrarPlanta()">
                      </label>
                    </div>
                    <div class="acciones">
                      <button class="boton boton--secundario" type="button" (click)="registrarPlanta()"
                        [disabled]="!puedeRegistrarPlanta()">{{ registrandoPlanta() ? 'Registrando…' : 'Registrar y seleccionar' }}</button>
                      <button class="boton boton--texto" type="button" (click)="nuevaPlanta.set(null)">Cancelar alta</button>
                    </div>
                    @if (errorPlanta()) { <p class="error-campo" role="alert">{{ errorPlanta() }}</p> }
                  </div>
                } @else {
                  <button class="boton boton--secundario" type="button" (click)="abrirRegistroPlanta()">Registrar planta</button>
                }
              }
              @if (plantaRegistrada()) { <p role="status">Planta registrada. Pulsa Guardar perfiles para asignarla.</p> }
              @if (plantasInactivas()) { <p>Las plantas inactivas se quitarán al guardar.</p> }
            </fieldset>
          }
          @if (requiereConfirmarIdentidad()) {
            <label class="verificar-cuenta">
              <input type="checkbox" #verificada [checked]="confirmado()" [disabled]="ocupado()" (change)="confirmado.set(verificada.checked)">
              Verifiqué la identidad de la persona y que esta cuenta le pertenece.
            </label>
          }
          @if (cuentaPropia() && hayCambios()) {
            <p class="alerta alerta--info">Al guardar tus cambios, tendrás que volver a iniciar sesión.</p>
          }
        }
        @if (errorEnvio()) { <p class="alerta alerta--error" role="alert">{{ errorEnvio() }}</p> }
      }
      <div class="acciones editor-perfiles__acciones">
        @if (asignacion()?.puede_editar) {
          <button class="boton" type="submit" [disabled]="!puedeGuardar()">
            {{ guardando() ? 'Guardando…' : cambiaClave() ? 'Guardar contraseña' : 'Guardar perfiles' }}
          </button>
        }
        <button class="boton boton--secundario" type="button" [disabled]="ocupado()" (click)="cancelar.emit()">
          {{ asignacion()?.puede_editar ? 'Cancelar' : 'Cerrar' }}
        </button>
      </div>
    </form>
  `,
  styleUrl: './acceso-cuenta.component.scss',
})
export class AccesoCuentaComponent {
  private readonly http = inject(HttpClient);
  private readonly inyector = inject(Injector);
  private readonly titulo = viewChild<ElementRef<HTMLElement>>('titulo');
  private readonly nombrePlanta = viewChild<ElementRef<HTMLInputElement>>('nombrePlanta');
  private carga?: Subscription;
  private altaPlanta?: Subscription;
  readonly roles = signal<OpcionPerfil[]>([]);
  readonly cuenta = input.required<CuentaAcceso>();
  readonly operacion = input.required<OperacionCuenta>();
  readonly cuentaPropia = input(false);
  readonly guardando = input(false);
  readonly errorEnvio = input('');
  readonly enviarPerfiles = output<CambioPerfiles>();
  readonly enviarClave = output<string>();
  readonly cancelar = output<void>();
  readonly asignacion = signal<AsignacionPerfiles | null>(null);
  readonly perfiles = signal<string[]>([]);
  readonly plantas = signal<OpcionPlanta[]>([]);
  readonly seleccionPlantas = signal<number[]>([]);
  readonly nuevaPlanta = signal<{ nombre: string; codigo: string } | null>(null);
  readonly registrandoPlanta = signal(false);
  readonly plantaRegistrada = signal(false);
  readonly errorPlanta = signal('');
  readonly confirmado = signal(false);
  readonly longitudClave = longitudClave;
  readonly clave = signal('');
  readonly confirmacionClave = signal('');
  readonly mostrarClave = signal(false);
  readonly cambiaClave = computed(() => this.operacion() === 'clave');
  readonly clavesDistintas = computed(() => Boolean(this.confirmacionClave()) && this.confirmacionClave() !== this.clave());
  readonly claveMuyLarga = computed(() => new TextEncoder().encode(this.clave()).length > longitudClave.maxima);
  readonly cargando = signal(false);
  readonly errorCarga = signal('');
  readonly requiereConfirmarIdentidad = computed(() => {
    const actuales = this.asignacion()?.perfiles ?? [];
    return actuales.includes('cliente') && this.perfiles().some((rol) => rol !== 'cliente' && !actuales.includes(rol));
  });
  readonly requierePlantas = computed(() => this.perfiles().includes('operador_chancadora'));
  readonly permitePlantas = computed(() => this.requierePlantas() || this.perfiles().includes('mop'));
  readonly ocupado = computed(() => this.guardando() || this.registrandoPlanta());
  readonly puedeRegistrarPlanta = computed(() => {
    const planta = this.nuevaPlanta();
    return !!planta?.nombre.trim() && !!planta.codigo.trim() && !this.ocupado();
  });
  readonly plantasInactivas = computed(() => this.asignacion()?.plantas.some((id) => !this.plantas().some((planta) => planta.id === id)));
  readonly hayCambios = computed(() => {
    const actual = this.asignacion();
    if (!actual) return false;
    const perfiles = this.perfiles();
    const plantas = this.permitePlantas() ? this.seleccionPlantas() : [];
    return perfiles.length !== actual.perfiles.length || actual.perfiles.some((rol) => !perfiles.includes(rol))
      || plantas.length !== actual.plantas.length || actual.plantas.some((planta) => !plantas.includes(planta));
  });
  readonly puedeGuardar = computed(() => {
    if (!this.asignacion()?.puede_editar || this.ocupado()) return false;
    if (this.cambiaClave()) {
      return this.clave().length >= longitudClave.minima && this.clave().trim().length > 0
        && this.clave() === this.confirmacionClave() && !this.claveMuyLarga();
    }
    return this.hayCambios() && this.perfiles().length > 0
      && (!this.requierePlantas() || this.seleccionPlantas().length > 0)
      && (!this.requiereConfirmarIdentidad() || this.confirmado());
  });

  constructor() {
    effect((limpiar) => {
      const id = this.cuenta().id;
      const operacion = this.operacion();
      untracked(() => this.cargar(id, operacion));
      limpiar(() => {
        this.carga?.unsubscribe();
        this.altaPlanta?.unsubscribe();
      });
    });
  }

  enfocar(): void { this.titulo()?.nativeElement.focus(); }

  cargar(id: number, operacion: OperacionCuenta): void {
    this.carga?.unsubscribe();
    this.asignacion.set(null);
    this.confirmado.set(false);
    this.nuevaPlanta.set(null);
    this.plantaRegistrada.set(false);
    this.errorPlanta.set('');
    this.clave.set('');
    this.confirmacionClave.set('');
    this.mostrarClave.set(false);
    this.errorCarga.set('');
    this.cargando.set(true);
    this.carga = forkJoin({
      asignacion: this.http.get<AsignacionPerfiles>(`/api/flujo/usuarios/${id}/perfiles`),
      roles: operacion === 'perfiles' ? this.http.get<Opciones<OpcionPerfil>>('/api/flujo/roles') : of({ filas: [] }),
      plantas: operacion === 'perfiles' ? this.http.get<Opciones<OpcionPlanta>>('/api/flujo/plantas') : of({ filas: [] }),
    }).subscribe({
      next: ({ asignacion, roles, plantas }) => {
        this.roles.set(roles.filas);
        this.plantas.set(plantas.filas);
        this.perfiles.set(asignacion.perfiles);
        this.seleccionPlantas.set(asignacion.plantas.filter((id) => plantas.filas.some((planta) => planta.id === id)));
        this.asignacion.set(asignacion);
        this.cargando.set(false);
      },
      error: (err) => {
        this.errorCarga.set(mensajeError(err, 'No se pudieron cargar los datos de esta cuenta.'));
        this.cargando.set(false);
      },
    });
  }

  alternarPerfil(codigo: string, marcado: boolean): void {
    this.perfiles.update((perfiles) => marcado ? [...perfiles, codigo] : perfiles.filter((rol) => rol !== codigo));
  }

  alternarPlanta(id: number, marcada: boolean): void {
    this.plantaRegistrada.set(false);
    this.seleccionPlantas.update((plantas) => marcada ? [...plantas, id] : plantas.filter((planta) => planta !== id));
  }

  abrirRegistroPlanta(): void {
    this.nuevaPlanta.set({ nombre: '', codigo: '' });
    this.errorPlanta.set('');
    afterNextRender(() => this.nombrePlanta()?.nativeElement.focus(), { injector: this.inyector });
  }

  editarNuevaPlanta(campo: 'nombre' | 'codigo', valor: string): void {
    this.nuevaPlanta.update((planta) => planta && { ...planta, [campo]: valor });
  }

  registrarPlanta(): void {
    const planta = this.nuevaPlanta();
    if (!planta || !this.puedeRegistrarPlanta() || !this.permitePlantas()) return;
    const nombre = planta.nombre.trim();
    this.errorPlanta.set('');
    this.registrandoPlanta.set(true);
    this.altaPlanta = this.http.post<{ resultado: number }>('/api/flujo/planta', {
      nombre, codigo: planta.codigo.trim(),
    }).pipe(finalize(() => this.registrandoPlanta.set(false))).subscribe({
      next: ({ resultado: id }) => {
        this.plantas.set([{ id, nombre }]);
        this.seleccionPlantas.set([id]);
        this.nuevaPlanta.set(null);
        this.plantaRegistrada.set(true);
      },
      error: (err) => this.errorPlanta.set(mensajeError(err, 'No se pudo registrar la planta.')),
    });
  }

  guardar(): void {
    if (!this.puedeGuardar()) return;
    if (this.cambiaClave()) {
      this.enviarClave.emit(this.clave());
      return;
    }
    this.enviarPerfiles.emit({
      perfiles: this.perfiles(),
      plantas: this.permitePlantas() ? this.seleccionPlantas() : [],
      confirmar_cambio_cliente: this.confirmado(),
    });
  }
}
