import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

export interface SaldoMaterial {
  material_id: number;
  material: string;
  saldo_inicial_m3: number | null;
  fisico_m3: number;
  reservado_m3: number;
  disponible_m3: number;
}

@Component({
  selector: 'app-grafico-stock',
  imports: [DecimalPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './grafico-stock.component.scss',
  template: `
    <section class="tarjeta" aria-labelledby="titulo-grafico-stock">
      <header class="tarjeta__cabecera cabecera-stock">
        <div>
          <h2 id="titulo-grafico-stock">Stock por material</h2>
          <p>Saldo inicial y stock actual en metros cúbicos.</p>
        </div>
        @if (materiales().length) {
          <ul class="leyenda-stock" aria-label="Leyenda del gráfico" role="list">
            <li><span class="muestra inicial" aria-hidden="true"></span>Saldo inicial</li>
            <li><span class="muestra disponible" aria-hidden="true"></span>Disponible</li>
            <li><span class="muestra reservado" aria-hidden="true"></span>Reservado</li>
          </ul>
        }
      </header>
      @if (materiales().length) {
        <ul class="materiales-stock" role="list">
          @for (saldo of materiales(); track saldo.material_id) {
            <li class="material-stock">
              <h3>{{ saldo.material }}</h3>
              <div class="lectura-stock">
                <span>Saldo inicial</span>
                @if (saldo.saldo_inicial_m3 !== null) {
                  <strong>{{ saldo.saldo_inicial_m3 | number:'1.0-3' }} m³</strong>
                } @else {
                  <span>Sin registrar</span>
                }
              </div>
              <div class="pista-stock" [class.pista-stock--sin-datos]="saldo.saldo_inicial_m3 === null" aria-hidden="true">
                <span class="inicial" [style.width.%]="proporcion(saldo.saldo_inicial_m3 ?? 0)"></span>
              </div>
              <div class="lectura-stock lectura-stock--actual">
                <span>Stock físico actual</span>
                <strong>{{ saldo.fisico_m3 | number:'1.0-3' }} m³</strong>
              </div>
              <div class="pista-stock" aria-hidden="true">
                <span class="disponible" [style.width.%]="proporcion(saldo.disponible_m3)"></span>
                <span class="reservado" [style.width.%]="proporcion(saldo.reservado_m3)"></span>
              </div>
              <dl class="cifras-stock">
                <div>
                  <dt>Disponible</dt>
                  <dd>{{ saldo.disponible_m3 | number:'1.0-3' }} m³</dd>
                </div>
                <div>
                  <dt>Reservado</dt>
                  <dd>{{ saldo.reservado_m3 | number:'1.0-3' }} m³</dd>
                </div>
              </dl>
            </li>
          }
        </ul>
      } @else {
        <p class="sin-saldos">Todavía no hay saldos que mostrar en esta planta.</p>
      }
    </section>
  `,
})
export class GraficoStockComponent {
  readonly materiales = input.required<readonly SaldoMaterial[]>();

  private readonly maximo = computed(() => this.materiales().reduce(
    (actual, saldo) => Math.max(actual, saldo.saldo_inicial_m3 ?? 0, saldo.fisico_m3),
    1,
  ));

  proporcion(cantidad: number): number {
    return (cantidad / this.maximo()) * 100;
  }
}
