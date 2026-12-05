import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize, forkJoin } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FichaRetiroQr } from '../../core/retiro-qr';
import { IconoComponent } from '../../shared/icono.component';

type Catalogo = { filas: { id: number; nombre?: string; patente?: string }[] };
type ModoEntrega = 'total' | 'parcial';

@Component({
  selector: 'app-registrar-entrega-retiro',
  imports: [DecimalPipe, FormsModule, IconoComponent],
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
  readonly contingencia = signal(false);
  readonly referenciaContingencia = signal('');
  readonly fecha = signal(this.fechaLocal());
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
  readonly volumenCarga = computed(() => this.lineas().reduce((total, linea) => total + linea.cantidad, 0));
  readonly saldoTrasCarga = computed(() => Math.max(0,
    this.materiales().reduce((total, material) => total + material.pendienteM3, 0) - this.volumenCarga()));
  readonly indicacion = computed(() => {
    if (!this.modo()) return 'Elige cuánto vas a entregar.';
    if (!this.cantidadesValidas()) return 'Corrige las cantidades de la carga.';
    if (!this.lineas().length) return 'Escribe la cantidad que cargas de al menos un material.';
    if (!this.fecha() || !this.chofer() || !this.vehiculo()) return 'Completa la fecha, el chofer y el vehículo.';
    if (this.contingencia() && !this.referenciaContingencia().trim()) return 'Escribe la referencia del registro en papel.';
    if (!this.rut().trim() || !this.folio().trim()) return 'Completa el RUT y el folio del comprobante.';
    if (!this.identidadVerificada()) return 'Marca la casilla cuando hayas revisado ambos documentos.';
    return '';
  });
  readonly puedeGuardar = computed(() => this.compra().puedeEntregar && !this.cargando() && !this.guardando()
    && !this.errorCatalogos() && !this.indicacion());

  ngOnInit(): void {
    const compra = this.compra();
    this.rut.set(compra.rut ?? '');
    this.folio.set(compra.comprobante?.folio ?? '');
    this.cargarCatalogos();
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
    if (!this.puedeGuardar()) return;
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
      referenciaContingencia: this.contingencia() ? this.referenciaContingencia().trim() : '',
    }).pipe(takeUntilDestroyed(this.destruccion), finalize(() => {
      this.guardando.set(false);
      this.procesando.emit(false);
    })).subscribe({
      next: (compra) => this.entregado.emit(compra),
      error: (err) => this.errorEntrega.set(mensajeError(err, 'No se pudo registrar la entrega.')),
    });
  }

  private fechaLocal(): string {
    const ahora = new Date();
    return new Date(ahora.getTime() - ahora.getTimezoneOffset() * 60_000).toISOString().slice(0, 10);
  }
}
