import { ChangeDetectionStrategy, Component, computed, input, signal } from '@angular/core';

@Component({
  selector: 'app-comprobante-compra',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="comprobante">
      @if (!errorQr()) {
        <img [src]="base() + '/imagen'" alt="Código QR para presentar tu compra" width="200" height="200"
          (error)="errorQr.set(true)">
      } @else {
        <p role="status">El QR tarda en cargar. Puedes usar el folio de la compra para pedir ayuda en el MOP.</p>
      }
      <a class="boton boton--secundario" [href]="base() + '/comprobante-pago'" download>Descargar comprobante de pago</a>
    </div>
  `,
  styles: `
    .comprobante { display: grid; gap: .7rem; justify-items: start; }
    :host(.comprobante-compacto) .comprobante { display: flex; align-items: center; flex-wrap: wrap; }
    :host(.comprobante-compacto) img { width: 9rem; }
    img { display: block; max-width: 100%; height: auto; border: 1px solid var(--borde-suave); border-radius: .75rem; background: #fff; }
    p { margin: 0; }
    .boton { min-height: 44px; text-align: center; white-space: normal; }
  `,
})
export class ComprobanteCompraComponent {
  readonly token = input.required<string>();
  readonly base = computed(() => '/api/flujo/retiro-qr/' + encodeURIComponent(this.token()));
  readonly errorQr = signal(false);
}
