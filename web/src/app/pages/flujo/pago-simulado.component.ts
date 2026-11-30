import { CurrencyPipe } from '@angular/common';
import { afterRenderEffect, ChangeDetectionStrategy, Component, ElementRef, input, output, viewChild } from '@angular/core';

@Component({
  selector: 'app-pago-simulado',
  imports: [CurrencyPipe],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './pago-simulado.component.html',
  styleUrl: './pago-simulado.component.scss',
})
export class PagoSimuladoComponent {
  private readonly dialogo = viewChild.required<ElementRef<HTMLDialogElement>>('dialogo');
  readonly abierto = input.required<boolean>();
  readonly total = input.required<number>();
  readonly procesando = input.required<boolean>();
  readonly cancelar = output<void>();
  readonly confirmar = output<void>();

  constructor() {
    afterRenderEffect(() => {
      const dialogo = this.dialogo().nativeElement;
      const abierto = this.abierto();
      if (abierto && !dialogo.open) dialogo.showModal();
      if (!abierto && dialogo.open) dialogo.close();
    });
  }

  manejarEscape(evento: Event): void {
    evento.preventDefault();
    if (!this.procesando()) this.cancelar.emit();
  }
}
