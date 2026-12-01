import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { afterRenderEffect, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, input, OnInit, output, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule } from '@angular/forms';
import { Table, TableModule } from 'primeng/table';
import type { TableLazyLoadEvent } from 'primeng/types/table';
import { debounceTime, finalize, Subscription, tap } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoRetiroQr, estadosRetiroQr, FichaRetiroQr, patronTokenRetiro, ResumenRetiroQr } from '../../core/retiro-qr';
import { EntregaVentaDialogoComponent } from '../retiro-qr/entrega-venta-dialogo.component';

type EstadoVenta = EstadoRetiroQr | 'pendiente' | 'en_revision' | 'rechazado' | 'anulado' | 'confirmado';
type EstadoEntrega = 'sin_entrega' | 'parcial' | 'completa';
type FilaVenta = Omit<ResumenRetiroQr, 'estado' | 'token'> & {
  estado: EstadoVenta;
  token?: string;
  presencial: boolean;
  rut: string | null;
  celular: string | null;
  correo: string | null;
  fechaRetiro: string | null;
  porcentajeEntregado: number;
  estadoEntrega: EstadoEntrega;
};
type Ventas = { filas: FilaVenta[]; total: number };
type Columna = keyof typeof filtrosIniciales;
type ConfigColumna = { clave: Columna; titulo: string; ejemplo?: string };
type PresentacionEstado = { texto: string; accion: string; tono: string; etiqueta?: string };

const filtrosIniciales = { folio: '', fecha: '', cliente: '', rut: '', celular: '', correo: '', estado: '', planta: '', avance: '', estadoEntrega: '', monto: '' };
const estadosEntrega: Record<EstadoEntrega, { texto: string; clase: string }> = {
  sin_entrega: { texto: 'Sin entrega', clase: '' },
  parcial: { texto: 'Parcial', clase: 'insignia--parcial' },
  completa: { texto: 'Completa', clase: 'insignia--confirmada' },
};
const estados: Record<EstadoVenta, PresentacionEstado> = {
  pendiente_validacion: { texto: estadosRetiroQr.pendiente_validacion, etiqueta: 'Por validar', accion: 'Revisar y emitir', tono: 'parcial' },
  autorizado: { texto: estadosRetiroQr.autorizado, etiqueta: 'Listo', accion: 'Ver e imprimir', tono: 'confirmada' },
  cerrado: { texto: estadosRetiroQr.cerrado, etiqueta: 'Retirado', accion: 'Ver retiro', tono: 'confirmada' },
  revocado: { texto: estadosRetiroQr.revocado, accion: 'Ver detalle', tono: 'anulada' },
  pago_no_vigente: { texto: estadosRetiroQr.pago_no_vigente, accion: 'Ver detalle', tono: 'anulada' },
  pendiente: { texto: 'Pago pendiente', accion: 'Ver pago', tono: 'parcial' },
  en_revision: { texto: 'Pago en revisión', accion: 'Ver pago', tono: 'parcial' },
  rechazado: { texto: 'Pago rechazado', accion: 'Ver detalle', tono: 'anulada' },
  anulado: { texto: 'Venta anulada', accion: 'Ver detalle', tono: 'anulada' },
  confirmado: { texto: 'Pago confirmado', accion: 'Ver detalle', tono: 'confirmada' },
};

@Component({
  selector: 'app-ventas-mop',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, ReactiveFormsModule, TableModule, EntregaVentaDialogoComponent],
  templateUrl: './ventas-mop.component.html',
  styleUrl: './ventas-mop.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class VentasMopComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly tabla = viewChild<Table>('tabla');
  private readonly tablaElemento = viewChild<Table, ElementRef<HTMLElement>>('tabla', { read: ElementRef });
  private readonly altoDisponible = signal(440);
  private readonly altoEncabezado = signal(72);
  private readonly altoBarraHorizontal = signal(0);
  private peticiones = new Subscription();
  private readonly solicitados = new Set<number>();
  private readonly completados = new Set<number>();
  private readonly fallidos = new Set<number>();
  private esperandoFiltros = false;

  readonly visible = input(true);
  readonly abrirVenta = output<string>();
  readonly abrirRetiro = output<string>();
  readonly filtros = inject(FormBuilder).nonNullable.group(filtrosIniciales);
  readonly columnas: readonly ConfigColumna[] = [
    { clave: 'folio', titulo: 'Compra', ejemplo: 'Folio o QR' },
    { clave: 'fecha', titulo: 'Fecha' },
    { clave: 'cliente', titulo: 'Cliente', ejemplo: 'Nombre o apellido' },
    { clave: 'rut', titulo: 'RUT' },
    { clave: 'celular', titulo: 'Celular' },
    { clave: 'correo', titulo: 'Correo' },
    { clave: 'estado', titulo: 'Pago y retiro' },
    { clave: 'planta', titulo: 'Planta' },
    { clave: 'avance', titulo: 'Avance', ejemplo: '%' },
    { clave: 'estadoEntrega', titulo: 'Estado de entrega' },
    { clave: 'monto', titulo: 'Monto' },
  ];
  readonly cantidadColumnas = this.columnas.length + 1;
  readonly opcionesEstado = Object.entries(estados);
  readonly opcionesEstadoEntrega = Object.entries(estadosEntrega);
  readonly tokenEntrega = signal('');
  readonly avisoEntrega = signal('');
  readonly filas = signal<(FilaVenta | undefined)[]>([]);
  readonly total = computed(() => this.filas().length);
  readonly orden = signal<Columna>('fecha');
  readonly direccion = signal<'asc' | 'desc'>('desc');
  readonly filtrado = signal(false);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly altoFila = 48;
  readonly porBloque = 40;
  readonly altoVista = computed(() => {
    const chromeTabla = this.altoEncabezado() + this.altoBarraHorizontal();
    const deseado = chromeTabla + Math.max(1, this.total()) * this.altoFila;
    return `${Math.min(deseado, Math.max(chromeTabla + this.altoFila, this.altoDisponible()))}px`;
  });
  readonly opcionesScroll = computed(() => ({ autoSize: false, step: 0, numToleratedItems: 5, scrollHeight: this.altoVista() }));
  readonly atributosTabla = {
    table: { 'aria-labelledby': 'titulo-grilla-ventas' },
    virtualScroller: { root: { tabindex: 0, 'aria-label': 'Desplazar tabla de ventas' } },
  };

  constructor() {
    afterRenderEffect({
      read: (alLimpiar) => {
        if (!this.visible()) return;
        const tabla = this.tablaElemento()?.nativeElement;
        const contenido = tabla?.closest('main');
        const ventana = tabla?.ownerDocument.defaultView;
        const area = tabla?.querySelector<HTMLElement>('.p-virtualscroller');
        const cabecera = area?.querySelector('thead');
        if (!tabla || !contenido || !ventana || !area || !cabecera) return;

        const ajustarAlto = () => {
          if (!area.clientWidth) return;
          const ocupado = contenido.getBoundingClientRect().bottom + ventana.scrollY - area.getBoundingClientRect().height;
          this.altoDisponible.set(Math.floor(tabla.ownerDocument.documentElement.clientHeight - ocupado));
          this.altoEncabezado.set(cabecera.offsetHeight);
          this.altoBarraHorizontal.set(area.offsetHeight - area.clientHeight);
        };
        const observador = new ResizeObserver(ajustarAlto);
        observador.observe(contenido, { box: 'border-box' });
        observador.observe(cabecera);
        ventana.addEventListener('resize', ajustarAlto);
        ajustarAlto();
        alLimpiar(() => {
          observador.disconnect();
          ventana.removeEventListener('resize', ajustarAlto);
        });
      },
    });
  }

  ngOnInit(): void {
    this.filtros.valueChanges.pipe(
      tap(() => {
        this.esperandoFiltros = true;
        this.prepararConsulta();
      }),
      debounceTime(230),
      takeUntilDestroyed(this.destruccion),
    ).subscribe(() => {
      this.esperandoFiltros = false;
      this.cargarBloque(0);
    });
    this.cargarBloque(0);
  }

  limpiar(): void {
    this.filtros.reset(filtrosIniciales);
  }

  ordenar(columna: Columna): void {
    this.direccion.set(this.orden() === columna && this.direccion() === 'asc' ? 'desc' : 'asc');
    this.orden.set(columna);
    this.actualizar();
  }

  actualizar(): void {
    this.prepararConsulta();
    if (!this.esperandoFiltros) this.cargarBloque(0);
  }

  cargarRango(evento: TableLazyLoadEvent): void {
    if (!this.visible() || this.esperandoFiltros || !this.total()) return;
    const primero = evento.first ?? 0;
    const ultimo = Math.min(evento.last ?? primero + this.porBloque, this.total());
    for (let inicio = Math.floor(primero / this.porBloque) * this.porBloque; inicio < ultimo; inicio += this.porBloque) {
      this.cargarBloque(inicio);
    }
  }

  reintentar(): void {
    const fallidos = [...this.fallidos];
    this.fallidos.clear();
    this.error.set('');
    if (!this.total()) this.cargando.set(true);
    for (const inicio of fallidos) this.cargarBloque(inicio);
  }

  abrirFila(fila: FilaVenta): void {
    if (fila.presencial) this.abrirVenta.emit(fila.folio);
    else if (fila.token) this.abrirRetiro.emit(fila.token);
  }

  presentacionEstado(estado: EstadoVenta): PresentacionEstado {
    return estados[estado];
  }

  presentacionEntrega(estado: EstadoEntrega): { texto: string; clase: string } {
    return estadosEntrega[estado] ?? estadosEntrega.sin_entrega;
  }

  abrirEntrega(fila: FilaVenta): void {
    if (fila.estado !== 'autorizado' || !fila.token || !patronTokenRetiro.test(fila.token)) return;
    this.avisoEntrega.set('');
    this.tokenEntrega.set(fila.token);
  }

  entregaRegistrada(ficha: FichaRetiroQr): void {
    this.tokenEntrega.set('');
    this.avisoEntrega.set(ficha.estado === 'cerrado'
      ? `Entrega completada para la compra ${ficha.folio}.`
      : `Entrega parcial registrada para la compra ${ficha.folio}.`);
    this.actualizar();
  }

  private prepararConsulta(): void {
    this.peticiones.unsubscribe();
    this.peticiones = new Subscription();
    this.solicitados.clear();
    this.completados.clear();
    this.fallidos.clear();
    this.tabla()?.resetScrollTop();
    this.filas.set([]);
    this.error.set('');
    this.cargando.set(true);
    this.filtrado.set(Object.values(this.filtros.getRawValue()).some((valor) => valor.trim() !== ''));
  }

  private cargarBloque(inicio: number): void {
    if (this.solicitados.has(inicio) || this.completados.has(inicio) || this.fallidos.has(inicio)) return;
    this.solicitados.add(inicio);
    let params = new HttpParams().set('offset', inicio).set('limite', this.porBloque)
      .set('orden', this.orden()).set('direccion', this.direccion());
    for (const [columna, texto] of Object.entries(this.filtros.getRawValue())) {
      const valor = texto.trim();
      if (valor) params = params.set(columna, valor);
    }
    this.peticiones.add(this.http.get<Ventas>('/api/mop/ventas', { params }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.solicitados.delete(inicio)),
    ).subscribe({
      next: (datos) => {
        const anteriores = this.filas();
        if (inicio > 0 && anteriores.length !== datos.total) {
          this.actualizar();
          return;
        }
        const filas = anteriores.length === datos.total ? anteriores.slice() : new Array<FilaVenta | undefined>(datos.total).fill(undefined);
        datos.filas.forEach((fila, indice) => filas[inicio + indice] = fila);
        this.completados.add(inicio);
        this.filas.set(filas);
        this.cargando.set(false);
      },
      error: (err) => {
        this.fallidos.add(inicio);
        this.error.set(mensajeError(err, 'No pudimos cargar las ventas.'));
        this.cargando.set(false);
      },
    }));
  }
}
