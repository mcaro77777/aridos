import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { fechaMemo, pesosMemo, textosMemo } from '../../core/memo';
import { TramiteMunicipal } from '../../core/tramite-municipal';

/** El Memorándum que el MOP imprime para el cliente, con el formato del documento en papel. */
@Component({
  selector: 'app-memorandum',
  imports: [DecimalPipe],
  template: `
    @let t = tramite();
    <article class="memo" [class.memo--anulado]="t.estado === 'anulado'" aria-label="Memorándum">
      <header class="memo__logo">
        <div class="memo__sello"><strong>{{ textos.institucion }}</strong><small>{{ textos.ministerio }}</small></div>
      </header>
      <h2 class="memo__titulo">MEMORANDUM N° {{ t.numeroMemo }}</h2>
      @if (t.estado === 'anulado') { <p class="memo__anulado">ANULADO · {{ t.motivoAnulacion }}</p> }
      <dl class="memo__para">
        <dt>DE:</dt><dd>{{ textos.de }}</dd>
        <dt>A:</dt><dd>{{ textos.a }}</dd>
      </dl>
      <p>Junto con saludarle, comunico a usted que a solicitud del Sr(a) <strong>{{ t.cliente }}</strong>, Rut. N° <strong>{{ rut() }}</strong>,
        se autoriza la venta de áridos en las siguientes cantidades:</p>
      <table class="memo__items">
        <tbody>
          @for (m of t.materiales; track m.materialId) {
            <tr>
              <td class="num">{{ m.cantidadM3 | number:'1.0-3':'es-CL' }}</td><td>M3</td><td>{{ m.material.toUpperCase() }}</td>
              <td>a</td><td class="num">{{ pesos(m.precioUnitarioClp) }}</td><td>c.u.</td><td class="num">{{ pesos(subtotal(m.cantidadM3, m.precioUnitarioClp)) }}</td>
            </tr>
          }
        </tbody>
        <tfoot><tr><td colspan="5"></td><th>TOTAL</th><th class="num">{{ pesos(t.total) }}</th></tr></tfoot>
      </table>
      <p>Le saluda atentamente a Usted.</p>
      <section class="memo__condiciones">
        <strong>Estimado/a Cliente/a</strong>
        @for (c of textos.condiciones; track c) { <p>{{ c }}</p> }
      </section>
      <div class="memo__firmas">
        <div class="memo__firma"><span class="linea"></span><strong>{{ textos.firmante }}</strong><small>{{ textos.cargoFirmante }}</small><small>{{ textos.lugarFirmante }}</small></div>
        <div class="memo__firma"><span class="linea"></span><strong>{{ textos.visto }}</strong></div>
      </div>
      <div class="memo__fechas">
        <span><strong>{{ textos.ciudad }},</strong> {{ emitido() }}</span>
        <span><strong>Fecha de vencimiento</strong> {{ vence() }}</span>
      </div>
      <footer class="memo__pie">{{ textos.pie }}</footer>
      <p class="memo__folio">Folio interno {{ t.folio }} · Retiro en {{ t.planta }}</p>
    </article>
  `,
  styles: `
    :host { display: block; }
    .memo { display: grid; gap: .9rem; padding: 1.5rem 1.75rem; background: #fff; color: #111; font-family: 'Times New Roman', Times, serif; font-size: 1rem; border: 1px solid var(--borde, #ccc); border-radius: 8px; }
    .memo__sello { display: inline-grid; padding: .6rem .9rem; background: #3a3a3a; color: #fff; line-height: 1.2; }
    .memo__sello small { font-size: .7rem; }
    .memo__titulo { margin: .3rem 0; text-align: center; letter-spacing: .35em; font-size: 1.1rem; }
    .memo__anulado { margin: 0; text-align: center; color: #a40000; font-weight: 700; letter-spacing: .1em; }
    .memo__para { display: grid; grid-template-columns: 4rem 1fr; gap: .5rem; margin: 0; font-weight: 700; font-size: .9rem; }
    .memo__para dd { margin: 0; }
    .memo p { margin: 0; }
    .memo__items { margin: .2rem 0 .2rem 2.5rem; border-collapse: collapse; width: calc(100% - 2.5rem); max-width: 38rem; }
    .memo__items td, .memo__items th { padding: .35rem .5rem; border: 0; text-align: left; }
    .memo__items .num { text-align: right; white-space: nowrap; }
    .memo__items tfoot th { padding-top: 1rem; }
    .memo__condiciones { display: grid; gap: .1rem; font-size: .82rem; font-weight: 700; max-width: 36rem; }
    .memo__firmas { display: flex; justify-content: flex-end; gap: 3rem; margin-top: 2.5rem; }
    .memo__firma { display: grid; justify-items: center; text-align: center; min-width: 13rem; font-size: .85rem; }
    .memo__firma .linea { width: 100%; border-top: 1px solid #111; margin-bottom: .3rem; }
    .memo__firma small { font-size: .75rem; }
    .memo__fechas { display: flex; justify-content: space-between; gap: 1rem; flex-wrap: wrap; font-size: .9rem; margin-top: 1rem; }
    .memo__pie { font-size: .78rem; margin-top: 1.5rem; }
    .memo__folio { font-size: .72rem; color: #555; }
    .memo--anulado { opacity: .7; }
    @media print { .memo { border: 0; padding: 0; font-size: 11pt; } .memo__folio { color: #333; } }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MemorandumComponent {
  readonly tramite = input.required<TramiteMunicipal>();
  readonly textos = textosMemo;
  readonly emitido = computed(() => fechaMemo(this.tramite().creadoEn));
  readonly vence = computed(() => fechaMemo(this.tramite().memoVenceEn));
  /** RUT con puntos: 17.059.670-6. */
  readonly rut = computed(() => {
    const [cuerpo, dv] = this.tramite().rut.split('-');
    return new Intl.NumberFormat('es-CL').format(Number(cuerpo)) + '-' + dv;
  });
  pesos(monto: number): string { return pesosMemo(monto); }
  subtotal(m3: number, precio: number): number { return Math.round(m3 * precio); }
}
