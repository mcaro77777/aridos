import { HttpClient } from '@angular/common/http';
import { afterRenderEffect, ChangeDetectionStrategy, Component, effect, ElementRef, inject, input, output, signal, viewChild } from '@angular/core';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FichaRetiroQr, patronTokenRetiro } from '../../core/retiro-qr';
import { IconoComponent } from '../../shared/icono.component';
import { RegistrarEntregaComponent } from './registrar-entrega.component';

@Component({
  selector: 'app-entrega-venta-dialogo',
  imports: [IconoComponent, RegistrarEntregaComponent],
  templateUrl: './entrega-venta-dialogo.component.html',
  styleUrl: './entrega-venta-dialogo.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class EntregaVentaDialogoComponent {
  private readonly http = inject(HttpClient);
  private readonly dialogo = viewChild.required<ElementRef<HTMLDialogElement>>('dialogo');
  private readonly intento = signal(0);

  readonly token = input('');
  readonly cerrar = output<void>();
  readonly registrado = output<FichaRetiroQr>();
  readonly ficha = signal<FichaRetiroQr | null>(null);
  readonly cargando = signal(false);
  readonly procesando = signal(false);
  readonly error = signal('');

  constructor() {
    effect((alLimpiar) => {
      const token = this.token();
      this.intento();
      this.ficha.set(null);
      this.error.set('');
      if (!token) return;
      if (!patronTokenRetiro.test(token)) {
        this.error.set('No pudimos identificar el retiro. Cierra la ventana y busca el folio en Entregas.');
        return;
      }

      this.cargando.set(true);
      const solicitud = this.http.get<FichaRetiroQr>('/api/flujo/retiro-qr/' + encodeURIComponent(token), { params: { ambito: 'chancadora' } }).pipe(
        finalize(() => this.cargando.set(false)),
      ).subscribe({
        next: (ficha) => this.ficha.set(ficha),
        error: (error) => this.error.set(mensajeError(error, 'No pudimos cargar la ficha del retiro.')),
      });
      alLimpiar(() => solicitud.unsubscribe());
    });

    afterRenderEffect(() => {
      const dialogo = this.dialogo().nativeElement;
      const abierto = Boolean(this.token());
      if (abierto && !dialogo.open) {
        dialogo.showModal();
        dialogo.scrollTop = 0;
      }
      if (!abierto && dialogo.open) dialogo.close();
    });
  }

  reintentar(): void {
    this.intento.update((numero) => numero + 1);
  }

  manejarEscape(evento: Event): void {
    evento.preventDefault();
    this.solicitarCierre();
  }

  solicitarCierre(): void {
    if (!this.procesando()) this.cerrar.emit();
  }
}
