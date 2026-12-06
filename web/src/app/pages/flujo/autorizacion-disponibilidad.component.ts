import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, inject, Injector, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { mensajeError } from '../../core/errores';
import { camionadas } from '../../core/materiales';
import { TramiteMunicipal } from '../../core/tramite-municipal';
import { correoValido, FormatoDirective, limpiarFormato, nombreValido } from '../../shared/formato.directive';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';
import { cantidadEnMilesimas, normalizarRut } from './compra-directa.component';

type Existencia = { plantaId: number; materialId: number; nombre: string; disponibleM3: number; precioUnitarioClp: number };
type Opciones = { plantas: { id: number; nombre: string }[]; materiales: Existencia[] };
type Cantidades = { solicitada: string; aprobada: string };
type ErroresCliente = Partial<Record<'rut' | 'nombre' | 'apellido' | 'celular' | 'correo', string>>;
type Presupuesto = {
  fecha: string; cliente: string; planta: string; total: number;
  lineas: { nombre: string; m3: number; precio: number; subtotal: number; camiones: string }[];
};

@Component({
  selector: 'app-autorizacion-disponibilidad',
  imports: [FormsModule, FormatoDirective, CurrencyPipe, DatePipe, DecimalPipe, IconoComponent, MaterialComponent],
  templateUrl: './autorizacion-disponibilidad.component.html',
  styleUrl: './tramites-municipales.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AutorizacionDisponibilidadComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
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
  readonly presupuesto = signal<Presupuesto | null>(null);
  readonly errores = signal<ErroresCliente>({});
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
      cambio.aprobada = cantidad ? String(Math.min(cantidad / 1000, m.disponibleM3)).replace('.', ',') : '';
    }
    this.cantidades.update(datos => ({ ...datos, [m.materialId]: cambio }));
  }

  /** Imprime lo que costaría, sin guardar nada ni apartar material. */
  imprimirPresupuesto(): void {
    const lineas = this.filas().filter((m) => !m.invalida && (m.aprobada ?? 0) > 0).map((m) => ({
      nombre: m.nombre, m3: (m.aprobada ?? 0) / 1000, precio: m.precioUnitarioClp, subtotal: m.subtotal, camiones: camionadas((m.aprobada ?? 0) / 1000),
    }));
    if (!lineas.length || this.filas().some((m) => m.invalida)) {
      this.error.set('Indica los m³ de cada material para preparar el presupuesto. Deben caber en el stock disponible.');
      return;
    }
    this.error.set('');
    const planta = this.opciones()?.plantas.find((p) => p.id === this.plantaId())?.nombre ?? '';
    const cliente = [this.cliente.nombre, this.cliente.apellido].map((v) => v.trim()).filter(Boolean).join(' ');
    const fecha = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date());
    this.presupuesto.set({ fecha, cliente, planta, total: lineas.reduce((t, l) => t + l.subtotal, 0), lineas });
    afterNextRender(() => window.print(), { injector: this.inyector });
  }

  /** Al corregir un dato se quitan los avisos rojos; se revisan de nuevo al guardar. */
  limpiarErrores(): void { if (Object.keys(this.errores()).length) this.errores.set({}); }

  digitarCelular(campo: HTMLInputElement): void {
    campo.value = limpiarFormato('celular', campo.value);
    this.cliente.celular = campo.value;
  }

  guardar(): void {
    if (this.enviando()) return;
    const rut = normalizarRut(this.cliente.rut);
    const errores: ErroresCliente = {};
    if (!rut) errores.rut = 'Revisa el RUT: el dígito verificador no coincide.';
    if (!nombreValido(this.cliente.nombre)) errores.nombre = 'Escribe el nombre solo con letras.';
    if (!nombreValido(this.cliente.apellido)) errores.apellido = 'Escribe el apellido solo con letras.';
    if (this.cliente.celular && !/^[0-9]{9}$/.test(this.cliente.celular)) errores.celular = 'El celular debe tener 9 dígitos, por ejemplo 912345678.';
    if (this.cliente.correo.trim() && !correoValido(this.cliente.correo)) errores.correo = 'Revisa el correo, por ejemplo nombre@gmail.com.';
    this.errores.set(errores);
    if (!rut || Object.keys(errores).length) { this.error.set('Revisa los datos marcados en rojo.'); return; }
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
