import { CurrencyPipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { mensajeError } from '../../core/errores';
import { TramiteMunicipal } from '../../core/tramite-municipal';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';
import { cantidadEnMilesimas, normalizarRut } from './compra-directa.component';

type Existencia = { plantaId: number; materialId: number; nombre: string; disponibleM3: number; precioUnitarioClp: number };
type Opciones = { plantas: { id: number; nombre: string }[]; materiales: Existencia[] };
type Cantidades = { solicitada: string; aprobada: string };

@Component({
  selector: 'app-autorizacion-disponibilidad',
  imports: [FormsModule, CurrencyPipe, DecimalPipe, IconoComponent, MaterialComponent],
  templateUrl: './autorizacion-disponibilidad.component.html',
  styleUrl: './tramites-municipales.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AutorizacionDisponibilidadComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private operacion = '';
  private huella = '';
  private readonly cantidades = signal<Record<number, Cantidades>>({});
  readonly creado = output<TramiteMunicipal>();
  readonly procesando = output<boolean>();
  readonly cancelar = output<void>();
  readonly opciones = signal<Opciones | null>(null);
  readonly plantaId = signal<number | null>(null);
  readonly enviando = signal(false);
  readonly error = signal('');
  cliente = { rut: '', nombre: '', apellido: '', correo: '', celular: '' };
  readonly filas = computed(() => (this.opciones()?.materiales ?? []).filter((m) =>
    m.plantaId === this.plantaId() && m.precioUnitarioClp > 0 && m.disponibleM3 > 0).map((m) => {
    const valores = this.cantidades()[m.materialId] ?? { solicitada: '', aprobada: '' };
    const solicitada = cantidadEnMilesimas(valores.solicitada);
    const aprobada = cantidadEnMilesimas(valores.aprobada);
    const invalida = solicitada === null || aprobada === null || (solicitada > 0 && aprobada === 0)
      || (aprobada ?? 0) > (solicitada ?? 0) || (aprobada ?? 0) > Math.round(m.disponibleM3 * 1000);
    const subtotal = aprobada === null ? 0 : Number((BigInt(aprobada) * BigInt(m.precioUnitarioClp) + 500n) / 1000n);
    return { ...m, valores, solicitada, aprobada, invalida, subtotal };
  }));
  readonly total = computed(() => this.filas().reduce((t, fila) => t + fila.subtotal, 0));

  ngOnInit(): void { this.cargarOpciones(); }

  cargarOpciones(): void {
    this.error.set('');
    this.http.get<Opciones>('/api/tramites-municipales/opciones').pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: datos => {
        this.opciones.set(datos);
        if (datos.plantas.length === 1) this.plantaId.set(datos.plantas[0].id);
      },
      error: err => this.error.set(mensajeError(err, 'No pudimos consultar las existencias.')),
    });
  }

  cambiarPlanta(id: number | null): void {
    this.plantaId.set(id);
    this.cantidades.set({});
  }

  editarCantidad(m: Existencia, campo: keyof Cantidades, valor: string): void {
    const actual = this.cantidades()[m.materialId] ?? { solicitada: '', aprobada: '' };
    const cambio = { ...actual, [campo]: valor };
    if (campo === 'solicitada') {
      const cantidad = cantidadEnMilesimas(valor);
      cambio.aprobada = cantidad ? String(Math.min(cantidad / 1000, m.disponibleM3)) : '';
    }
    this.cantidades.update(datos => ({ ...datos, [m.materialId]: cambio }));
  }

  digitarCelular(campo: HTMLInputElement): void {
    campo.value = campo.value.replace(/\D/g, '');
    this.cliente.celular = campo.value;
  }

  guardar(): void {
    if (this.enviando()) return;
    const rut = normalizarRut(this.cliente.rut);
    if (!rut) { this.error.set('Revisa el RUT y su dígito verificador.'); return; }
    const lineas = this.filas().filter(m => (m.solicitada ?? 0) > 0).map(m => ({
      material: m.materialId, cantidad: (m.aprobada ?? 0) / 1000, solicitada: (m.solicitada ?? 0) / 1000,
    }));
    if (!this.plantaId() || !lineas.length || this.total() <= 0 || this.filas().some(m => m.invalida)) {
      this.error.set('Indica los m³ solicitados y aprobados. La aprobación debe caber en el stock disponible.'); return;
    }
    const datos = { ...this.cliente, rut, plantaId: this.plantaId(), total: this.total(), lineas };
    const huella = JSON.stringify(datos);
    if (this.huella !== huella) { this.huella = huella; this.operacion = crypto.randomUUID(); }
    this.enviando.set(true);
    this.procesando.emit(true);
    this.error.set('');
    this.http.post<TramiteMunicipal>('/api/tramites-municipales', { ...datos, operacion: this.operacion })
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: tramite => { this.procesando.emit(false); this.enviando.set(false); this.creado.emit(tramite); },
        error: err => {
          this.procesando.emit(false);
          this.enviando.set(false);
          this.error.set(mensajeError(err, 'No pudimos confirmar la autorización. Reintenta con los mismos datos.'));
        },
      });
  }
}
