import { afterNextRender, ChangeDetectionStrategy, Component, computed, ElementRef, inject, Injector, input, output, signal, viewChild } from '@angular/core';
import { IconoComponent } from './icono.component';

interface Lamina { icono: string; titulo: string; texto: string; }

/** Tres láminas por oficina: qué hace esa persona, qué revisar y qué hacer si se equivoca. */
export const recorridos: Record<string, readonly Lamina[]> = {
  mop: [
    { icono: 'inicio', titulo: 'Tú emites el memo', texto: 'Cuando un cliente pide áridos, revisas que haya material y emites el memo. Lo imprimes y se lo entregas para que pague en el banco.' },
    { icono: 'cheque', titulo: 'Después registras el CIM', texto: 'El cliente vuelve con el CIM de la Municipalidad. Coteja su cédula y el total, escribe el folio del CIM, dale la fecha de retiro y timbra el CIM.' },
    { icono: 'solicitudes', titulo: 'Tu inicio es Trámites', texto: 'Ahí ves cada memo y en qué paso va. Para atender a un cliente nuevo, presiona «Nueva solicitud». En Resumen ves el semáforo del día.' },
  ],
  atencion: [
    { icono: 'solicitudes', titulo: 'Tú das el giro', texto: 'El vecino llega con la autorización del MOP. Emites el giro en el sistema municipal y escribes aquí su número.' },
    { icono: 'buscar', titulo: 'Busca por RUT o folio', texto: 'Si el vecino no trae el papel, búscalo por su RUT. Verás en qué paso va su trámite.' },
    { icono: 'cheque', titulo: 'No te toca cobrar', texto: 'Después del giro, el vecino paga en la Caja municipal. Dile cuánto tiene que pagar: el sistema te lo muestra grande.' },
  ],
  tesoreria: [
    { icono: 'tesoreria', titulo: 'Tú registras el pago', texto: 'El vecino paga el giro en Caja. Escribes el número del comprobante, la fecha y el monto.' },
    { icono: 'cheque', titulo: 'El monto debe coincidir', texto: 'El botón solo se activa si el monto es igual al del giro. Así nadie paga de más ni de menos.' },
    { icono: 'alerta', titulo: 'Si dice «Anulado», no cobres', texto: 'Un trámite anulado aparece en rojo. Ese giro ya no vale y no se debe cobrar.' },
  ],
  chancadora: [
    { icono: 'camion', titulo: 'Tú cargas el material', texto: 'En la lista ves los retiros listos para cargar. Busca por folio o toca «Escanear QR» para usar la cámara.' },
    { icono: 'cheque', titulo: 'Revisa antes de cargar', texto: 'Compara la cédula con el RUT, escribe el folio del CIM timbrado y anota la patente y el conductor. Si no coinciden, no cargues.' },
    { icono: 'editar', titulo: 'Si te equivocas, se corrige', texto: 'Antes de guardar verás un resumen. Si ya guardaste mal, abre el retiro y toca «Me equivoqué, corregir esta carga».' },
  ],
  administracion: [
    { icono: 'catalogos', titulo: 'Tú preparas el sistema', texto: 'Creas los usuarios y les das su perfil (MOP, Atención, Tesorería o Chancadora) y su planta.' },
    { icono: 'tarjeta', titulo: 'Precios y plantas', texto: 'Los precios nuevos se usan en las solicitudes nuevas. Las solicitudes ya autorizadas mantienen su precio.' },
    { icono: 'alerta', titulo: 'Ayuda en cada pantalla', texto: 'Toca el botón «?» junto a una palabra difícil para ver qué significa.' },
  ],
  portal: [
    { icono: 'inicio', titulo: 'Aquí ves tus trámites', texto: 'Cada trámite muestra en qué paso va y qué te toca hacer ahora.' },
    { icono: 'solicitudes', titulo: 'Son 5 pasos', texto: '1 El MOP te da el memo. 2 Pagas en el banco. 3 La Municipalidad te da el CIM. 4 El MOP registra el CIM, te da la fecha y lo timbra. 5 Retiras en la planta.' },
    { icono: 'cheque', titulo: 'Lleva tu cédula', texto: 'En cada oficina te pedirán tu cédula. Si tienes dudas, muestra el folio de tu trámite.' },
  ],
};

@Component({
  selector: 'app-bienvenida',
  imports: [IconoComponent],
  template: `
    @if (laminas().length) {
      <div class="velo" (click)="cerrar.emit()" aria-hidden="true"></div>
      <section class="dialogo" role="dialog" aria-modal="true" aria-labelledby="titulo-bienvenida" (keydown.escape)="cerrar.emit()">
        <p class="contador">¿Cómo funciona? · {{ indice() + 1 }} de {{ laminas().length }}</p>
        <span class="icono" aria-hidden="true"><app-icono [nombre]="actual().icono" /></span>
        <h2 id="titulo-bienvenida" tabindex="-1" #titulo>{{ actual().titulo }}</h2>
        <p class="texto">{{ actual().texto }}</p>
        <div class="puntos" aria-hidden="true">@for (l of laminas(); track $index) { <span [class.activo]="$index === indice()"></span> }</div>
        <div class="acciones">
          @if (indice() > 0) { <button class="boton boton--secundario" type="button" (click)="mover(-1)">Atrás</button> }
          @else { <button class="boton boton--texto" type="button" (click)="cerrar.emit()">Saltar</button> }
          @if (indice() < laminas().length - 1) { <button class="boton" type="button" (click)="mover(1)">Siguiente</button> }
          @else { <button class="boton" type="button" (click)="cerrar.emit()">¡Entendido!</button> }
        </div>
      </section>
    }
  `,
  styles: [`
    .velo { position: fixed; inset: 0; z-index: 90; background: rgb(15 13 30 / .45); }
    .dialogo { position: fixed; z-index: 91; left: 50%; top: 50%; transform: translate(-50%, -50%); width: min(26rem, calc(100vw - 2rem));
      display: grid; justify-items: center; gap: .6rem; padding: 1.4rem 1.3rem 1.2rem; border-radius: var(--radio); background: var(--superficie);
      box-shadow: var(--sombra-elevada); text-align: center; }
    .contador { margin: 0; color: var(--texto-suave); font-size: .85rem; }
    .icono { display: grid; place-items: center; width: 3.6rem; height: 3.6rem; border-radius: 50%; background: var(--primario-suave); color: var(--primario); }
    :host ::ng-deep .icono .icono { width: 1.8rem; height: 1.8rem; }
    h2 { margin: 0; font-size: 1.3rem; outline: none; }
    .texto { margin: 0; font-size: 1.05rem; line-height: 1.5; }
    .puntos { display: flex; gap: .35rem; }
    .puntos span { width: .5rem; height: .5rem; border-radius: 50%; background: var(--borde); }
    .puntos span.activo { background: var(--primario); }
    .acciones { display: flex; gap: .6rem; justify-content: center; width: 100%; margin-top: .3rem; }
    .acciones .boton { min-height: 44px; min-width: 7rem; }
    @media print { :host { display: none; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class BienvenidaComponent {
  private readonly injector = inject(Injector);
  private readonly titulo = viewChild<ElementRef<HTMLElement>>('titulo');
  readonly area = input.required<string>();
  readonly cerrar = output<void>();
  readonly indice = signal(0);
  readonly laminas = computed(() => recorridos[this.area()] ?? []);
  readonly actual = computed(() => this.laminas()[this.indice()] ?? this.laminas()[0]);

  constructor() {
    afterNextRender(() => this.titulo()?.nativeElement.focus(), { injector: this.injector });
  }

  mover(paso: number): void {
    this.indice.update((i) => Math.max(0, Math.min(this.laminas().length - 1, i + paso)));
    afterNextRender(() => this.titulo()?.nativeElement.focus(), { injector: this.injector });
  }
}
