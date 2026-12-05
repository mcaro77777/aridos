import { DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { afterRenderEffect, ChangeDetectionStrategy, Component, effect, ElementRef, inject, input, output, signal, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FichaRetiroQr, patronTokenRetiro } from '../../core/retiro-qr';
import { IconoComponent } from '../../shared/icono.component';
import { RegistrarEntregaComponent } from './registrar-entrega.component';

@Component({
  selector: 'app-entrega-venta-dialogo',
  imports: [DecimalPipe, FormsModule, IconoComponent, RegistrarEntregaComponent],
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
  readonly corrigiendo = signal<number | null>(null);
  readonly motivo = signal('');
  readonly aviso = signal('');
  readonly errorCorreccion = signal('');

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

  /** Anula una carga mal registrada: el material vuelve al saldo del retiro y al stock. */
  corregir(viaje: number): void {
    const nota = this.motivo().trim();
    if (this.procesando() || nota.length < 3) return;
    this.procesando.set(true);
    this.errorCorreccion.set('');
    this.http.post('/api/flujo/revertir-despacho', { id: viaje, nota }).pipe(finalize(() => this.procesando.set(false))).subscribe({
      next: () => {
        this.corrigiendo.set(null);
        this.aviso.set('Carga corregida. El saldo del vecino y el stock de la planta se actualizaron.');
        this.reintentar();
      },
      error: (err) => this.errorCorreccion.set(mensajeError(err, 'No se pudo corregir la carga.')),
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
    if (this.procesando()) return;
    this.aviso.set('');
    this.corrigiendo.set(null);
    this.errorCorreccion.set('');
    this.cerrar.emit();
  }
}
