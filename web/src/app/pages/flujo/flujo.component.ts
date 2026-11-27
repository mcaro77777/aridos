import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { debounceTime, finalize, Subject, Subscription, switchMap } from 'rxjs';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { ModuloPersonal } from '../../core/modulos';
import { Accion, Campo, secciones, tiposCliente } from './flujo-menus';

type Valor = string | number | boolean | null;
type Fila = Record<string, Valor>;
type Datos = { columnas: string[]; filas: Fila[]; permiteCarga?: boolean };
type Linea = { material: number; cantidad: number; precio: number };

@Component({
  selector: 'app-flujo',
  imports: [FormsModule],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <header class="encabezado-pagina">
      <div>
        @if (modulo; as area) { <span class="nombre-area">{{ area.nombre }}</span> }
        <h1>{{ actual()?.titulo }}</h1><p>{{ actual()?.ayuda }}</p>
      </div>
    </header>
    <nav class="secciones" aria-label="Secciones del módulo">
      @for (item of disponibles(); track item.clave) {
        <button type="button" class="boton boton--secundario" [class.activa]="seccion() === item.clave"
          [attr.aria-current]="seccion() === item.clave ? 'page' : null" [disabled]="guardando()" (click)="abrir(item.clave)">{{ item.titulo }}</button>
      }
    </nav>
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    @if (aviso()) { <p class="alerta alerta--exito" role="status">{{ aviso() }}</p> }
    @if (actual(); as pantalla) {
      <div class="acciones barra">
        @for (accion of pantalla.acciones; track accion.clave) {
          @if (puede(accion.roles) && !accionesClienteFila.includes(accion.clave)) {
            <button class="boton" type="button" (click)="preparar(accion)" [disabled]="guardando()">{{ accion.titulo }}</button>
          }
        }
      </div>
      @if (accionActual(); as accion) {
        <form class="tarjeta formulario-flujo" (ngSubmit)="guardar()">
          <h2>{{ accion.titulo }}</h2>
          @if (clienteGestion; as ficha) {
            @if (accion.clave !== 'editar-cliente') { <p>{{ ficha['nombre'] }}</p> }
            @if (accion.clave === 'vincular-historial') {
              <label class="verificacion">
                <input type="checkbox" name="identidadVerificada" [(ngModel)]="identidadVerificada">
                Verifiqué la identidad de la persona y que esta ficha le corresponde.
              </label>
            }
          }
          @if (accion.clave === 'pedido' && !esVentanilla()) {
            @if (opciones()['clientes']?.length === 0) {
              <p class="alerta alerta--error" role="alert">No encontramos la ficha de tu cuenta. Pide ayuda a Atención municipal.</p>
            }
          }
          <div class="rejilla-formulario">
            @for (campo of accion.campos; track campo[0]) {
              @if (campoVisible(campo, accion)) {
              @if (campo[2] === 'clientes' && esVentanilla() && !altaCliente()) {
                <label class="campo">
                  <span class="campo__etiqueta">Buscar cliente existente</span>
                  <input name="busquedaCliente" placeholder="Escribe un nombre" [ngModel]="busquedaCliente" (ngModelChange)="buscarClientePedido($event)">
                </label>
              }
              <label class="campo">
                <span class="campo__etiqueta">{{ campo[1] }}</span>
                @if (campo[2].startsWith('multi:')) {
                  <select multiple [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]">
                    @for (opcion of opcionesCampo(campo, accion); track opcion.id) {
                      <option [ngValue]="opcion.id">{{ opcion.nombre }}</option>
                    }
                  </select>
                } @else if (esOpcion(campo[2])) {
                  <select [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]" (ngModelChange)="cambioCampo(campo, $event)">
                    <option [ngValue]="null">Selecciona</option>
                    @for (opcion of opcionesCampo(campo, accion); track opcion.id) {
                      <option [ngValue]="opcion.id">{{ opcion.nombre }}</option>
                    }
                  </select>
                } @else if (campo[2] === 'boolean') {
                  <input type="checkbox" [name]="campo[0]" [(ngModel)]="valores[campo[0]]">
                } @else {
                  <input [type]="campo[2]" [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]" [attr.min]="campo[2] === 'number' ? 0 : null"
                    [attr.minlength]="campo[2] === 'password' ? 12 : null" [attr.autocomplete]="campo[2] === 'password' ? 'new-password' : null"
                    [attr.maxlength]="campo[0] === 'nombre' && (accion.clave === 'cliente' || accion.clave === 'editar-cliente') ? 150 : null">
                }
              </label>
              }
            }
          </div>
          @if (accion.clave === 'pedido' && esVentanilla()) {
            @if (altaCliente()) {
              <fieldset class="alta-cliente">
                <legend>Registrar cliente</legend>
                <div class="rejilla-formulario">
                  <label class="campo"><span class="campo__etiqueta">Nombre o razón social</span>
                    <input name="clienteNuevoNombre" [(ngModel)]="clienteNuevoNombre" maxlength="150" required>
                  </label>
                  <label class="campo"><span class="campo__etiqueta">Tipo de cliente</span>
                    <select name="clienteNuevoTipo" [(ngModel)]="clienteNuevoTipo">
                      @for (tipo of tiposCliente; track tipo) {
                        <option [value]="tipo">{{ etiqueta(tipo) }}</option>
                      }
                    </select>
                  </label>
                </div>
                <button class="boton boton--texto" type="button" (click)="altaCliente.set(false)" [disabled]="guardando()">Elegir cliente existente</button>
              </fieldset>
            } @else {
              <button class="boton boton--texto" type="button" (click)="altaCliente.set(true)" [disabled]="guardando()">Registrar cliente nuevo</button>
            }
          }
          @if (accion.lineas; as modo) {
            <h3>{{ modo === 'comision' ? 'Pagos de la liquidación' : 'Materiales' }}</h3>
            @for (linea of lineas; track $index; let i = $index) {
              <div class="linea-flujo">
                <label class="campo"><span class="campo__etiqueta">{{ modo === 'comision' ? 'Pago confirmado' : 'Material' }}</span>
                  <select [name]="'material'+i" [(ngModel)]="linea.material" (ngModelChange)="elegirMaterial(linea, modo)" required>
                    <option [ngValue]="0">Selecciona</option>
                    @for (item of opcionesLinea(modo); track item.id) {
                      <option [ngValue]="item.id">{{ item.nombre }}</option>
                    }
                  </select>
                </label>
                @if (modo !== 'comision') {
                  <label class="campo"><span class="campo__etiqueta">Cantidad en m³</span>
                    <input type="number" [min]="modo === 'stock' ? null : 0.001" step="0.001" [name]="'cantidad'+i" [(ngModel)]="linea.cantidad" required>
                  </label>
                }
                @if (modo === 'precio' || modo === 'comision') {
                  <label class="campo"><span class="campo__etiqueta">{{ modo === 'comision' ? 'Comisión en pesos' : 'Precio por m³ en pesos' }}</span>
                    <input type="number" min="0" [name]="'precio'+i" [(ngModel)]="linea.precio" required>
                  </label>
                }
                @if (lineas.length > 1) {
                  <button class="boton boton--secundario" type="button" (click)="lineas.splice(i,1)">Quitar</button>
                }
              </div>
            }
            @if (modo !== 'stock') {
              <button class="boton boton--texto" type="button" (click)="agregarLinea()">{{ modo === 'comision' ? 'Agregar otro pago' : 'Agregar otro material' }}</button>
            }
          }
          <div class="acciones barra">
            <button class="boton" type="submit" [disabled]="!puedeGuardar(accion)">{{ guardando() ? 'Guardando…' : textoGuardar(accion) }}</button>
            <button class="boton boton--secundario" type="button" (click)="accionActual.set(null)" [disabled]="guardando()">Cancelar</button>
          </div>
        </form>
      }
      <section class="tarjeta">
        <div class="tarjeta__cabecera">
          <h2>Registros</h2>
          <div class="acciones filtros-flujo">
            @if (conPeriodo(pantalla.clave)) {
              <label>Desde <input type="date" [(ngModel)]="desde"></label>
              <label>Hasta <input type="date" [(ngModel)]="hasta"></label>
            }
            @if (filtraPendientes(pantalla.clave)) {
              <label><input type="checkbox" [ngModel]="soloPendientes" (ngModelChange)="cambiarFiltroPendientes($event)"> Solo pendientes</label>
            }
            @if (pantalla.clave === 'clientes') {
              <label>Buscar cliente <input type="search" placeholder="Nombre del cliente" [ngModel]="filtroClientes" (ngModelChange)="buscarClientes($event)"></label>
              @if (puede(['mop']) || puede([])) {
                <label><input type="checkbox" [ngModel]="mostrarInactivos" (ngModelChange)="cambiarFiltroInactivos($event)"> Mostrar inactivos</label>
              }
            }
            <button class="boton boton--secundario" type="button" (click)="cargar()">Actualizar</button>
            @if (pantalla.clave !== 'panel' && pantalla.clave !== 'clientes') {
              <a class="boton boton--secundario" [href]="enlaceCsv()">Exportar CSV</a>
            }
          </div>
        </div>
        @if (cargando()) { <p class="tarjeta__contenido" role="status">Cargando…</p> }
        @else if (!datos().filas.length) {
          <p class="tarjeta__contenido">{{ mensajeSinRegistros(pantalla.clave) }}</p>
        }
        @else {
          <div class="tabla-contenedor">
            <table class="tabla">
              <thead><tr>@for (col of datos().columnas; track col) { <th scope="col">{{ etiqueta(col) }}</th> }
                @if (tieneDetalle(pantalla.clave)) { <th scope="col">Detalle</th> }
                @if (pantalla.clave === 'clientes' && puede([])) { <th scope="col">Acciones</th> }
              </tr></thead>
              <tbody>
                @for (fila of datos().filas; track $index) {
                  <tr>
                    @for (col of datos().columnas; track col) { <td>{{ mostrar(fila[col],col) }}</td> }
                    @if (tieneDetalle(pantalla.clave)) { <td><button class="boton boton--texto" type="button" (click)="verDetalle(fila)">Ver detalle</button></td> }
                    @if (pantalla.clave === 'clientes' && puede([])) {
                      <td>
                        <div class="acciones acciones-cliente">
                          <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('editar-cliente', fila)">Editar</button>
                          @if (fila['activo'] && !fila['acceso_portal']) {
                            <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('habilitar-portal', fila)">Habilitar portal</button>
                            <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('vincular-historial', fila)">Vincular historial</button>
                          }
                          <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="cambiarEstadoCliente(fila)">{{ fila['activo'] ? 'Desactivar' : 'Activar' }}</button>
                        </div>
                      </td>
                    }
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </section>
      @if (detalle(); as ficha) {
        <section class="tarjeta ficha-flujo">
          <div class="tarjeta__cabecera"><h2>{{ ficha.titulo }}</h2><div class="acciones">
            @if (seccion() === 'cotizaciones' || seccion() === 'ordenes') {
              <button class="boton boton--secundario" type="button" (click)="imprimir()">Imprimir o guardar PDF</button>
            }
            @if (ficha.memo && puede(['atencion_municipal','tesoreria','mop'])) {
              <button class="boton boton--secundario" type="button" (click)="imprimirMemo(ficha.memo)">Imprimir memo</button>
            }
            <button class="boton boton--texto" type="button" (click)="detalle.set(null)">Cerrar</button>
          </div></div>
          <div class="tarjeta__contenido">
            @if (ficha.cliente) { <p>{{ ficha.cliente }}</p> }
            @if (ficha.monto) { <p><strong>Monto total {{ mostrar(ficha.monto,'monto_clp') }}</strong></p> }
            @if (ficha.instrucciones) { <p class="instrucciones">{{ ficha.instrucciones }}</p> }
            @if (seccion() === 'pagos') {
              <ul>
                @for (archivo of ficha.datos.filas; track archivo['id']) {
                  <li><a [href]="'/api/flujo/archivo/' + archivo['id']">{{ archivo['nombre_archivo'] }}</a></li>
                }
              </ul>
              @if (ficha.datos.permiteCarga && ficha.pagoPendiente && puede(['cliente', 'tesoreria'])) {
                <label class="campo">Adjuntar comprobante en PDF, PNG o JPG
                  <input type="file" accept=".pdf,.png,.jpg,.jpeg" (change)="adjuntar(ficha.id, $event)" [disabled]="guardando()">
                </label>
              }
            } @else {
            <div class="tabla-contenedor"><table class="tabla">
              <thead><tr>@for (col of ficha.datos.columnas; track col) { <th scope="col">{{ etiqueta(col) }}</th> }</tr></thead>
              <tbody>@for (fila of ficha.datos.filas; track $index) {
                <tr>@for (col of ficha.datos.columnas; track col) { <td>{{ mostrar(fila[col],col) }}</td> }</tr>
              }</tbody>
            </table></div>
            }
          </div>
        </section>
      }
    }
  `,
  styleUrl: './flujo.component.scss',
})
export class FlujoComponent {
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private readonly parametros = toSignal(this.ruta.queryParamMap, { initialValue: this.ruta.snapshot.queryParamMap });
  private readonly filtrarClientes = new Subject<void>();
  private readonly filtrarClientePedido = new Subject<void>();
  private peticionClientes?: Subscription;
  private peticionDatos?: Subscription;
  readonly modulo = (this.ruta.snapshot.data['modulo'] ?? this.ruta.parent?.snapshot.data['modulo']) as ModuloPersonal | undefined;
  readonly seccion = signal('');
  readonly disponibles = computed(() => {
    if (!this.modulo) return secciones.filter((s) => s.clave === 'historico-cliente'
      ? this.auth.esCliente()
      : this.puede(s.roles));
    const { rol, seccionInicial } = this.modulo;
    const permitidas = secciones.filter((s) => rol === 'administrador' ? s.roles.length === 0 : s.roles.includes(rol));
    const inicial = permitidas.find((s) => s.clave === seccionInicial);
    return inicial ? [inicial, ...permitidas.filter((s) => s !== inicial)] : permitidas;
  });
  readonly actual = computed(() => this.disponibles().find((s) => s.clave === this.seccion()));
  readonly datos = signal<Datos>({ columnas: [], filas: [] });
  readonly detalle = signal<{ id: number; titulo: string; cliente: string; instrucciones: string; monto: Valor; datos: Datos; pagoPendiente: boolean; memo: string } | null>(null);
  readonly accionActual = signal<Accion | null>(null);
  readonly error = signal('');
  readonly aviso = signal('');
  readonly guardando = signal(false);
  readonly cargando = signal(false);
  readonly opciones = signal<Record<string, Fila[]>>({});
  readonly altaCliente = signal(false);
  readonly tiposCliente = tiposCliente;
  readonly accionesClienteFila = ['editar-cliente', 'habilitar-portal', 'vincular-historial'];
  valores: Record<string, unknown> = {};
  lineas: Linea[] = [];
  desde = '';
  hasta = '';
  busquedaCliente = '';
  filtroClientes = '';
  mostrarInactivos = false;
  soloPendientes = false;
  clienteNuevoNombre = '';
  clienteNuevoTipo = 'persona';
  clienteGestion: Fila | null = null;
  identidadVerificada = false;

  constructor() {
    this.filtrarClientes.pipe(debounceTime(250), takeUntilDestroyed()).subscribe(() => {
      if (this.seccion() === 'clientes') this.cargar();
    });
    this.filtrarClientePedido.pipe(debounceTime(250), takeUntilDestroyed()).subscribe(() => {
      if (this.accionActual()?.clave === 'pedido' && this.esVentanilla()) this.cargarOpciones('clientes');
    });
    effect(() => {
      const permitidas = this.disponibles();
      const pedida = this.parametros().get('seccion');
      const destino = permitidas.find((s) => s.clave === pedida) ?? permitidas[0];
      if (destino && destino.clave !== this.seccion() && !this.guardando()) {
        untracked(() => this.seleccionarSeccion(destino.clave));
      }
    });
  }

  puede(roles: string[]): boolean {
    const propios = this.auth.sesion()?.roles ?? [];
    const admin = propios.includes('administrador');
    if (!this.modulo) return admin || roles.some((rol) => propios.includes(rol));
    const { rol } = this.modulo;
    if (roles.length === 0) return admin && (rol === 'administrador' || rol === 'atencion_municipal');
    return roles.includes(rol) && (admin || propios.includes(rol));
  }

  esVentanilla(): boolean {
    return this.puede(['atencion_municipal']);
  }

  buscarClientes(valor: string): void {
    this.filtroClientes = valor;
    this.filtrarClientes.next();
  }

  cambiarFiltroInactivos(valor: boolean): void {
    this.mostrarInactivos = valor;
    this.cargar();
  }

  filtraPendientes(clave: string): boolean {
    return clave === 'pedidos' && this.modulo?.rol === 'atencion_municipal'
      || clave === 'pagos' && this.modulo?.rol === 'tesoreria';
  }

  cambiarFiltroPendientes(valor: boolean): void {
    this.soloPendientes = valor;
    this.cargar();
  }

  mensajeSinRegistros(clave: string): string {
    if (clave === 'clientes' && this.filtroClientes) return 'No encontramos clientes con ese nombre.';
    if (this.filtraPendientes(clave) && this.soloPendientes) return 'No hay pendientes para mostrar.';
    return 'Aún no hay registros para mostrar.';
  }

  buscarClientePedido(valor: string): void {
    this.busquedaCliente = valor;
    this.filtrarClientePedido.next();
  }

  abrir(id: string): void {
    if (this.guardando()) return;
    if (id === this.seccion()) this.seleccionarSeccion(id);
    void this.router.navigate([], { relativeTo: this.ruta, queryParams: { seccion: id }, replaceUrl: true });
  }

  private seleccionarSeccion(id: string): void {
    this.seccion.set(id);
    this.accionActual.set(null);
    this.detalle.set(null);
    this.aviso.set('');
    this.desde = '';
    this.hasta = '';
    this.filtroClientes = '';
    this.mostrarInactivos = false;
    this.soloPendientes = this.filtraPendientes(id);
    this.cargar();
  }

  cargar(): void {
    const seccion = this.seccion();
    if (!seccion) return;
    this.error.set('');
    this.cargando.set(true);
    this.peticionDatos?.unsubscribe();
    this.peticionDatos = this.http.get<Datos>('/api/flujo/' + seccion, { params: this.filtros() }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (d) => { if (seccion === this.seccion()) { this.datos.set(d); this.cargando.set(false); } },
      error: (err) => {
        if (seccion !== this.seccion()) return;
        this.datos.set({ columnas: [], filas: [] });
        this.error.set(mensajeError(err, 'No se pudieron cargar los registros.'));
        this.cargando.set(false);
      },
    });
  }

  filtros(): HttpParams {
    const params = new HttpParams().set('desde', this.desde).set('hasta', this.hasta);
    if (this.filtraPendientes(this.seccion()) && this.soloPendientes) return params.set('pendientes', '1');
    if (this.seccion() !== 'clientes') return params;
    return params.set('buscar', this.filtroClientes.trim()).set('incluir_inactivos', this.mostrarInactivos ? '1' : '0');
  }

  conPeriodo(clave: string): boolean {
    return ['panel','pedidos','cotizaciones','ordenes','pagos','movimientos','viajes','abonos','rendiciones'].includes(clave);
  }

  enlaceCsv(): string {
    return '/api/flujo/' + this.seccion() + '?' + this.filtros().set('formato','csv').toString();
  }

  tieneDetalle(clave: string): boolean {
    return ['pedidos','cotizaciones','ordenes','pagos'].includes(clave);
  }

  verDetalle(fila: Fila): void {
    const seccion = this.seccion();
    const recursos: Record<string,string> = { pedidos:'pedido-lineas', cotizaciones:'cotizacion-lineas', ordenes:'orden-materiales', pagos:'comprobantes' };
    this.http.get<Datos>('/api/flujo/' + recursos[seccion] + '/' + fila['id']).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        if (seccion === this.seccion()) {
          this.detalle.set({ id: Number(fila['id']), titulo: String(fila['folio'] ?? 'Solicitud ' + fila['id']), cliente: String(fila['cliente'] ?? ''),
            instrucciones: String(fila['instrucciones_pago'] ?? ''), monto: fila['monto_clp'], datos,
            pagoPendiente: fila['estado'] === 'en_revision' && fila['canal'] === 'banco',
            memo: String(fila['numero_memo'] ?? '') });
        }
      },
      error: (error) => this.error.set(mensajeError(error, 'No se pudo abrir el detalle.')),
    });
  }

  imprimir(): void { window.print(); }

  imprimirMemo(numero: string): void {
    const ficha = this.detalle();
    if (!ficha) return;
    this.detalle.set({ ...ficha, titulo: 'Memo ' + numero + ' · ' + ficha.titulo, instrucciones: '' });
    window.requestAnimationFrame(() => {
      this.imprimir();
      this.detalle.set(ficha);
    });
  }

  adjuntar(id: number, evento: Event): void {
    const archivo = (evento.target as HTMLInputElement).files?.[0];
    if (!archivo) return;
    this.guardando.set(true);
    this.http.post('/api/flujo/comprobantes/' + id, archivo).pipe(finalize(() => this.guardando.set(false))).subscribe({
      next: () => {
        const fila = this.datos().filas.find((f) => Number(f['id']) === id);
        if (fila) this.verDetalle(fila);
        this.aviso.set('Comprobante adjuntado.');
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo adjuntar el comprobante.')),
    });
  }

  preparar(accion: Accion): void {
    if (this.guardando()) return;
    this.peticionClientes?.unsubscribe();
    this.opciones.update(({ clientes, ...resto }) => resto);
    this.accionActual.set(accion);
    this.valores = {};
    this.clienteGestion = null;
    this.identidadVerificada = false;
    this.altaCliente.set(false);
    this.clienteNuevoNombre = '';
    this.clienteNuevoTipo = 'persona';
    this.busquedaCliente = '';
    this.lineas = [];
    this.agregarLinea();
    this.error.set('');
    this.aviso.set('');
    for (const [clave, , tipo] of accion.campos) {
      this.valores[clave] = tipo.startsWith('multi:') ? [] : null;
      if (this.esOpcion(tipo) && !tipo.includes('|') && !(tipo === 'clientes' && accion.clave !== 'pedido')) {
        this.cargarOpciones(tipo.replace('multi:',''));
      }
    }
    if (accion.clave === 'cliente') this.valores['tipo'] = 'persona';
    if (accion.lineas) this.cargarOpciones(accion.lineas === 'comision' ? 'pagos' : 'materiales');
  }

  gestionarCliente(clave: string, ficha: Fila): void {
    const accion = this.actual()?.acciones.find((a) => a.clave === clave);
    if (!accion || this.guardando()) return;
    this.preparar(accion);
    this.clienteGestion = ficha;
    this.valores['id'] = Number(ficha['id']);
    if (clave === 'editar-cliente') {
      this.valores['nombre'] = ficha['nombre'];
      this.valores['tipo'] = ficha['tipo'];
    }
  }

  cambiarEstadoCliente(fila: Fila): void {
    if (this.guardando()) return;
    const activo = !fila['activo'];
    this.error.set('');
    this.aviso.set('');
    this.guardando.set(true);
    this.http.patch('/api/solicitantes/' + Number(fila['id']), { activo }).pipe(
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        if (this.clienteGestion?.['id'] === fila['id']) this.accionActual.set(null);
        this.aviso.set(activo ? 'Ficha del cliente activada.' : 'Ficha del cliente desactivada.');
        this.cargar();
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo cambiar el estado del cliente.')),
    });
  }

  campoVisible(campo: Campo, accion: Accion): boolean {
    if (this.clienteGestion && campo[0] === 'id') return false;
    if (campo[0] === 'planta' && (accion.clave === 'usuario' || accion.clave === 'rol')) {
      return this.valores['rol'] === 'operador_chancadora';
    }
    if (accion.clave !== 'pedido') return true;
    if (this.esVentanilla()) return campo[0] !== 'cliente' || !this.altaCliente();
    return campo[0] === 'nota' || (campo[0] === 'cliente' && (this.opciones()['clientes']?.length ?? 0) > 1);
  }

  puedeGuardar(accion: Accion): boolean {
    if (this.guardando()) return false;
    if (accion.clave === 'vincular-historial') return this.identidadVerificada;
    if (accion.clave !== 'pedido' || this.esVentanilla()) return true;
    return !!this.opciones()['clientes']?.length;
  }

  textoGuardar(accion: Accion): string {
    const etiquetas: Record<string, string> = {
      pedido: 'Enviar solicitud', cliente: 'Guardar cliente', 'editar-cliente': 'Guardar cambios',
      'habilitar-portal': 'Habilitar acceso', 'vincular-historial': 'Vincular historial',
    };
    return etiquetas[accion.clave] ?? 'Continuar';
  }

  cambioCampo(campo: Campo, id: unknown): void {
    if (campo[0] !== 'id' || !Number(id) || this.accionActual()?.clave !== 'cotizar') return;
    this.http.get<Datos>('/api/flujo/pedido-lineas/' + Number(id)).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        if (this.accionActual()?.clave !== 'cotizar' || this.valores['id'] !== id) return;
        this.lineas = datos.filas.map((f) => {
          const linea = { material: Number(f['material_id']), cantidad: Number(f['cantidad_m3']), precio: 0 };
          this.elegirMaterial(linea, 'precio');
          return linea;
        });
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudieron cargar los materiales solicitados.')),
    });
  }

  elegirMaterial(linea: Linea, modo: string): void {
    if (modo === 'precio') {
      linea.precio = Number(this.opciones()['materiales']?.find((m) => Number(m['id']) === linea.material)?.['precio'] ?? 0);
    }
  }

  cargarOpciones(recurso: string): void {
    const esCliente = recurso === 'clientes';
    const params = esCliente ? new HttpParams().set('buscar', this.busquedaCliente.trim()) : new HttpParams();
    if (esCliente) this.peticionClientes?.unsubscribe();
    const peticion = this.http.get<Datos>('/api/flujo/' + recurso, { params }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (d) => this.opciones.update((actuales) => {
        const seleccionado = esCliente ? actuales[recurso]?.find((f) => Number(f['id']) === this.valores['cliente']) : undefined;
        const filas = seleccionado && !d.filas.some((f) => Number(f['id']) === Number(seleccionado['id']))
          ? [seleccionado, ...d.filas] : d.filas;
        return { ...actuales, [recurso]: filas };
      }),
      error: (err) => this.error.set(mensajeError(err, 'No se pudo cargar la lista de opciones.')),
    });
    if (esCliente) this.peticionClientes = peticion;
  }

  esOpcion(tipo: string): boolean {
    return !['text','email','password','date','number','boolean'].includes(tipo);
  }

  opcionesCampo(campo: Campo, accion: Accion): { id: string | number; nombre: string }[] {
    const tipo = campo[2].replace('multi:','');
    if (tipo.includes('|')) return tipo.split('|').map((id) => ({ id, nombre: this.etiqueta(id) }));
    const estado: Record<string, string[]> = {
      cotizar: ['recibido','en_revision'], aceptar: ['emitida'], rechazar: ['emitida'], orden: ['aceptada'],
      'confirmar-pago': ['en_revision'], 'rechazar-pago': ['en_revision'], coordinar: ['autorizado'],
      despachar: ['programado'], 'revertir-despacho': ['despachado'], rendir: ['conciliado'], 'revisar-rendicion': ['emitida','observada'],
    };
    const filtrarEstado = campo[0] === 'id' || campo[0] === 'ids' ? estado[accion.clave] : undefined;
    const filas = (this.opciones()[tipo] ?? []).filter((f) => !filtrarEstado || filtrarEstado.includes(String(f['estado'])));
    const unicos = new Map<string | number, string>();
    for (const f of filas) {
      const id = tipo === 'roles' ? String(f['codigo']) : Number(f['id']);
      if (tipo === 'roles' && id === 'cliente') continue;
      unicos.set(id, String(f['nombre'] ?? f['folio'] ?? f['patente'] ?? f['titular'] ?? f['referencia_bancaria'] ?? ('Registro ' + id)));
    }
    return [...unicos].map(([id,nombre]) => ({ id,nombre }));
  }

  opcionesLinea(modo: string): { id: number; nombre: string }[] {
    const pagos = modo === 'comision';
    return (this.opciones()[pagos ? 'pagos' : 'materiales'] ?? [])
      .filter((f) => !pagos || (f['estado'] === 'confirmado' && f['canal'] === 'flow'))
      .map((f) => ({ id: Number(f['id']), nombre: String(pagos ? f['folio'] + ' · pago ' + f['id'] : f['nombre']) }));
  }

  agregarLinea(): void { this.lineas.push({ material: 0, cantidad: 0, precio: 0 }); }

  guardar(): void {
    const accion = this.accionActual();
    if (!accion || !this.puedeGuardar(accion)) return;
    this.error.set('');
    this.aviso.set('');
    const payload: Record<string, unknown> = {};
    if (this.clienteGestion) payload['id'] = Number(this.clienteGestion['id']);
    for (const campo of accion.campos) {
      if (!this.campoVisible(campo, accion)) continue;
      const [clave, titulo, tipo, requerido] = campo;
      const val = this.valores[clave];
      if (requerido && (val == null || val === '' || (Array.isArray(val) && val.length === 0))) {
        this.error.set('Completa ' + titulo.toLowerCase() + '.');
        return;
      }
      if (val != null && val !== '') payload[clave] = tipo === 'boolean' ? (val ? 1 : 0) : val;
    }
    if (accion.clave === 'pedido' && this.lineas.some((l) => !l.material || !(l.cantidad > 0))) {
      this.error.set('Elige el material y escribe una cantidad mayor que cero en cada línea.');
      return;
    }
    const crearCliente = accion.clave === 'pedido' && this.esVentanilla() && this.altaCliente();
    const nombre = this.clienteNuevoNombre.trim();
    if (crearCliente && !nombre) {
      this.error.set('Escribe el nombre del cliente.');
      return;
    }
    if (accion.lineas) payload['lineas'] = this.lineas;
    if (accion.lineas === 'comision') payload['ids'] = this.lineas.map((l) => l.material);
    const flow = accion.clave === 'flow';
    const ruta = '/api/flujo/' + accion.clave + (flow ? '/' + Number(payload['id']) : '');
    const enviar = () => accion.clave === 'editar-cliente'
      ? this.http.patch<{ url?: string }>('/api/solicitantes/' + payload['id'], { nombre: String(payload['nombre']).trim(), tipo: payload['tipo'] })
      : this.http.post<{ url?: string }>(ruta, flow ? {} : payload);
    this.guardando.set(true);
    const peticion = crearCliente
      ? this.http.post<{ resultado: number }>('/api/flujo/cliente', { nombre, tipo: this.clienteNuevoTipo }).pipe(switchMap(({ resultado }) => {
          const id = Number(resultado);
          this.valores['cliente'] = id;
          payload['cliente'] = id;
          this.opciones.update((opciones) => ({
            ...opciones,
            clientes: [{ id, nombre }, ...(opciones['clientes'] ?? [])],
          }));
          this.altaCliente.set(false);
          this.aviso.set('Cliente registrado.');
          return enviar();
        }))
      : enviar();
    peticion.pipe(finalize(() => this.guardando.set(false))).subscribe({
      next: (r) => {
        if (flow && r.url) { window.location.assign(r.url); return; }
        this.accionActual.set(null);
        this.valores = {};
        const mensajes: Record<string, string> = {
          pedido: 'Solicitud enviada.',
          cliente: 'Cliente registrado.',
          'editar-cliente': 'Ficha del cliente actualizada.',
          'habilitar-portal': 'Acceso al portal habilitado.',
          'vincular-historial': 'Historial vinculado a la cuenta del cliente.',
        };
        this.aviso.set(mensajes[accion.clave] ?? 'Operación guardada.');
        if (accion.clave === 'cliente' || accion.clave === 'editar-cliente') this.filtroClientes = String(payload['nombre']).trim();
        this.cargar();
      },
      error: (err) => this.error.set(mensajeError(err, 'La operación no se pudo guardar.')),
    });
  }

  etiqueta(codigo: string): string {
    const nombres: Record<string, string> = {
      id: 'N.º', m3: 'm³', clp: '($)', produccion: 'Producción', en_revision: 'En revisión',
      institucion: 'Institución', acceso_portal: 'Acceso al portal', numero_referencia: 'Referencia', activo: 'Estado de la ficha',
      nombre_solicitante: 'Cliente', estado_cumplimiento: 'Estado de entrega',
      total_comprado: 'Comprado (m³)', total_entregado: 'Entregado (m³)', total_pendiente: 'Pendiente (m³)',
    };
    if (nombres[codigo]) return nombres[codigo];
    return codigo.replaceAll('_', ' ').replace(/m3$/,'m³').replace(/clp$/,'($)').replace(/^./, (c) => c.toUpperCase());
  }

  mostrar(valor: Valor, campo: string): string {
    if (valor == null || valor === '') return '—';
    if (campo.endsWith('_clp')) return new Intl.NumberFormat('es-CL',{style:'currency',currency:'CLP'}).format(Number(valor));
    if (campo.endsWith('_m3') || ['total_comprado', 'total_entregado', 'total_pendiente'].includes(campo)) {
      return new Intl.NumberFormat('es-CL', { maximumFractionDigits: 3 }).format(Number(valor));
    }
    if (campo === 'acceso_portal') return Number(valor) ? 'Habilitado' : 'Sin acceso';
    if (campo === 'activo' && this.seccion() === 'clientes') return Number(valor) ? 'Activa' : 'Inactiva';
    if (campo === 'tipo_referencia' && valor === 'cim') return 'CIM';
    if (campo === 'activo' || campo === 'activa' || campo === 'admite_flow') return Number(valor) ? 'Sí' : 'No';
    if (campo.endsWith('_en') && typeof valor === 'string') return valor.slice(0,10);
    if (campo === 'fecha_compra' && typeof valor === 'string') return valor.slice(0, 10).split('-').reverse().join('/');
    if (['estado', 'estado_cumplimiento', 'tipo', 'tipo_referencia'].includes(campo)) return this.etiqueta(String(valor));
    return String(valor);
  }
}
