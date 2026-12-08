import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** Etapas del trámite con memo y CIM, en el orden en que el vecino recorre las oficinas. */
export const pasosMemoCIM = [
  { titulo: 'MOP', detalle: 'Emite el memo' },
  { titulo: 'Banco', detalle: 'Pago' },
  { titulo: 'Municipalidad', detalle: 'Emite el CIM' },
  { titulo: 'MOP', detalle: 'Registra el CIM y la fecha' },
  { titulo: 'Planta', detalle: 'Carga del material' },
] as const;

const pasoMemoPorEstado: Record<string, number> = {
  memo_emitido: 2, memo_vencido: 2, autorizado: 5, parcial: 5, retiro_vencido: 5, entregado: 6,
};

/** Etapas de los trámites anteriores al memo (orden de pago y pago en la Municipalidad). */
export const pasosTramite = [
  { titulo: 'MOP', detalle: 'Autoriza el material' },
  { titulo: 'Municipalidad', detalle: 'Orden de pago' },
  { titulo: 'Municipalidad', detalle: 'Pago' },
  { titulo: 'MOP', detalle: 'Autoriza el retiro' },
  { titulo: 'Planta', detalle: 'Carga del material' },
] as const;

const pasoPorEstado: Record<string, number> = {
  pendiente_giro: 2, pendiente_pago: 3, pendiente_visacion: 4, autorizado: 5, parcial: 5, entregado: 6,
};

/** Muestra en qué paso va el trámite: los anteriores con ✓ y el actual resaltado. */
@Component({
  selector: 'app-pasos-tramite',
  template: `
    <ol class="pasos" [class.pasos--anulado]="anulado()" [attr.aria-label]="resumen()">
      @for (p of pasos(); track $index; let i = $index) {
        <li [class.hecho]="i + 1 < actual()" [class.actual]="i + 1 === actual()" [attr.aria-current]="i + 1 === actual() ? 'step' : null">
          <span class="marca" aria-hidden="true">{{ i + 1 < actual() ? '✓' : i + 1 }}</span>
          <span class="texto"><strong>{{ p.titulo }}</strong><small>{{ p.detalle }}</small></span>
        </li>
      }
    </ol>
  `,
  styles: `
    :host { display: block; }
    .pasos { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: .4rem; margin: 0; padding: 0; list-style: none; counter-reset: paso; }
    li { display: flex; align-items: center; gap: .5rem; padding: .55rem .6rem; border: 1px solid var(--borde); border-radius: var(--radio-control); background: var(--superficie); color: var(--texto-suave); min-width: 0; }
    .marca { flex: none; display: grid; place-items: center; width: 1.7rem; height: 1.7rem; border-radius: 50%; background: var(--campo); font-weight: 700; }
    .texto { display: grid; min-width: 0; line-height: 1.2; }
    .texto small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
    li.hecho { color: var(--exito); border-color: var(--exito-suave); background: var(--exito-suave); }
    li.hecho .marca { background: var(--exito); color: #fff; }
    li.actual { color: var(--texto); border-color: var(--primario); background: var(--primario-suave); box-shadow: 0 0 0 2px var(--primario-borde); }
    li.actual .marca { background: var(--primario); color: #fff; }
    .pasos--anulado li { opacity: .55; }
    @media (max-width: 720px) { .pasos { grid-template-columns: 1fr; } }
    @media print { li { border-color: #999; } li.actual { box-shadow: none; border-width: 2px; } }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PasosTramiteComponent {
  readonly estado = input.required<string>();
  /** Sin modalidad se asume el flujo vigente con memo y CIM, salvo en los estados de giro y Caja. */
  readonly modalidad = input<string | undefined>(undefined);
  private readonly memo = computed(() => this.modalidad() ? this.modalidad() === 'memo_cim' : !(this.estado() in pasoPorEstado) || this.estado() in pasoMemoPorEstado);
  readonly pasos = computed<readonly { titulo: string; detalle: string }[]>(() => this.memo() ? pasosMemoCIM : pasosTramite);
  readonly anulado = computed(() => this.estado() === 'anulado');
  readonly actual = computed(() => (this.memo() ? pasoMemoPorEstado : pasoPorEstado)[this.estado()] ?? 0);
  readonly resumen = computed(() => {
    const actual = this.actual();
    if (this.anulado()) return 'Trámite anulado';
    if (actual > this.pasos().length) return 'Trámite completo: los 5 pasos están hechos';
    const paso = this.pasos()[actual - 1];
    return paso ? `Paso ${actual} de 5: ${paso.titulo}, ${paso.detalle}` : 'Pasos del trámite';
  });
}
