import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize, forkJoin } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FichaRetiroQr } from '../../core/retiro-qr';

const diaRapaNui = (instante: Date) => new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(instante);
import { camionadas } from '../../core/materiales';
import { AyudaComponent } from '../../shared/ayuda.component';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';

type Catalogo = { filas: { id: number; nombre?: string; patente?: string }[] };
type ModoEntrega = 'total' | 'parcial';

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-registrar-entrega-retiro',
  imports: [FormatoDirective, DecimalPipe, FormsModule, IconoComponent, MaterialComponent, AyudaComponent],
  templateUrl: './registrar-entrega.component.html',
  styleUrl: './registrar-entrega.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RegistrarEntregaComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly api = '/api/flujo/';
  private readonly operacion = crypto.randomUUID();

  readonly compra = input.required<FichaRetiroQr>();
  readonly entregado = output<FichaRetiroQr>();
  readonly cancelar = output<void>();
  readonly procesando = output<boolean>();
  readonly choferes = signal<Catalogo['filas']>([]);
  readonly vehiculos = signal<Catalogo['filas']>([]);
  readonly cantidades = signal<Record<number, number | null>>({});
  readonly modo = signal<ModoEntrega | null>(null);
  readonly cargando = signal(false);
  readonly guardando = signal(false);
  readonly errorCatalogos = signal('');
  readonly errorEntrega = signal('');
  readonly folio = signal('');
  readonly rut = signal('');
  readonly identidadVerificada = signal(false);
  readonly chofer = signal<number | null>(null);
  readonly vehiculo = signal<number | null>(null);
  readonly fecha = signal(diaRapaNui(new Date()));
  /** Segundo paso: la planta revisa el resumen de la carga antes de registrarla. */
  readonly revisando = signal(false);
  readonly hoy = diaRapaNui(new Date());
  readonly fechaMinima = computed(() => {
    const emitido = this.compra().comprobante?.emitidoEn;
    return emitido ? diaRapaNui(new Date(emitido)) : null;
  });
  readonly fechaValida = computed(() => {
    const fecha = this.fecha();
    const minima = this.fechaMinima();
    return /^\d{4}-\d{2}-\d{2}$/.test(fecha) && fecha <= this.hoy && (!minima || fecha >= minima);
  });
  /** El folio se escribe leyendo el comprobante timbrado; la pantalla avisa si coincide. */
  readonly folioCoincide = computed(() => {
    const esperado = this.compra().comprobante?.folio ?? '';
    return !!esperado && this.folio().trim().toUpperCase() === esperado.toUpperCase();
  });
  readonly patente = computed(() => this.vehiculos().find((v) => v.id === this.vehiculo())?.patente ?? '');
  camion(m3: number): string { return camionadas(m3); }

  readonly detalleCarga = computed(() => this.lineas().map((linea) => {
    const material = this.materiales().find((m) => m.materialId === linea.material);
    return { nombre: material?.material ?? '', cantidad: linea.cantidad };
  }));
  readonly materiales = computed(() => this.compra().materiales.filter((material) => material.pendienteM3 > 0));
  readonly lineas = computed(() => this.materiales().map((material) => ({
    material: material.materialId, cantidad: this.modo() === 'total' ? material.pendienteM3 : this.cantidades()[material.materialId] ?? 0,
  })).filter((linea) => linea.cantidad > 0));
  readonly cantidadesValidas = computed(() => this.materiales().every((material) => {
    if (this.modo() === 'total') return true;
    const cantidad = this.cantidades()[material.materialId] ?? 0;
    return Number.isFinite(cantidad) && cantidad >= 0 && cantidad <= material.pendienteM3
      && Math.abs(cantidad * 1000 - Math.round(cantidad * 1000)) < 0.0000001;
  }));
  readonly totalPendiente = computed(() => this.materiales().reduce((total, material) => total + material.pendienteM3, 0));
  readonly volumenCarga = computed(() => this.lineas().reduce((total, linea) => total + linea.cantidad, 0));
  readonly saldoTrasCarga = computed(() => Math.max(0,
    this.materiales().reduce((total, material) => total + material.pendienteM3, 0) - this.volumenCarga()));
  readonly indicacion = computed(() => {
    if (!this.modo()) return 'Elige cuánto vas a entregar.';
    if (!this.cantidadesValidas()) return 'Corrige las cantidades de la carga.';
    if (!this.lineas().length) return 'Escribe la cantidad que cargas de al menos un material.';
    if (!this.fecha() || !this.chofer() || !this.vehiculo()) return 'Completa la fecha, el chofer y el vehículo.';
    if (!this.fechaValida()) return 'La fecha de carga debe estar entre la emisión del comprobante y hoy.';
    if (!this.folio().trim()) return 'Escribe el folio que aparece en el comprobante timbrado.';
    if (!this.folioCoincide()) return 'El folio escrito no coincide con este retiro. Revisa el papel timbrado.';
    if (!this.identidadVerificada()) return 'Marca la casilla cuando hayas revisado ambos documentos.';
    return '';
  });
  readonly puedeGuardar = computed(() => this.compra().puedeEntregar && !this.cargando() && !this.guardando()
    && !this.errorCatalogos() && !this.indicacion());

  ngOnInit(): void {
    // El RUT del titular se muestra para compararlo con la cédula; el folio se digita desde el papel timbrado.
    this.rut.set(this.compra().rut ?? '');
    this.folio.set('');
    this.cargarCatalogos();
  }

  revisar(): void {
    if (this.puedeGuardar()) this.revisando.set(true);
  }

  cargarCatalogos(): void {
    this.cargando.set(true);
    this.errorCatalogos.set('');
    forkJoin({
      choferes: this.http.get<Catalogo>(this.api + 'choferes'),
      vehiculos: this.http.get<Catalogo>(this.api + 'vehiculos'),
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.cargando.set(false))).subscribe({
      next: ({ choferes, vehiculos }) => {
        this.choferes.set(choferes.filas);
        this.vehiculos.set(vehiculos.filas);
      },
      error: (err) => this.errorCatalogos.set(mensajeError(err, 'No pudimos cargar los choferes y vehículos.')),
    });
  }

  cambiarCantidad(id: number, cantidad: number | null): void {
    this.cantidades.update((actuales) => ({ ...actuales, [id]: cantidad }));
  }

  registrar(): void {
    if (!this.puedeGuardar() || !this.revisando()) return;
    this.errorEntrega.set('');
    this.guardando.set(true);
    this.procesando.emit(true);
    this.http.post<FichaRetiroQr>(this.api + 'retiro-qr/' + encodeURIComponent(this.compra().token) + '/entregar', {
      operacion: this.operacion,
      rut: this.rut().trim(),
      identidadVerificada: this.identidadVerificada(),
      folioComprobante: this.folio().trim(),
      fecha: this.fecha(),
      chofer: this.chofer(),
      vehiculo: this.vehiculo(),
      lineas: this.lineas(),
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => {
      this.guardando.set(false);
      this.procesando.emit(false);
    })).subscribe({
      next: (compra) => this.entregado.emit(compra),
      error: (err) => {
        this.revisando.set(false);
        this.errorEntrega.set(mensajeError(err, 'No se pudo registrar la entrega.'));
      },
    });
  }
}
