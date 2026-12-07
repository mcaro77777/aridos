import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { Idioma, texto } from '../core/idioma';
import { queLlevar } from '../core/tramite-municipal';

/** Lista «Qué llevar» con un dibujito grande por cosa: cédula, papel, plata, camión. */
@Component({
  selector: 'app-que-llevar',
  template: `
    @if (cosas().length) {
      <div class="llevar">
        <small>{{ titulo() }}</small>
        <ul>
          @for (c of cosas(); track c.texto) { <li><span class="icono" aria-hidden="true">{{ c.icono }}</span><span>{{ c.texto }}</span></li> }
        </ul>
      </div>
    }
  `,
  styles: [`
    :host { display: block; }
    .llevar small { display: block; margin-bottom: .35rem; font-weight: 700; text-transform: uppercase; letter-spacing: .04em; font-size: .75rem; color: var(--texto-suave, #555); }
    ul { display: flex; flex-wrap: wrap; gap: .5rem; margin: 0; padding: 0; list-style: none; }
    li { display: flex; align-items: center; gap: .5rem; padding: .45rem .75rem; border: 1px solid var(--borde, #ccc); border-radius: 12px; background: var(--superficie, #fff); font-weight: 600; }
    .icono { font-size: 1.6rem; line-height: 1; }
    @media print { li { border-color: #999; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class QueLlevarComponent {
  readonly estado = input.required<string>();
  readonly total = input(0);
  readonly idioma = input<Idioma>('es');
  readonly modalidad = input<string | undefined>(undefined);
  readonly cosas = computed(() => queLlevar(this.estado(), this.total(), this.idioma(), this.modalidad()));
  readonly titulo = computed(() => texto('queLlevar', this.idioma()));
}
