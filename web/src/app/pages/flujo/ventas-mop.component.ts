import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { afterRenderEffect, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, input, OnInit, output, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, ParamMap, RouterLink } from '@angular/router';
import { Table, TableModule } from 'primeng/table';
import type { TableLazyLoadEvent } from 'primeng/types/table';
import { debounceTime, distinctUntilChanged, finalize, map, Subscription, tap } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoRetiroQr, estadosRetiroQr, ResumenRetiroQr } from '../../core/retiro-qr';
import { IconoComponent } from '../../shared/icono.component';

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
  compradoM3: number;
  entregadoM3: number;
};
type Ventas = { filas: FilaVenta[]; total: number };
type Columna = keyof typeof filtrosIniciales;
type ConfigColumna = { clave: Columna; titulo: string; ejemplo?: string; adicional?: boolean };
type PresentacionEstado = { texto: string; accion: string; tono: string; etiqueta?: string; icono?: string };

const filtrosIniciales = { folio: '', fecha: '', cliente: '', rut: '', celular: '', correo: '', estado: '', planta: '', avance: '', estadoEntrega: '', monto: '' };
const etapasResumen = {
  todas: 'Ventas del resumen', iniciadas: 'Ventas iniciadas', pendientesPago: 'Ventas pendientes de pago',
  pendientesValidacion: 'Ventas pendientes de validar', autorizadas: 'Ventas autorizadas para retiro',
  retiradas: 'Ventas retiradas', pagadas: 'Ventas pagadas',
};
function seleccionResumen(parametros: ParamMap) {
  const etapa = parametros.get('etapa');
  if (!etapa || !Object.hasOwn(etapasResumen, etapa)) return null;
  const id = parametros.get('materialId') ?? '';
  const materialId = /^[1-9]\d*$/.test(id) ? id : '';
  const material = materialId ? parametros.get('material')?.trim() || 'Material seleccionado' : '';
  const modoPago = parametros.get('simulado');
  const simulado = modoPago === '0' || modoPago === '1' ? modoPago : null;
  const categoria = etapasResumen[etapa as keyof typeof etapasResumen];
  const titulo = [categoria, material, simulado === '1' ? 'Pago simulado' : simulado === '0' ? 'Pago real' : ''].filter(Boolean).join(' · ');
  return { etapa, materialId, simulado, titulo };
}
const estadosEntrega: Record<EstadoEntrega, { texto: string; clase: string }> = {
  sin_entrega: { texto: 'Sin entrega', clase: '' },
  parcial: { texto: 'Parcial', clase: 'insignia--parcial' },
  completa: { texto: 'Completa', clase: 'insignia--confirmada' },
};
const estados: Record<EstadoVenta, PresentacionEstado> = {
  pendiente_validacion: { texto: estadosRetiroQr.pendiente_validacion, etiqueta: 'Por validar', accion: 'Revisar y emitir', icono: 'cheque', tono: 'parcial' },
  autorizado: { texto: estadosRetiroQr.autorizado, etiqueta: 'Autorizado', accion: 'Ver e imprimir', icono: 'imprimir', tono: 'confirmada' },
  cerrado: { texto: estadosRetiroQr.cerrado, etiqueta: 'Retirado', accion: 'Ver retiro', tono: 'confirmada' },
  revocado: { texto: estadosRetiroQr.revocado, etiqueta: 'Revocado', accion: 'Ver detalle', tono: 'anulada' },
  pago_no_vigente: { texto: estadosRetiroQr.pago_no_vigente, etiqueta: 'Sin vigencia', accion: 'Ver detalle', tono: 'anulada' },
  pendiente: { texto: 'Pago pendiente', etiqueta: 'Por pagar', accion: 'Ver pago', tono: 'parcial' },
  en_revision: { texto: 'Pago en revisión', etiqueta: 'En revisión', accion: 'Ver pago', tono: 'parcial' },
  rechazado: { texto: 'Pago rechazado', etiqueta: 'Rechazado', accion: 'Ver detalle', tono: 'anulada' },
  anulado: { texto: 'Venta anulada', etiqueta: 'Anulada', accion: 'Ver detalle', tono: 'anulada' },
  confirmado: { texto: 'Pago confirmado', etiqueta: 'Pagado', accion: 'Ver detalle', tono: 'confirmada' },
};

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-ventas-mop',
  imports: [FormatoDirective, CurrencyPipe, DatePipe, DecimalPipe, IconoComponent, ReactiveFormsModule, RouterLink, TableModule],
  templateUrl: './ventas-mop.component.html',
  styleUrl: './ventas-mop.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class VentasMopComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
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
    { clave: 'rut', titulo: 'RUT', adicional: true },
    { clave: 'celular', titulo: 'Celular', adicional: true },
    { clave: 'correo', titulo: 'Correo', adicional: true },
    { clave: 'estado', titulo: 'Pago y retiro' },
    { clave: 'planta', titulo: 'Planta', adicional: true },
    { clave: 'avance', titulo: 'Avance', ejemplo: '%', adicional: true },
    { clave: 'estadoEntrega', titulo: 'Estado de entrega' },
    { clave: 'monto', titulo: 'Monto' },
  ];
  readonly seleccion = signal<ReturnType<typeof seleccionResumen>>(null);
  readonly ventaConsultada = signal<FilaVenta | null>(null);
  readonly muestraVolumen = computed(() => {
    const seleccion = this.seleccion();
    return !!seleccion && (!!seleccion.materialId || (seleccion.etapa === 'pagadas' && seleccion.simulado === null));
  });
  readonly cantidadColumnas = computed(() => this.columnas.length + (this.muestraVolumen() ? 2 : 1));
  readonly opcionesEstado = Object.entries(estados);
  readonly opcionesEstadoEntrega = Object.entries(estadosEntrega);
  readonly filas = signal<(FilaVenta | undefined)[]>([]);
  readonly total = computed(() => this.filas().length);
  readonly orden = signal<Columna>('fecha');
  readonly direccion = signal<'asc' | 'desc'>('desc');
  readonly filtrosAplicados = signal('');
  readonly todasLasColumnas = signal(false);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly altoFila = signal(48);
  readonly porBloque = 40;
  readonly altoVista = computed(() => {
    const chromeTabla = this.altoEncabezado() + this.altoBarraHorizontal();
    const deseado = chromeTabla + Math.max(1, this.total()) * this.altoFila();
    return `${Math.min(deseado, Math.max(chromeTabla + this.altoFila(), this.altoDisponible()))}px`;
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
          // PrimeNG necesita el mismo alto de fila que el diseño activo para calcular el desplazamiento.
          this.altoFila.set(parseFloat(ventana.getComputedStyle(tabla).getPropertyValue('--alto-fila')) || 48);
          const ocupado = contenido.getBoundingClientRect().bottom + ventana.scrollY - area.getBoundingClientRect().height;
          this.altoDisponible.set(Math.floor(tabla.ownerDocument.documentElement.clientHeight - ocupado));
          this.altoEncabezado.set(cabecera.offsetHeight);
          this.altoBarraHorizontal.set(area.offsetHeight - area.clientHeight);
        };
        const observador = new ResizeObserver(ajustarAlto);
        observador.observe(tabla);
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
    this.ruta.queryParamMap.pipe(
      map(seleccionResumen),
      distinctUntilChanged((a, b) => a?.etapa === b?.etapa && a?.materialId === b?.materialId && a?.titulo === b?.titulo),
      takeUntilDestroyed(this.destruccion),
    ).subscribe((seleccion) => {
      this.seleccion.set(seleccion);
      this.actualizar();
    });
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
    const valores = this.filtros.getRawValue();
    const aplicados = this.columnas.flatMap(({ clave, titulo }) => {
      const valor = valores[clave].trim();
      if (!valor) return [];
      const opcion = clave === 'estado' ? estados[valor as EstadoVenta] :
        clave === 'estadoEntrega' ? estadosEntrega[valor as EstadoEntrega] : undefined;
      return [`${titulo}: ${opcion?.texto ?? valor}`];
    });
    this.filtrosAplicados.set(aplicados.join(' · '));
  }

  private cargarBloque(inicio: number): void {
    if (this.solicitados.has(inicio) || this.completados.has(inicio) || this.fallidos.has(inicio)) return;
    this.solicitados.add(inicio);
    let params = new HttpParams().set('offset', inicio).set('limite', this.porBloque)
      .set('orden', this.orden()).set('direccion', this.direccion());
    const seleccion = this.seleccion();
    if (seleccion) {
      params = params.set('etapa', seleccion.etapa);
      if (seleccion.materialId) params = params.set('materialId', seleccion.materialId);
      if (seleccion.simulado !== null) params = params.set('simulado', seleccion.simulado);
    }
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
