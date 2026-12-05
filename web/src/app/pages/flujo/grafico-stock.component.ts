import { DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { MaterialComponent } from '../../shared/material.component';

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
  imports: [DecimalPipe, MaterialComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  styleUrl: './grafico-stock.component.scss',
  host: { '[class.grafico-compacto]': 'compacto()', '[class.stock-actual]': 'soloStockActual()' },
  template: `
    <ul class="materiales-stock" role="list">
      @for (saldo of materiales(); track saldo.material_id) {
        <li class="material-stock">
          <h3><app-material [nombre]="saldo.material" /></h3>
          <div class="contenido-stock">
            <div class="barras-stock">
              @if (!soloStockActual()) {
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
              }
              <div class="lectura-stock lectura-stock--actual">
                <span>{{ soloStockActual() ? 'Stock físico' : 'Stock físico actual' }}</span>
                <strong>{{ saldo.fisico_m3 | number:'1.0-3' }} m³</strong>
              </div>
              <div class="pista-stock" aria-hidden="true">
                <span class="disponible" [style.width.%]="proporcion(saldo.disponible_m3)"></span>
                <span class="reservado" [style.width.%]="proporcion(saldo.reservado_m3)"></span>
              </div>
              <div class="escala-stock" aria-hidden="true">
                <span>0</span>
                <span>{{ maximo() / 2 | number:'1.0-3' }}</span>
                <span>{{ maximo() | number:'1.0-3' }} m³</span>
              </div>
            </div>
            <dl class="cifras-stock">
              <div class="cifra-disponible">
                <dt><span class="muestra disponible" aria-hidden="true"></span>Disponible</dt>
                <dd>{{ saldo.disponible_m3 | number:'1.0-3' }} <span>m³</span></dd>
              </div>
              <div class="cifra-reservada">
                <dt><span class="muestra reservado" aria-hidden="true"></span>Reservado</dt>
                <dd>{{ saldo.reservado_m3 | number:'1.0-3' }} <span>m³</span></dd>
              </div>
            </dl>
          </div>
        </li>
      }
    </ul>
  `,
})
export class GraficoStockComponent {
  readonly materiales = input.required<readonly SaldoMaterial[]>();
  readonly compacto = input(false);
  readonly soloStockActual = input(false);

  readonly maximo = computed(() => this.materiales().reduce(
    (actual, saldo) => Math.max(actual, this.soloStockActual() ? 0 : saldo.saldo_inicial_m3 ?? 0, saldo.fisico_m3),
    1,
  ));

  proporcion(cantidad: number): number {
    return (cantidad / this.maximo()) * 100;
  }
}
