import { DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { afterNextRender, afterRenderEffect, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, Injector, input, OnInit, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { forkJoin, of, Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';
import { GraficoStockComponent, SaldoMaterial } from './grafico-stock.component';

type Opcion = { id: number; nombre: string };
type Cantidad = number | string;
type Modo = 'inicial' | 'produccion' | 'ajuste';
type Direccion = 'aumentar' | 'disminuir';
type SeleccionMaterial = number | 'todos';
type Respuesta<T> = { filas: T[] };
type SaldoApi = Omit<SaldoMaterial, 'saldo_inicial_m3' | 'fisico_m3' | 'reservado_m3' | 'disponible_m3'> & {
  saldo_inicial_m3: Cantidad | null;
  fisico_m3: Cantidad;
  reservado_m3: Cantidad;
  disponible_m3: Cantidad;
};
type Movimiento = {
  id: number;
  material: string;
  tipo: string;
  registrado_en: string;
  responsable: string;
  motivo: string;
  codigo_referencia: string | null;
  cambio_disponible_m3: Cantidad;
  saldo_disponible_m3: Cantidad;
};
type Historial = Respuesta<Movimiento> & { siguiente_antes_id: number | null };

const operaciones = {
  inicial: { titulo: 'Registrar saldo inicial', motivo: 'Ej. Conteo inicial en patio', exito: 'Saldo inicial registrado.' },
  produccion: { titulo: 'Registrar producción', motivo: 'Ej. Producción del turno de la mañana', exito: 'Producción registrada.' },
  ajuste: { titulo: 'Ajustar stock', motivo: 'Ej. Corrección de un error de digitación', exito: 'Ajuste de stock registrado.' },
} as const;

const nombresMovimiento: Record<string, string> = {
  inicial: 'Saldo inicial', produccion: 'Producción', ingreso: 'Entrada de stock', ajuste: 'Ajuste manual',
};

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-inventario-chancadora',
  imports: [FormatoDirective, DatePipe, DecimalPipe, FormsModule, RouterLink, EstadoVacioComponent, IconoComponent, GraficoStockComponent, MaterialComponent],
  templateUrl: './inventario-chancadora.component.html',
  styleUrl: './inventario-chancadora.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.inventario-compacto]': 'compacto()' },
})
export class InventarioChancadoraComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private readonly dialogoAjuste = viewChild<ElementRef<HTMLDialogElement>>('dialogoAjuste');
  private readonly errorMovimiento = viewChild<ElementRef<HTMLElement>>('errorMovimiento');
  private readonly mensajeExito = viewChild<ElementRef<HTMLElement>>('mensajeExito');
  private readonly filasHistorial = viewChild<ElementRef<HTMLElement>>('filasHistorial');
  private readonly tituloHistorial = viewChild<ElementRef<HTMLElement>>('tituloHistorial');
  private readonly api = '/api/flujo/';
  private peticionSaldos?: Subscription;
  private peticionHistorial?: Subscription;
  private botonAjuste?: HTMLElement;

  readonly ambitoChancadora = input(false);
  readonly tableroGestion = input(false);
  readonly usaTablero = computed(() => this.ambitoChancadora() || this.tableroGestion());
  readonly compacto = input(false);
  readonly permiteAjustes = input(false);
  readonly permiteAdministrar = input(false);
  readonly planta = signal<number | null>(null);
  readonly plantas = signal<Opcion[]>([]);
  private readonly plantasEditables = signal<Opcion[]>([]);
  readonly puedeEditarPlanta = computed(() => this.permiteAjustes()
    && (!this.tableroGestion() || this.plantasEditables().some((opcion) => opcion.id === this.planta())));
  readonly mostrarHistorial = signal(false);
  readonly nombrePlanta = computed(() => this.plantas().find((planta) => planta.id === this.planta())?.nombre);
  readonly catalogo = signal<Opcion[]>([]);
  readonly saldos = signal<SaldoMaterial[]>([]);
  readonly saldosEnPatio = computed(() => this.saldos().filter((saldo) => saldo.fisico_m3 > 0));
  readonly historial = signal<Movimiento[]>([]);
  readonly altoHistorial = signal<string | null>(null);
  readonly siguiente = signal<number | null>(null);
  readonly materialSeleccionado = signal<SeleccionMaterial | null>(null);
  readonly cargandoCatalogos = signal(false);
  readonly cargandoSaldos = signal(false);
  readonly cargandoHistorial = signal(false);
  readonly errorCatalogos = signal('');
  readonly errorSaldos = signal('');
  readonly errorHistorial = signal('');
  readonly aviso = signal('');
  readonly modo = signal<Modo | null>(null);
  readonly direccion = signal<Direccion | null>(null);
  readonly materialAjuste = signal<number | null>(null);
  readonly cantidad = signal<number | null>(null);
  readonly motivo = signal('');
  readonly guardando = signal(false);
  readonly errorAjuste = signal('');
  readonly cargando = computed(() => this.cargandoCatalogos() || this.cargandoSaldos() || this.cargandoHistorial());
  private readonly saldosPorMaterial = computed(() => new Map(this.saldos().map((fila) => [fila.material_id, fila])));
  readonly materialesSinInicio = computed(() => this.catalogo().filter((material) => !this.saldosPorMaterial().has(material.id)));
  readonly materialesConSaldo = computed(() => this.catalogo().filter((material) => this.saldosPorMaterial().has(material.id)));
  readonly materialesVista = computed(() => {
    const materiales = new Map(this.catalogo().map((material) => [material.id, { ...material, saldo: null as SaldoMaterial | null }]));
    for (const saldo of this.saldos()) materiales.set(saldo.material_id, { id: saldo.material_id, nombre: saldo.material, saldo });
    return [...materiales.values()].sort((a, b) => a.nombre.localeCompare(b.nombre, 'es-CL'));
  });
  readonly materialActivo = computed(() => this.materialesVista().find((material) => material.id === this.materialSeleccionado()));
  readonly saldosVisibles = computed(() => {
    if (this.materialSeleccionado() === 'todos') return this.saldos();
    const saldo = this.materialActivo()?.saldo;
    return saldo ? [saldo] : [];
  });
  readonly comparaMateriales = computed(() => this.compacto() && this.materialSeleccionado() === 'todos' && this.saldosVisibles().length > 1);
  readonly materialesAjuste = computed(() => this.modo() === 'inicial' ? this.materialesSinInicio() : this.materialesConSaldo());
  readonly operacion = computed(() => {
    const modo = this.modo();
    return modo ? operaciones[modo] : null;
  });
  readonly disponible = computed(() => this.saldosPorMaterial().get(this.materialAjuste() ?? 0)?.disponible_m3 ?? 0);
  readonly disminuye = computed(() => this.modo() === 'ajuste' && this.direccion() === 'disminuir');
  readonly excedeDisponible = computed(() => this.disminuye() && (this.cantidad() ?? 0) > this.disponible());
  readonly saldoPrevisto = computed(() => {
    const cambio = this.cantidad();
    if (!this.materialAjuste() || cambio === null || cambio < 0 || this.excedeDisponible() || (this.modo() === 'ajuste' && !this.direccion())) return null;
    return this.disponible() + (this.disminuye() ? -cambio : cambio);
  });
  readonly puedeGuardar = computed(() => {
    const cantidad = this.cantidad();
    const motivo = this.motivo().trim();
    return this.puedeEditarPlanta() && this.planta() && this.modo() && !this.guardando() && !this.cargandoSaldos() && !this.errorSaldos()
      && (this.modo() !== 'ajuste' || this.direccion() !== null)
      && this.materialesAjuste().some((opcion) => opcion.id === this.materialAjuste())
      && cantidad !== null && Number.isFinite(cantidad) && cantidad >= (this.modo() === 'inicial' ? 0 : 0.001)
      && cantidad <= 999999999.999 && Math.abs(cantidad * 1000 - Math.round(cantidad * 1000)) < 0.0000001
      && !this.excedeDisponible() && motivo.length > 0 && motivo.length <= 255;
  });

  constructor() {
    afterRenderEffect({
      read: (alLimpiar) => {
        if (!this.compacto()) return;
        const filas = this.filasHistorial()?.nativeElement;
        const contenido = filas?.closest('main');
        const documento = filas?.ownerDocument;
        const ventana = documento?.defaultView;
        if (!filas || !contenido || !documento || !ventana) return;

        const ajustarAlto = () => {
          const altoOcupado = contenido.getBoundingClientRect().bottom + ventana.scrollY - filas.getBoundingClientRect().height;
          const restante = Math.floor(documento.documentElement.clientHeight - altoOcupado);
          this.altoHistorial.set(`${Math.max(88, restante)}px`);
        };
        const observador = new ResizeObserver(ajustarAlto);
        observador.observe(contenido, { box: 'border-box' });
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
    this.actualizar();
  }

  actualizar(): void {
    this.cargandoCatalogos.set(true);
    this.errorCatalogos.set('');
    forkJoin({
      plantas: this.http.get<Respuesta<Opcion>>(this.api + 'plantas', { params: this.parametros() }),
      materiales: this.ambitoChancadora() ? of({ filas: [] }) : this.http.get<Respuesta<Opcion>>(this.api + 'materiales'),
      editables: this.tableroGestion()
        ? this.http.get<Respuesta<Opcion>>(this.api + 'plantas', { params: { ambito: 'gestion-stock' } })
        : of({ filas: [] }),
    }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: ({ plantas, materiales, editables }) => {
        this.plantas.set(plantas.filas.slice().sort((a, b) => a.nombre.localeCompare(b.nombre, 'es-CL')));
        this.plantasEditables.set(editables.filas);
        this.catalogo.set(materiales.filas.slice().sort((a, b) => a.nombre.localeCompare(b.nombre, 'es-CL')));
        this.cargandoCatalogos.set(false);
        const elegida = this.plantas().find((opcion) => opcion.id === this.planta())
          ?? this.plantas().find((opcion) => editables.filas.some((planta) => planta.id === opcion.id)) ?? this.plantas()[0];
        this.cambiarPlanta(elegida?.id ?? null);
      },
      error: (err) => {
        this.errorCatalogos.set(mensajeError(err, 'No pudimos cargar las plantas y los materiales.'));
        this.cargandoCatalogos.set(false);
      },
    });
  }

  cambiarPlanta(id: number | null): void {
    if (id !== this.planta()) {
      this.peticionSaldos?.unsubscribe();
      this.peticionHistorial?.unsubscribe();
      this.cerrarAjuste(false);
      this.aviso.set('');
      this.planta.set(id);
      this.saldos.set([]);
      this.historial.set([]);
      this.siguiente.set(null);
      this.cargandoSaldos.set(false);
      this.cargandoHistorial.set(false);
      this.errorSaldos.set('');
      this.errorHistorial.set('');
    }
    if (id) this.cargarSaldos(id);
  }

  abrirAjuste(modo: Modo, origen: EventTarget | null): void {
    if (!this.puedeEditarPlanta()) return;
    this.botonAjuste = origen instanceof HTMLElement ? origen : undefined;
    this.modo.set(modo);
    const materiales = this.materialesAjuste();
    const seleccionado = materiales.find((material) => material.id === this.materialSeleccionado());
    this.materialAjuste.set(seleccionado?.id ?? (materiales.length === 1 ? materiales[0].id : null));
    this.direccion.set(null);
    this.cantidad.set(null);
    this.motivo.set('');
    this.errorAjuste.set('');
    this.aviso.set('');
    afterNextRender(() => {
      const dialogo = this.dialogoAjuste()?.nativeElement;
      if (this.modo() === modo && dialogo && !dialogo.open) dialogo.showModal();
    }, { injector: this.inyector });
  }

  cerrarAjuste(enfocar = true): void {
    const dialogo = this.dialogoAjuste()?.nativeElement;
    if (dialogo?.open) dialogo.close();
    this.modo.set(null);
    this.errorAjuste.set('');
    if (enfocar) this.botonAjuste?.focus();
    this.botonAjuste = undefined;
  }

  manejarEscape(evento: Event): void {
    evento.preventDefault();
    if (!this.guardando()) this.cerrarAjuste();
  }

  guardar(): void {
    const planta = this.planta();
    const tipo = this.modo();
    const operacion = this.operacion();
    const cantidad = this.cantidad();
    const material = this.materialAjuste();
    if (!this.puedeGuardar() || !planta || !tipo || !operacion || cantidad === null || material === null) return;
    this.errorAjuste.set('');
    this.guardando.set(true);
    this.http.post(this.api + 'stock', {
      planta, tipo, nota: this.motivo().trim(),
      lineas: [{ material, cantidad: this.disminuye() ? -cantidad : cantidad }],
    }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: () => {
        this.guardando.set(false);
        this.cerrarAjuste(false);
        this.aviso.set(operacion.exito);
        afterNextRender(() => this.mensajeExito()?.nativeElement.focus(), { injector: this.inyector });
        this.seleccionarMaterial(material);
        this.cargarSaldos(planta, false);
      },
      error: (err) => {
        this.errorAjuste.set(mensajeError(err, 'No se pudo registrar el movimiento.'));
        this.guardando.set(false);
        afterNextRender(() => this.errorMovimiento()?.nativeElement.focus(), { injector: this.inyector });
        this.cargarSaldos(planta, false);
      },
    });
  }

  seleccionarMaterial(material: SeleccionMaterial): void {
    if (this.materialSeleccionado() !== material) {
      this.materialSeleccionado.set(material);
      this.historial.set([]);
    }
    this.cargarHistorial();
  }

  alternarHistorial(): void {
    this.mostrarHistorial.update((abierto) => !abierto);
    if (this.mostrarHistorial()) {
      this.seleccionarMaterial('todos');
      afterNextRender(() => this.tituloHistorial()?.nativeElement.focus(), { injector: this.inyector });
    } else {
      this.peticionHistorial?.unsubscribe();
      this.cargandoHistorial.set(false);
    }
  }

  cargarHistorial(antes: number | null = null): void {
    const planta = this.planta();
    if (!planta || this.ambitoChancadora() || (this.tableroGestion() && !this.mostrarHistorial())) return;
    this.peticionHistorial?.unsubscribe();
    this.cargandoHistorial.set(true);
    this.errorHistorial.set('');
    if (antes === null) this.siguiente.set(null);
    const params = this.parametrosHistorial();
    this.peticionHistorial = this.http.get<Historial>(this.api + 'movimientos', {
      params: antes === null ? params : params.set('antes_id', antes),
    }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        this.historial.set(antes === null ? datos.filas : [...this.historial(), ...datos.filas]);
        this.siguiente.set(datos.siguiente_antes_id ?? null);
        this.cargandoHistorial.set(false);
      },
      error: (err) => {
        this.errorHistorial.set(mensajeError(err, 'No pudimos cargar el historial.'));
        this.cargandoHistorial.set(false);
      },
    });
  }

  enlaceCsv(): string {
    return this.api + 'movimientos?' + this.parametrosHistorial().set('formato', 'csv').toString();
  }

  nombreMovimiento(tipo: string): string {
    return nombresMovimiento[tipo] ?? tipo;
  }

  numero(cantidad: Cantidad): number {
    return Number(cantidad);
  }

  private cargarSaldos(planta: number, recargarHistorial = true): void {
    this.peticionSaldos?.unsubscribe();
    this.cargandoSaldos.set(true);
    this.errorSaldos.set('');
    const params = this.parametros().set('planta_id', planta);
    this.peticionSaldos = this.http.get<Respuesta<SaldoApi>>(this.api + 'inventario', { params }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: ({ filas }) => {
        this.saldos.set(filas.map((fila) => ({
          material_id: fila.material_id, material: fila.material,
          saldo_inicial_m3: fila.saldo_inicial_m3 == null ? null : Number(fila.saldo_inicial_m3),
          fisico_m3: Number(fila.fisico_m3), reservado_m3: Number(fila.reservado_m3), disponible_m3: Number(fila.disponible_m3),
        })).sort((a, b) => a.material.localeCompare(b.material, 'es-CL')));
        this.cargandoSaldos.set(false);
        if (this.usaTablero()) {
          if (recargarHistorial) this.cargarHistorial();
          return;
        }
        if (this.materialSeleccionado() !== 'todos' && !this.materialActivo()) {
          this.seleccionarMaterial(this.saldos()[0]?.material_id ?? this.materialesVista()[0]?.id ?? 'todos');
        } else if (recargarHistorial) {
          this.cargarHistorial();
        }
      },
      error: (err) => {
        this.errorSaldos.set(mensajeError(err, 'No pudimos cargar el saldo de esta planta.'));
        this.cargandoSaldos.set(false);
        if (recargarHistorial && !this.ambitoChancadora()) this.cargarHistorial();
      },
    });
  }

  private parametros(): HttpParams {
    const params = new HttpParams();
    return this.ambitoChancadora() ? params.set('ambito', 'chancadora') : params;
  }

  private parametrosHistorial(): HttpParams {
    const planta = this.planta();
    const material = this.materialSeleccionado();
    const base = this.parametros().set('alcance', 'operativo');
    const params = planta === null ? base : base.set('planta_id', planta);
    return typeof material === 'number' ? params.set('material_id', material) : params;
  }
}
