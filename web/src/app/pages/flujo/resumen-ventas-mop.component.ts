import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

type AvanceRetiro = { compradoM3: number; entregadoM3: number; porcentaje: number };
type Etapa = 'pendientesPago' | 'pendientesValidacion' | 'autorizadas' | 'retiradas';
const etapas: { clave: Etapa; nombre: string; icono: string }[] = [
  { clave: 'pendientesPago', nombre: 'Por confirmar pago', icono: 'tarjeta' },
  { clave: 'pendientesValidacion', nombre: 'Por validar en MOP', icono: 'solicitudes' },
  { clave: 'autorizadas', nombre: 'Listas para retiro', icono: 'camion' },
  { clave: 'retiradas', nombre: 'Retiradas por completo', icono: 'cheque' },
];

type ResumenVentasMop = {
  iniciadas: number;
  pendientesValidacion: number;
  pendientesPago: number;
  autorizadas: number;
  retiradas: number;
  avanceGeneral: AvanceRetiro;
  materiales: (AvanceRetiro & { materialId: number; material: string; pendienteM3: number })[];
  cobros: { realClp: number; simuladoClp: number };
  stock: { fisicoM3: number; disponibleM3: number; reservadoM3: number };
};

@Component({
  selector: 'app-resumen-ventas-mop',
  imports: [DecimalPipe, RouterLink, EstadoVacioComponent, IconoComponent],
  templateUrl: './resumen-ventas-mop.component.html',
  styleUrl: './resumen-ventas-mop.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ResumenVentasMopComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  readonly resumen = signal<ResumenVentasMop | null>(null);
  readonly cargando = signal(false);
  readonly error = signal('');
  readonly etapas = etapas;
  readonly totalVentas = computed(() => {
    const datos = this.resumen();
    return datos ? datos.iniciadas + datos.autorizadas + datos.retiradas : 0;
  });
  readonly materiales = computed(() => [...(this.resumen()?.materiales ?? [])]
    .sort((a, b) => b.pendienteM3 - a.pendienteM3 || a.material.localeCompare(b.material, 'es-CL')));

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    if (this.cargando()) return;
    this.error.set('');
    this.cargando.set(true);
    this.http.get<ResumenVentasMop>('/api/mop/resumen').pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (resumen) => this.resumen.set(resumen),
      error: (error) => this.error.set(mensajeError(error, 'No pudimos cargar el resumen de ventas.')),
    });
  }

  proporcion(parte: number, total: number): number {
    return total > 0 ? Math.min(100, Math.max(0, 100 * parte / total)) : 0;
  }
}
