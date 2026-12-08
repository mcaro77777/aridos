import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, DestroyRef, inject, Injector, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { camionadas } from '../../core/materiales';
import { EstadoTramite, estadosGiroCaja, nombresEstadoTramite, queHacerVecino, saldoEnPalabras, TramiteMunicipal } from '../../core/tramite-municipal';
import { AyudaComponent } from '../../shared/ayuda.component';
import { MaterialComponent } from '../../shared/material.component';
import { QueLlevarComponent } from '../../shared/que-llevar.component';
import { PasosTramiteComponent } from '../../shared/pasos-tramite.component';
import { IconoComponent } from '../../shared/icono.component';
import { AutorizacionDisponibilidadComponent } from './autorizacion-disponibilidad.component';
import { MemorandumComponent } from './memorandum.component';

type Oficina = 'mop' | 'atencion' | 'tesoreria';
type Alerta = 'antiguos' | 'anulados_giro';
interface FilaResumenDia { folio: string; cliente: string; giro: string; comprobante?: string; fechaPago?: string; monto: number; registradoEn: string; registradoPor: string; anulado: boolean; }
interface ResumenDia { fecha: string; tipo: 'giros' | 'pagos'; cantidad: number; total: number; filas: FilaResumenDia[]; }
const etapasEnEspera = new Set(['memo_emitido', 'pendiente_giro', 'pendiente_pago', 'pendiente_visacion', 'autorizado', 'parcial', 'retiro_vencido']);
/** Plazo de retiro del memo: 21 días contando el día en que el MOP registra el CIM. */
const diasPlazoRetiro = 21;
const clp = new Intl.NumberFormat('es-CL', { style: 'currency', currency: 'CLP', maximumFractionDigits: 0 });
const textosAlerta: Record<Alerta, string> = {
  antiguos: 'trámites sin movimiento hace 30 días o más',
  anulados_giro: 'trámites antiguos anulados que tenían orden de pago municipal',
};
const indicaciones: Record<EstadoTramite, string> = {
  memo_emitido: 'Paga en el banco y lleva el comprobante con este memo a la Municipalidad para obtener el CIM. Después vuelve al MOP con el CIM y la patente y el conductor del camión.',
  memo_vencido: 'El memo venció sin CIM y el material quedó libre. Si el pago se hizo dentro de la vigencia, el MOP puede registrar el CIM.',
  retiro_vencido: 'Pasó el plazo de 21 días para retirar. El MOP debe dar una nueva fecha de retiro.',
  pendiente_giro: 'Presenta esta autorización en Atención municipal para obtener el giro.',
  pendiente_pago: 'Presenta el giro en la Caja municipal para pagar.',
  pendiente_visacion: 'Trámite antiguo ya pagado. Revisa la cédula del cliente y autoriza el retiro.',
  autorizado: 'Acude a la planta con tu cédula y el comprobante de retiro timbrado.',
  parcial: 'Puedes retirar el material pendiente en la misma planta.',
  entregado: 'La planta completó la entrega.',
  anulado: 'Este trámite quedó anulado.',
};

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-tramites-municipales',
  imports: [FormatoDirective, FormsModule, DatePipe, CurrencyPipe, DecimalPipe, RouterLink, IconoComponent, AutorizacionDisponibilidadComponent, PasosTramiteComponent, MaterialComponent, AyudaComponent, QueLlevarComponent, MemorandumComponent],
  templateUrl: './tramites-municipales.component.html',
  styleUrl: './tramites-municipales.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TramitesMunicipalesComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private consulta?: Subscription;
  private readonly api = '/api/tramites-municipales';
  readonly oficina = input.required<Oficina>();
  readonly procesando = output<boolean>();
  readonly estados = nombresEstadoTramite;
  // Las etapas de giro y Caja quedan al final: solo las tienen los trámites anteriores al memo.
  readonly claves = (Object.keys(nombresEstadoTramite) as EstadoTramite[])
    .sort((a, b) => Number(estadosGiroCaja.includes(a)) - Number(estadosGiroCaja.includes(b)));
  /** Etapas que el MOP puede filtrar: solo las del memo y CIM. */
  readonly clavesMop = this.claves.filter((e) => !estadosGiroCaja.includes(e));
  readonly indicaciones = indicaciones;
  readonly seleccion = signal<TramiteMunicipal | null>(null);
  readonly filas = signal<TramiteMunicipal[]>([]);
  readonly total = signal(0);
  readonly cargando = signal(false);
  readonly enviando = signal(false);
  readonly error = signal('');
  /** Error al guardar: se muestra dentro del formulario, junto al botón. */
  readonly errorAccion = signal('');
  readonly aviso = signal('');
  readonly mostrandoAnulacion = signal(false);
  modo: 'lista' | 'nueva' | 'detalle' = 'lista';
  filtro = '';
  buscar = '';
  pagina = 1;
  pagados = false;
  materialId = '';
  alerta: Alerta | '' = '';
  readonly textosAlerta = textosAlerta;
  giroSinEfecto = false;
  readonly hoy = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date());
  fechaDia = this.hoy;
  readonly resumenDia = signal<ResumenDia | null>(null);
  giro = '';
  comprobante = '';
  pago: number | null = null;
  fechaPago = '';
  motivo = '';
  // Registro del CIM en el MOP.
  cim = '';
  montoCIM: number | null = null;
  rutCIM = '';
  fechaRetiro = '';
  timbrado = false;
  // Camión y conductor que el cliente indica para retirar.
  patenteCIM = '';
  conductorCIM = '';
  readonly patentes = signal<string[]>([]);
  readonly conductores = signal<string[]>([]);
  private catalogosCargados = false;
  readonly mostrandoReprogramacion = signal(false);
  motivoFecha = '';

  ngOnInit(): void {
    this.ruta.queryParamMap.pipe(takeUntilDestroyed(this.destruccion)).subscribe(q => {
      if (q.get('seccion') && q.get('seccion') !== 'tramites') return;
      const estado = q.get('estado') ?? (q.get('buscar') || q.get('pagados') || q.get('materialId') ? 'todos'
        : this.oficina() === 'atencion' ? 'pendiente_giro' : this.oficina() === 'tesoreria' ? 'pendiente_pago' : 'todos');
      this.filtro = this.claves.includes(estado as EstadoTramite) ? estado : 'todos';
      this.buscar = q.get('buscar') || '';
      this.materialId = q.get('materialId') || '';
      this.pagados = q.get('pagados') === '1';
      const alerta = q.get('alerta');
      this.alerta = alerta === 'antiguos' || alerta === 'anulados_giro' ? alerta : '';
      if (this.oficina() === 'tesoreria') {
        this.filtro = q.get('dia') ? 'dia' : this.pagados ? 'pagados' : 'pendiente_pago';
        this.materialId = '';
      }
      if (this.oficina() === 'atencion') {
        this.filtro = q.get('dia') ? 'dia' : q.get('girados') === '1' ? 'girados' : 'pendiente_giro';
        this.materialId = '';
        this.pagados = false;
      }
      this.fechaDia = /^\d{4}-\d{2}-\d{2}$/.test(q.get('dia') ?? '') ? q.get('dia')! : this.hoy;
      this.pagina = Math.max(1, Number(q.get('pagina')) || 1);
      this.modo = q.has('folio') ? 'detalle' : this.oficina() === 'mop' && q.get('nueva') === '1' ? 'nueva' : 'lista';
      this.mostrandoAnulacion.set(false);
      this.errorAccion.set('');
      this.giro = this.comprobante = this.motivo = '';
      this.cim = this.rutCIM = this.fechaRetiro = this.motivoFecha = this.patenteCIM = this.conductorCIM = '';
      this.montoCIM = null;
      this.timbrado = false;
      this.mostrandoReprogramacion.set(false);
      this.giroSinEfecto = false;
      this.fechaPago = '';
      this.pago = null;
      this.seleccion.set(null);
      this.actualizar();
    });
  }

  actualizar(): void {
    this.consulta?.unsubscribe();
    this.error.set('');
    if (this.modo === 'nueva') { this.cargando.set(false); return; }
    this.cargando.set(true);
    if (this.modo === 'detalle') {
      const folio = this.ruta.snapshot.queryParamMap.get('folio') || '';
      this.consulta = this.http.get<TramiteMunicipal>(this.api + '/' + encodeURIComponent(folio))
        .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
          next: datos => {
            this.seleccion.set(datos);
            if (this.puedeRegistrarCIM(datos) || this.puedeReprogramar(datos)) this.cargarCatalogos();
            // El cajero digita el monto impreso en el comprobante de Caja para compararlo con el giro.
            this.pago = null;
            this.fechaPago = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date());
            this.cargando.set(false);
          },
          error: err => this.fallo(err),
        });
      return;
    }
    if (this.filtro === 'dia') {
      const tipo = this.oficina() === 'tesoreria' ? 'pagos' : 'giros';
      this.consulta = this.http.get<ResumenDia>(this.api + '/resumen-dia', { params: { tipo, fecha: this.fechaDia } })
        .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
          next: datos => { this.resumenDia.set(datos); this.cargando.set(false); },
          error: err => this.fallo(err),
        });
      return;
    }
    let params = new HttpParams().set('pagina', this.pagina);
    // En ventanilla, una búsqueda revisa todas las etapas para avisar si el trámite ya está pagado o anulado.
    const buscaEnTodo = this.oficina() !== 'mop' && !!this.buscar.trim();
    if (buscaEnTodo) { /* sin filtro de etapa */ }
    else if (this.filtro === 'girados') params = params.set('girados', '1');
    else if (this.filtro !== 'todos' && this.filtro !== 'pagados') params = params.set('estado', this.filtro);
    // El MOP trabaja solo con memo y CIM: los trámites antiguos con giro y Caja no se muestran.
    if (this.oficina() === 'mop') params = params.set('recorrido', 'vigente');
    if (this.alerta) params = params.set('alerta', this.alerta);
    if (this.buscar.trim()) params = params.set('buscar', this.buscar.trim());
    if (this.pagados && !buscaEnTodo) params = params.set('pagados', '1');
    if (this.materialId) params = params.set('materialId', this.materialId);
    this.consulta = this.http.get<{ filas: TramiteMunicipal[]; total: number }>(this.api, {params})
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: datos => { this.filas.set(datos.filas); this.total.set(datos.total); this.cargando.set(false); },
        error: err => this.fallo(err),
      });
  }

  private fallo(err: unknown): void {
    this.cargando.set(false);
    this.error.set(mensajeError(err, 'No pudimos consultar los trámites. Vuelve a intentar.'));
  }

  navegar(cambios: Record<string, string | number | null>): void {
    if (this.enviando()) return;
    this.aviso.set('');
    void this.router.navigate([], { relativeTo: this.ruta, queryParamsHandling: 'merge', queryParams: { seccion: 'tramites', ...cambios } });
  }

  filtrar(pagina = 1): void {
    const dia = this.filtro === 'dia' ? this.fechaDia || this.hoy : null;
    if (this.oficina() === 'atencion') {
      this.navegar({ girados: this.filtro === 'girados' ? 1 : null, dia, estado: null, buscar: dia ? null : this.buscar.trim() || null, pagina, folio: null, nueva: null });
      return;
    }
    if (this.oficina() === 'tesoreria') {
      this.navegar({ pagados: this.filtro === 'pagados' ? 1 : null, dia, estado: null, buscar: dia ? null : this.buscar.trim() || null, pagina, folio: null, nueva: null });
      return;
    }
    this.navegar({ estado: this.filtro, buscar: this.buscar.trim() || null, pagina, folio: null, nueva: null, alerta: this.alerta || null });
  }

  creado(tramite: TramiteMunicipal): void {
    this.navegar({ nueva: null, folio: tramite.folio });
    this.aviso.set(tramite.memo ? 'Memo N° ' + tramite.memo + ' emitido. Imprímelo y entrégalo al cliente para que pague en el banco.'
      : 'Autorización registrada. Puedes imprimirla para el vecino.');
  }

  esMemo(t: TramiteMunicipal): boolean { return t.modalidad === 'memo_cim'; }

  /** Trámite con giro y Caja que no se pagó: ya no puede avanzar porque el MOP trabaja con memo. */
  antiguoSinPagar(t: TramiteMunicipal): boolean {
    return this.oficina() === 'mop' && !this.esMemo(t) && (t.estado === 'pendiente_giro' || t.estado === 'pendiente_pago');
  }

  prepararAnulacionAntigua(): void {
    if (!this.motivo.trim()) this.motivo = 'Trámite anterior al memo sin pagar: se emite un memo nuevo';
    this.mostrandoAnulacion.set(true);
    afterNextRender(() => document.querySelector('form [name=motivo]')?.scrollIntoView({ block: 'center' }), { injector: this.inyector });
  }

  /** Último día que se puede elegir como fecha de retiro (21 días contando hoy). */
  readonly limiteRetiro = (() => {
    const [a, m, d] = this.hoy.split('-').map(Number);
    return new Date(Date.UTC(a, m - 1, d + diasPlazoRetiro - 1)).toISOString().slice(0, 10);
  })();

  /** Puede registrarse el CIM: memo sin CIM, vigente o vencido (el pago pudo hacerse a tiempo). */
  puedeRegistrarCIM(t: TramiteMunicipal): boolean {
    return this.oficina() === 'mop' && this.esMemo(t) && (t.estado === 'memo_emitido' || t.estado === 'memo_vencido');
  }

  puedeReprogramar(t: TramiteMunicipal): boolean {
    return this.oficina() === 'mop' && this.esMemo(t) && (t.estado === 'autorizado' || t.estado === 'parcial' || t.estado === 'retiro_vencido');
  }

  /** Sugerencias de patentes y conductores ya conocidos en la planta. */
  private cargarCatalogos(): void {
    if (this.catalogosCargados) return;
    this.catalogosCargados = true;
    type Filas = { filas: { nombre?: string; patente?: string }[] };
    this.http.get<Filas>('/api/flujo/vehiculos').pipe(takeUntilDestroyed(this.destruccion))
      .subscribe({ next: d => this.patentes.set(d.filas.map(f => f.patente ?? '').filter(Boolean)), error: () => {} });
    this.http.get<Filas>('/api/flujo/choferes').pipe(takeUntilDestroyed(this.destruccion))
      .subscribe({ next: d => this.conductores.set(d.filas.map(f => f.nombre ?? '').filter(Boolean)), error: () => {} });
  }

  /** El folio del CIM debe traer al menos un número, como el impreso por la Municipalidad. */
  folioCIMValido(valor: string): boolean {
    return /\d/.test(valor) && /^[\p{L}\d\s\-\/.#º°]+$/u.test(valor.trim());
  }

  /** Patente con 5 o 6 letras y números, como la valida el servidor. */
  patenteValida(valor: string): boolean {
    return /^(?=.*[A-Z])(?=.*\d)[A-Z0-9]{5,6}$/.test(valor.toUpperCase().replace(/[\s.·-]/g, ''));
  }

  camionListo(): boolean {
    return this.patenteValida(this.patenteCIM) && /\p{L}/u.test(this.conductorCIM);
  }

  abrirReprogramacion(t: TramiteMunicipal): void {
    this.patenteCIM = t.patenteRetiro ?? '';
    this.conductorCIM = t.conductorRetiro ?? '';
    this.fechaRetiro = t.fechaRetiro && t.fechaRetiro >= this.hoy ? t.fechaRetiro : '';
    this.mostrandoReprogramacion.set(true);
  }

  rutCoincide(t: TramiteMunicipal): boolean {
    const limpio = (v: string) => v.replace(/[.\s-]/g, '').toUpperCase().replace(/^0+/, '');
    return !!this.rutCIM.trim() && limpio(this.rutCIM) === limpio(t.rut);
  }

  registrarCIM(): void {
    const t = this.seleccion();
    if (this.enviando() || !t) return;
    if (this.montoCIM !== t.total) {
      this.errorAccion.set('El total girado del CIM (' + clp.format(this.montoCIM ?? 0) + ') no coincide con el memo (' + clp.format(t.total) + '). No lo registres: revisa el CIM con el cliente.'); return;
    }
    this.enviar(t, 'cim', { cim: this.cim.trim(), fechaPago: this.fechaPago, monto: this.montoCIM, rut: this.rutCIM.trim(), fechaRetiro: this.fechaRetiro, timbrado: this.timbrado,
      patente: this.patenteCIM.trim(), conductor: this.conductorCIM.trim() },
      a => 'CIM ' + a.cim + ' registrado. ' + (a.conductorRetiro ?? '') + ' retira en ' + a.planta + ' el ' + (a.fechaRetiro ?? '').split('-').reverse().join('/') + ' con el camión ' + (a.patenteRetiro ?? '') + ', la cédula del titular y el CIM timbrado.');
  }

  reprogramar(): void {
    const t = this.seleccion();
    if (this.enviando() || !t) return;
    this.enviar(t, 'reprogramar', { fechaRetiro: this.fechaRetiro, motivo: this.motivoFecha.trim(), patente: this.patenteCIM.trim(), conductor: this.conductorCIM.trim() },
      a => 'Nueva fecha de retiro: ' + (a.fechaRetiro ?? '').split('-').reverse().join('/') + '. El plazo corre hasta el ' + (a.retiroVenceEn ?? '').split('-').reverse().join('/') + '.');
  }

  private enviar(t: TramiteMunicipal, accion: string, datos: object, mensaje: (a: TramiteMunicipal) => string): void {
    this.enviando.set(true);
    this.procesando.emit(true);
    this.errorAccion.set('');
    this.aviso.set('');
    this.http.post<TramiteMunicipal>(this.api + '/' + encodeURIComponent(t.folio) + '/' + accion, datos)
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: actualizado => {
          this.seleccion.set(actualizado);
          this.enviando.set(false);
          this.procesando.emit(false);
          this.mostrandoReprogramacion.set(false);
          this.fechaRetiro = '';
          this.aviso.set(mensaje(actualizado));
        },
        error: err => {
          this.procesando.emit(false);
          this.enviando.set(false);
          this.errorAccion.set(mensajeError(err, 'No pudimos guardar el cambio. Consulta el trámite antes de reintentar.'));
        },
      });
  }

  accionFila(t: TramiteMunicipal): string {
    if (t.estado === 'anulado') return 'Ver trámite';
    if (t.estado === 'pendiente_giro' && this.oficina() === 'atencion') return 'Registrar giro';
    if (this.oficina() === 'tesoreria') return t.comprobante ? 'Ver comprobante' : t.estado === 'pendiente_pago' ? 'Registrar pago' : 'Ver trámite';
    if (t.estado === 'pendiente_visacion' && this.oficina() === 'mop') return 'Revisar retiro';
    if (t.estado === 'memo_emitido' && this.oficina() === 'mop') return 'Registrar CIM';
    if (t.estado === 'retiro_vencido' && this.oficina() === 'mop') return 'Dar nueva fecha';
    return 'Ver trámite';
  }

  registrar(accion: 'giro' | 'pago' | 'anular'): void {
    const t = this.seleccion();
    if (this.enviando() || !t) return;
    if (accion === 'pago' && this.pago !== t.total) {
      this.errorAccion.set('El monto del comprobante (' + clp.format(this.pago ?? 0) + ') no coincide con el giro (' + clp.format(t.total) + '). Revisa el comprobante antes de confirmar.'); return;
    }
    if (accion === 'anular' && t.giro && !this.giroSinEfecto) {
      this.errorAccion.set('Confirma con la Municipalidad que el giro ' + t.giro + ' quedó sin efecto antes de anular.'); return;
    }
    const datos = accion === 'giro' ? { giro: this.giro.trim() } : accion === 'pago'
      ? { comprobante: this.comprobante.trim(), fecha: this.fechaPago, monto: this.pago }
      : { motivo: this.motivo.trim(), giroSinEfecto: this.giroSinEfecto };
    this.enviando.set(true);
    this.procesando.emit(true);
    this.errorAccion.set('');
    this.aviso.set('');
    this.http.post<TramiteMunicipal>(this.api + '/' + encodeURIComponent(t.folio) + '/' + accion, datos)
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: actualizado => {
          this.seleccion.set(actualizado);
          this.enviando.set(false);
          this.procesando.emit(false);
          this.mostrandoAnulacion.set(false);
          this.aviso.set(accion === 'pago' ? 'Pago registrado. Indica al vecino que vaya al MOP con su cédula y el comprobante de Caja.' : accion === 'giro' ? 'Giro ' + actualizado.giro + ' registrado. Indica al vecino que pague ' + clp.format(actualizado.total) + ' en la Caja municipal.' : 'Trámite anulado.');
        },
        error: err => {
          this.procesando.emit(false);
          this.enviando.set(false);
          this.errorAccion.set(mensajeError(err, 'No pudimos guardar el cambio. Consulta el trámite antes de reintentar.'));
        },
      });
  }

  imprimir(): void { window.print(); }

  camion(m3: number): string { return camionadas(m3); }

  vecino(t: TramiteMunicipal): string {
    return queHacerVecino(t.estado, t.total, t.planta, 'es', t.modalidad, { vence: t.memoVenceEn, retiro: t.fechaRetiro });
  }

  enlaceSeguimiento(t: TramiteMunicipal): string {
    return t.seguimiento ? new URL('/seguimiento/' + encodeURIComponent(t.seguimiento), window.location.origin).toString() : '';
  }

  readonly copiado = signal(false);

  /** El trámite está detenido esperando al vecino: vale la pena escribirle. */
  esperaVecino(t: TramiteMunicipal): boolean { return etapasEnEspera.has(t.estado); }

  /** Enlace de WhatsApp con el mensaje ya escrito. Usa el celular registrado en el trámite. */
  enlaceWhatsapp(t: TramiteMunicipal): string {
    let numero = (t.celular ?? '').replace(/\D/g, '');
    if (!numero) return '';
    if (numero.length === 9 && numero.startsWith('9')) numero = '56' + numero;
    else if (numero.length === 8) numero = '569' + numero;
    const nombre = t.cliente.split(' ')[0] ?? '';
    const enlace = this.enlaceSeguimiento(t);
    const mensaje = `Hola ${nombre}, te escribimos del MOP por tu trámite de áridos ${t.folio}. ${this.vecino(t)}`
      + (enlace ? ` Puedes ver en qué va aquí: ${enlace}` : '');
    return 'https://wa.me/' + numero + '?text=' + encodeURIComponent(mensaje);
  }

  copiarEnlace(t: TramiteMunicipal): void {
    const enlace = this.enlaceSeguimiento(t);
    if (!enlace || !navigator.clipboard) return;
    void navigator.clipboard.writeText(enlace).then(() => {
      this.copiado.set(true);
      setTimeout(() => this.copiado.set(false), 2500);
    });
  }

  saldo(t: TramiteMunicipal): string { return saldoEnPalabras(t.materiales); }

  montoTexto(monto: number): string { return clp.format(monto); }

  /** Fecha AAAA-MM-DD en hora de Rapa Nui, para limitar los calendarios. */
  diaRapaNui(instante?: string | null): string | null {
    return instante ? new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date(instante)) : null;
  }

  /** La tarea del funcionario en este momento, en una frase. */
  tarea(t: TramiteMunicipal): string {
    const oficina = this.oficina();
    if (t.estado === 'anulado') return oficina === 'tesoreria' ? 'Este trámite está anulado. No cobres este giro.' : 'Este trámite está anulado. No requiere más pasos.';
    if (oficina === 'atencion' && t.estado === 'pendiente_giro') return 'Emite el giro por ' + clp.format(t.total) + ' en el sistema municipal y escribe aquí su número.';
    if (oficina === 'atencion') return t.estado === 'pendiente_pago' ? 'El giro ya está registrado. El vecino debe pagarlo en la Caja municipal.' : 'El giro ya está pagado. No hay nada pendiente en Atención municipal.';
    if (oficina === 'tesoreria' && t.estado === 'pendiente_pago') return 'Recibe el pago de ' + clp.format(t.total) + ' y escribe el número, la fecha y el monto del comprobante de Caja.';
    if (oficina === 'tesoreria') return t.comprobante ? 'Este giro ya está pagado con el comprobante ' + t.comprobante + '. No lo cobres de nuevo.' : 'Este trámite todavía no tiene giro. Envía al vecino a Atención municipal.';
    if (t.estado === 'memo_emitido') return 'Imprime el memo y entrégaselo al cliente. Con él paga en el banco y pide el CIM en la Municipalidad. Cuando vuelva con el CIM, revisa su cédula, regístralo aquí con la fecha, el camión y el conductor, y tímbralo.';
    if (t.estado === 'memo_vencido') return 'El memo venció sin CIM y su material quedó libre. Si el cliente pagó antes del vencimiento, registra el CIM; si no, emite un memo nuevo.';
    if (t.estado === 'retiro_vencido') return 'Pasó el plazo de retiro. ' + this.saldo(t) + ' Da una nueva fecha si corresponde (fuerza mayor o acuerdo con el cliente).';
    if (this.esMemo(t) && (t.estado === 'autorizado' || t.estado === 'parcial')) {
      return 'El cliente retira en ' + t.planta + (t.fechaRetiro ? ' el ' + t.fechaRetiro.split('-').reverse().join('/') : '') + ' con el CIM timbrado. ' + this.saldo(t);
    }
    if (t.estado === 'pendiente_visacion') return oficina === 'mop' ? 'Trámite antiguo ya pagado: revisa la cédula del cliente y autoriza el retiro.' : 'Revisa la cédula y el comprobante de Caja, y autoriza el retiro.';
    if ((t.estado === 'pendiente_giro' || t.estado === 'pendiente_pago') && oficina === 'mop') {
      return 'Este trámite es anterior al memo y nunca se pagó. Anúlalo y emite un memo nuevo al cliente.';
    }
    if (t.estado === 'pendiente_giro' || t.estado === 'pendiente_pago') return 'Entrega esta autorización impresa al vecino. ' + indicaciones[t.estado];
    if (t.estado === 'autorizado' || t.estado === 'parcial') return 'El vecino ya puede retirar en ' + t.planta + '. ' + this.saldo(t);
    return indicaciones[t.estado];
  }

  indicacionMemo(t: TramiteMunicipal): string {
    if (t.estado === 'autorizado' || t.estado === 'parcial') return 'Retira en la planta con tu cédula y el CIM timbrado, en el camión y con el conductor que anotó el MOP.';
    return indicaciones[t.estado];
  }
}
