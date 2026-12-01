import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

type AvanceRetiro = { compradoM3: number; entregadoM3: number; porcentaje: number };
type ResumenVentasMop = {
  iniciadas: number;
  pendientesValidacion: number;
  pendientesPago: number;
  autorizadas: number;
  retiradas: number;
  avanceGeneral: AvanceRetiro;
  materiales: (AvanceRetiro & { material: string; pendienteM3: number })[];
};

@Component({
  selector: 'app-resumen-ventas-mop',
  imports: [DecimalPipe, EstadoVacioComponent, IconoComponent],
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

  anchoBarra(porcentaje: number): number {
    return Math.min(100, Math.max(0, porcentaje));
  }
}
