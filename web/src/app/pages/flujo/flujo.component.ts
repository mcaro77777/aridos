import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { finalize } from 'rxjs';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { Accion, Campo, secciones } from './flujo-menus';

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
      <div><h1>{{ actual()?.titulo }}</h1><p>{{ actual()?.ayuda }}</p></div>
    </header>
    <nav class="secciones" aria-label="Módulos de áridos">
      @for (item of disponibles(); track item.clave) {
        <button type="button" class="boton boton--secundario" [class.activa]="seccion() === item.clave"
          [attr.aria-current]="seccion() === item.clave ? 'page' : null" (click)="abrir(item.clave)">{{ item.titulo }}</button>
      }
    </nav>
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    @if (aviso()) { <p class="alerta alerta--exito" role="status">{{ aviso() }}</p> }
    @if (actual(); as pantalla) {
      <div class="acciones barra">
        @for (accion of pantalla.acciones; track accion.clave) {
          @if (puede(accion.roles)) {
            <button class="boton" type="button" (click)="preparar(accion)">{{ accion.titulo }}</button>
          }
        }
      </div>
      @if (accionActual(); as accion) {
        <form class="tarjeta formulario-flujo" (ngSubmit)="guardar()">
          <h2>{{ accion.titulo }}</h2>
          <div class="rejilla-formulario">
            @for (campo of accion.campos; track campo[0]) {
              <label class="campo">
                <span class="campo__etiqueta">{{ campo[1] }}</span>
                @if (esOpcion(campo[2])) {
                  @if (campo[2] === 'clientes' && puede(['atencion_municipal'])) {
                    <input name="busquedaCliente" aria-label="Buscar solicitante por nombre" placeholder="Buscar por nombre" [(ngModel)]="busquedaCliente" (change)="cargarOpciones('clientes')">
                  }
                  <select [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]" [multiple]="campo[2].startsWith('multi:')" (ngModelChange)="cambioCampo(campo, $event)">
                    @if (!campo[2].startsWith('multi:')) { <option [ngValue]="null">Selecciona</option> }
                    @for (opcion of opcionesCampo(campo, accion); track $index) {
                      <option [ngValue]="opcion.id">{{ opcion.nombre }}</option>
                    }
                  </select>
                } @else if (campo[2] === 'boolean') {
                  <input type="checkbox" [name]="campo[0]" [(ngModel)]="valores[campo[0]]">
                } @else {
                  <input [type]="campo[2]" [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]" [attr.min]="campo[2] === 'number' ? 0 : null">
                }
              </label>
            }
          </div>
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
                    <input type="number" step="0.001" [name]="'cantidad'+i" [(ngModel)]="linea.cantidad" required>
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
              <button class="boton boton--texto" type="button" (click)="agregarLinea()">Agregar otro</button>
            }
          }
          <div class="acciones barra">
            <button class="boton" type="submit" [disabled]="guardando()">{{ guardando() ? 'Guardando…' : 'Continuar' }}</button>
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
            <button class="boton boton--secundario" type="button" (click)="cargar()">Actualizar</button>
            @if (pantalla.clave !== 'panel') {
              <a class="boton boton--secundario" [href]="enlaceCsv()">Exportar CSV</a>
            }
          </div>
        </div>
        @if (cargando()) { <p class="tarjeta__contenido" role="status">Cargando…</p> }
        @else if (!datos().filas.length) { <p class="tarjeta__contenido">Aún no hay registros para mostrar.</p> }
        @else {
          <div class="tabla-contenedor">
            <table class="tabla">
              <thead><tr>@for (col of datos().columnas; track col) { <th scope="col">{{ etiqueta(col) }}</th> }
                @if (tieneDetalle(pantalla.clave)) { <th scope="col">Detalle</th> }
              </tr></thead>
              <tbody>
                @for (fila of datos().filas; track $index) {
                  <tr>
                    @for (col of datos().columnas; track col) { <td>{{ mostrar(fila[col],col) }}</td> }
                    @if (tieneDetalle(pantalla.clave)) { <td><button class="boton boton--texto" type="button" (click)="verDetalle(fila)">Ver detalle</button></td> }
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
              @if (ficha.datos.permiteCarga && ficha.pagoPendiente) {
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
  readonly seccion = signal('');
  readonly disponibles = computed(() => secciones.filter((s) => this.puede(s.roles)));
  readonly actual = computed(() => this.disponibles().find((s) => s.clave === this.seccion()));
  readonly datos = signal<Datos>({ columnas: [], filas: [] });
  readonly detalle = signal<{ id: number; titulo: string; cliente: string; instrucciones: string; monto: Valor; datos: Datos; pagoPendiente: boolean; memo: string } | null>(null);
  readonly accionActual = signal<Accion | null>(null);
  readonly error = signal('');
  readonly aviso = signal('');
  readonly guardando = signal(false);
  readonly cargando = signal(false);
  readonly opciones = signal<Record<string, Fila[]>>({});
  valores: Record<string, unknown> = {};
  lineas: Linea[] = [];
  desde = '';
  hasta = '';
  busquedaCliente = '';

  constructor() {
    effect(() => {
      const permitidas = this.disponibles();
      const pedida = this.ruta.snapshot.queryParamMap.get('seccion');
      if (permitidas.length && !this.seccion()) {
        this.abrir(permitidas.find((s) => s.clave === pedida)?.clave ?? permitidas[0].clave);
      }
    });
  }

  puede(roles: string[]): boolean {
    const propios = this.auth.sesion()?.roles ?? [];
    return propios.includes('administrador') || roles.some((rol) => propios.includes(rol));
  }

  abrir(id: string): void {
    if (this.guardando()) return;
    this.seccion.set(id);
    this.accionActual.set(null);
    this.detalle.set(null);
    this.aviso.set('');
    this.desde = '';
    this.hasta = '';
    void this.router.navigate([], { relativeTo: this.ruta, queryParams: { seccion: id }, replaceUrl: true });
    this.cargar();
  }

  cargar(): void {
    const seccion = this.seccion();
    if (!seccion) return;
    this.error.set('');
    this.cargando.set(true);
    this.http.get<Datos>('/api/flujo/' + seccion, { params: this.filtros() }).subscribe({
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
    return new HttpParams().set('desde', this.desde).set('hasta', this.hasta);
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
    this.http.get<Datos>('/api/flujo/' + recursos[seccion] + '/' + fila['id']).subscribe({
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
    this.accionActual.set(accion);
    this.valores = {};
    this.lineas = [];
    this.agregarLinea();
    this.error.set('');
    this.aviso.set('');
    for (const [clave, , tipo] of accion.campos) {
      this.valores[clave] = tipo.startsWith('multi:') ? [] : null;
      if (this.esOpcion(tipo) && !tipo.includes('|')) this.cargarOpciones(tipo.replace('multi:',''));
    }
    if (accion.lineas) this.cargarOpciones(accion.lineas === 'comision' ? 'pagos' : 'materiales');
  }

  cambioCampo(campo: Campo, id: unknown): void {
    if (campo[0] !== 'id' || !Number(id) || this.accionActual()?.clave !== 'cotizar') return;
    this.http.get<Datos>('/api/flujo/pedido-lineas/' + Number(id)).subscribe({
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
    const params = recurso === 'clientes' ? new HttpParams().set('buscar', this.busquedaCliente) : new HttpParams();
    this.http.get<Datos>('/api/flujo/' + recurso, { params }).subscribe({
      next: (d) => this.opciones.update((x) => ({ ...x, [recurso]: d.filas })),
      error: (err) => this.error.set(mensajeError(err, 'No se pudo cargar la lista de opciones.')),
    });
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
    if (!accion || this.guardando()) return;
    this.error.set('');
    this.aviso.set('');
    const payload: Record<string, unknown> = {};
    for (const [clave, titulo, tipo, requerido] of accion.campos) {
      const val = this.valores[clave];
      if (requerido && (val == null || val === '' || (Array.isArray(val) && val.length === 0))) {
        this.error.set('Completa ' + titulo.toLowerCase() + '.');
        return;
      }
      if (val != null && val !== '') payload[clave] = tipo === 'boolean' ? (val ? 1 : 0) : val;
    }
    if (accion.lineas) payload['lineas'] = this.lineas;
    if (accion.lineas === 'comision') payload['ids'] = this.lineas.map((l) => l.material);
    const flow = accion.clave === 'flow';
    const ruta = '/api/flujo/' + accion.clave + (flow ? '/' + Number(payload['id']) : '');
    this.guardando.set(true);
    this.http.post<{ url?: string }>(ruta, flow ? {} : payload).pipe(finalize(() => this.guardando.set(false))).subscribe({
      next: (r) => {
        if (flow && r.url) { window.location.assign(r.url); return; }
        this.accionActual.set(null);
        this.valores = {};
        this.aviso.set('Operación guardada.');
        this.cargar();
      },
      error: (err) => this.error.set(mensajeError(err, 'La operación no se pudo guardar.')),
    });
  }

  etiqueta(codigo: string): string {
    const nombres: Record<string, string> = { id:'N.º', m3:'m³', clp:'($)', produccion:'Producción', 'en_revision':'En revisión' };
    if (nombres[codigo]) return nombres[codigo];
    return codigo.replaceAll('_', ' ').replace(/m3$/,'m³').replace(/clp$/,'($)').replace(/^./, (c) => c.toUpperCase());
  }

  mostrar(valor: Valor, campo: string): string {
    if (valor == null || valor === '') return '—';
    if (campo.endsWith('_clp')) return new Intl.NumberFormat('es-CL',{style:'currency',currency:'CLP'}).format(Number(valor));
    if (campo.endsWith('_m3')) return new Intl.NumberFormat('es-CL',{maximumFractionDigits:3}).format(Number(valor));
    if (campo === 'activo' || campo === 'activa' || campo === 'admite_flow') return Number(valor) ? 'Sí' : 'No';
    if (campo.endsWith('_en') && typeof valor === 'string') return valor.slice(0,10);
    if (campo === 'estado') return this.etiqueta(String(valor));
    return String(valor);
  }
}
