import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { RouterLink } from '@angular/router';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { MaterialComponent } from '../../shared/material.component';
import { AyudaComponent } from '../../shared/ayuda.component';

type AvanceRetiro = { compradoM3: number; entregadoM3: number; porcentaje: number };
type Etapa = 'memo_emitido' | 'memo_vencido' | 'pendiente_giro' | 'pendiente_pago' | 'pendiente_visacion' | 'autorizado' | 'parcial' | 'retiro_vencido' | 'entregado';
/** Etapas del recorrido antiguo con giro y Caja: ya no avanzan y se agrupan aparte. */
const etapasGiroCaja: readonly string[] = ['pendiente_giro', 'pendiente_pago'];
/** Etapas que solo se muestran si queda algún trámite en ellas. */
const etapasOcasionales: readonly string[] = ['memo_vencido', 'pendiente_visacion'];
const etapas: { clave: Etapa; nombre: string; icono: string }[] = [
  { clave: 'memo_emitido', nombre: 'Memos esperando el CIM', icono: 'tesoreria' },
  { clave: 'memo_vencido', nombre: 'Memos vencidos sin CIM', icono: 'alerta' },
  { clave: 'pendiente_visacion', nombre: 'Antiguos pagados en Caja, por visar', icono: 'solicitudes' },
  { clave: 'autorizado', nombre: 'Listos para retirar', icono: 'camion' },
  { clave: 'parcial', nombre: 'Retiro parcial', icono: 'camion' },
  { clave: 'retiro_vencido', nombre: 'Fuera del plazo de retiro', icono: 'camion' },
  { clave: 'entregado', nombre: 'Entregados', icono: 'cheque' },
];

type ResumenVentasMop = {
  etapasMunicipales?: Partial<Record<Etapa | 'anulado', number>>;
  avanceGeneral: AvanceRetiro;
  materiales: (AvanceRetiro & { materialId: number; material: string; pendienteM3: number })[];
  cobros: { realClp: number };
  stock: { fisicoM3: number; disponibleM3: number; reservadoM3: number };
  disponibles?: { materialId: number; material: string; fisicoM3: number; reservadoM3: number; disponibleM3: number }[];
  esperando?: { etapa: Etapa; cantidad: number; diasMaximo: number }[];
  alertas?: { diasAlerta: number; antiguos: number; anuladosConGiro: number; memosPorVencer?: number; retirosVencidos?: number };
};

@Component({
  selector: 'app-resumen-ventas-mop',
  imports: [DecimalPipe, RouterLink, EstadoVacioComponent, IconoComponent, MaterialComponent, AyudaComponent],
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
  readonly etapas = computed(() => etapas.filter((e) => !etapasOcasionales.includes(e.clave) || (this.resumen()?.etapasMunicipales?.[e.clave] ?? 0) > 0));
  /** Trámites del recorrido antiguo que quedaron sin pagar: el MOP debe anularlos. */
  readonly antiguos = computed(() => etapasGiroCaja.reduce((total, clave) => total + (this.resumen()?.etapasMunicipales?.[clave as Etapa] ?? 0), 0));
  readonly esperando = computed(() => {
    const orden = etapas.map((e) => e.clave);
    return [...(this.resumen()?.esperando ?? [])].filter((e) => orden.includes(e.etapa))
      .sort((a, b) => orden.indexOf(a.etapa) - orden.indexOf(b.etapa));
  });
  readonly materiales = computed(() => [...(this.resumen()?.materiales ?? [])]
    .sort((a, b) => b.pendienteM3 - a.pendienteM3 || a.material.localeCompare(b.material, 'es-CL')));

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    if (this.cargando()) return;
    this.error.set('');
    this.cargando.set(true);
    this.http.get<ResumenVentasMop>('/api/mop/resumen?circuito=municipal').pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargando.set(false)),
    ).subscribe({
      next: (resumen) => this.resumen.set(resumen),
      error: (error) => this.error.set(mensajeError(error, 'No pudimos cargar el resumen de trámites.')),
    });
  }

  nombreEtapa(clave: Etapa): string {
    return etapas.find((e) => e.clave === clave)?.nombre ?? clave;
  }

  proporcion(parte: number, total: number): number {
    return total > 0 ? Math.min(100, Math.max(0, 100 * parte / total)) : 0;
  }
}
