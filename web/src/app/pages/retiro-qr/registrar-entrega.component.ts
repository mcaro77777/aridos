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
  /** Lo común es que el camión lleve todo lo pendiente; la planta cambia a «una parte» si no cabe. */
  readonly modo = signal<ModoEntrega | null>('total');
  readonly cargando = signal(false);
  readonly guardando = signal(false);
  readonly errorCatalogos = signal('');
  readonly errorEntrega = signal('');
  readonly folio = signal('');
  readonly rut = signal('');
  readonly identidadVerificada = signal(false);
  /** El cliente indica el conductor y la patente; si no están en el catálogo, se agregan al guardar. */
  readonly conductor = signal('');
  readonly patenteEscrita = signal('');
  readonly chofer = computed(() => {
    const nombre = this.conductor().trim().replace(/\s+/g, ' ').toLocaleLowerCase('es-CL');
    return this.choferes().find((c) => (c.nombre ?? '').toLocaleLowerCase('es-CL') === nombre)?.id ?? null;
  });
  readonly patenteNormalizada = computed(() => this.patenteEscrita().toUpperCase().replace(/[\s.·-]/g, ''));
  readonly vehiculo = computed(() => this.vehiculos().find((v) => (v.patente ?? '').toUpperCase().replace(/[\s.·-]/g, '') === this.patenteNormalizada())?.id ?? null);
  readonly patenteValida = computed(() => /^(?=.*[A-Z])(?=.*\d)[A-Z0-9]{5,6}$/.test(this.patenteNormalizada()));
  /** Avisa si el camión o el conductor no son los que anotó el MOP al timbrar el CIM. */
  readonly distintoDelMop = computed(() => {
    const c = this.compra();
    if (!c.patenteAutorizada) return '';
    const patente = this.patenteNormalizada() && this.patenteNormalizada() !== c.patenteAutorizada;
    const nombre = (v: string) => v.trim().replace(/\s+/g, ' ').toLocaleUpperCase('es-CL');
    const conductor = this.conductor().trim() && nombre(this.conductor()) !== nombre(c.conductorAutorizado ?? '');
    if (!patente && !conductor) return '';
    return 'Ojo: el MOP autorizó ' + (patente ? 'el camión ' + c.patenteAutorizada : '') + (patente && conductor ? ' y ' : '') +
      (conductor ? 'al conductor ' + c.conductorAutorizado : '') + '. Confirma con el cliente antes de cargar.';
  });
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
  /** El folio se escribe leyendo el CIM timbrado (o el comprobante de retiro); la pantalla avisa si coincide. */
  readonly folioCoincide = computed(() => {
    const escrito = this.folio().trim().toUpperCase();
    const esperados = [this.compra().comprobante?.folio ?? '', this.compra().cim ?? ''].filter(Boolean).map((f) => f.toUpperCase());
    return !!escrito && esperados.includes(escrito);
  });
  readonly patente = computed(() => this.vehiculos().find((v) => v.id === this.vehiculo())?.patente ?? this.patenteNormalizada());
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
    if (!this.modo()) return 'Elige cuánto lleva este camión.';
    if (!this.cantidadesValidas()) return 'Corrige las cantidades de la carga.';
    if (!this.lineas().length) return 'Escribe la cantidad que cargas de al menos un material.';
    if (!this.fecha() || !this.conductor().trim() || !this.patenteEscrita().trim()) return 'Escribe la patente y el conductor que te indica el cliente.';
    if (!this.vehiculo() && !this.patenteValida()) return 'Revisa la patente: 5 o 6 letras y números, por ejemplo BBBB12.';
    if (!this.fechaValida()) return 'La fecha de carga debe estar entre la emisión del comprobante y hoy.';
    if (!this.folio().trim()) return this.compra().cim ? 'Escribe el folio del CIM que te muestra el cliente.' : 'Escribe el folio del comprobante de retiro.';
    if (!this.folioCoincide()) return 'El folio no coincide con este retiro. Revisa el número; si sigue sin coincidir, no entregues y llama al MOP.';
    if (!this.identidadVerificada()) return 'Marca la casilla cuando hayas revisado la cédula y el timbre.';
    return '';
  });
  readonly puedeGuardar = computed(() => this.compra().puedeEntregar && !this.cargando() && !this.guardando()
    && !this.errorCatalogos() && !this.indicacion());

  ngOnInit(): void {
    // El RUT del titular se muestra para compararlo con la cédula; el folio se digita desde el papel timbrado.
    this.rut.set(this.compra().rut ?? '');
    this.folio.set('');
    // El MOP ya anotó el camión y el conductor al timbrar el CIM.
    this.patenteEscrita.set(this.compra().patenteAutorizada ?? '');
    this.conductor.set(this.compra().conductorAutorizado ?? '');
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
      chofer: this.chofer() ?? 0,
      vehiculo: this.vehiculo() ?? 0,
      conductor: this.chofer() ? '' : this.conductor().trim(),
      patente: this.vehiculo() ? '' : this.patenteEscrita().trim(),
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
