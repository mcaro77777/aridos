import { ChangeDetectionStrategy, Component } from '@angular/core';

interface Paso { numero: number; dibujo: string; lugar: string; titulo: string; detalle: string; llevar: string[]; }

/**
 * Explicación pública de los 5 pasos para pedir áridos. Impresa en A4 sirve de afiche
 * para la ventanilla; su QR abre esta misma página en el celular.
 */
@Component({
  selector: 'app-como-funciona',
  template: `
    <main class="afiche">
      <header>
        <p class="sello">Control de Áridos · Rapa Nui</p>
        <h1>¿Cómo pedir áridos?</h1>
        <p class="bajada">Son 5 pasos. En cada uno lleva tu cédula 🪪.</p>
      </header>
      <ol class="pasos">
        @for (p of pasos; track p.numero) {
          <li>
            <span class="numero" aria-hidden="true">{{ p.numero }}</span>
            <span class="dibujo" aria-hidden="true">{{ p.dibujo }}</span>
            <div class="texto">
              <small>{{ p.lugar }}</small>
              <h2>{{ p.titulo }}</h2>
              <p>{{ p.detalle }}</p>
              <p class="llevar"><span class="solo-lector">Qué llevar: </span>@for (l of p.llevar; track l) { <span>{{ l }}</span> }</p>
            </div>
          </li>
        }
      </ol>
      <footer>
        <img src="/api/afiche/qr" width="150" height="150" alt="Código QR para abrir esta explicación en el celular" />
        <div>
          <strong>¿Ya tienes un trámite?</strong>
          <p>Escanea el QR del papel que te dio el MOP y verás en qué paso vas y qué te toca hacer.</p>
          <p class="chico">Escanea este QR para ver esta explicación en tu celular.</p>
        </div>
      </footer>
      <button class="boton solo-pantalla imprimir" type="button" (click)="imprimir()">🖨️ Imprimir afiche</button>
    </main>
  `,
  styles: [`
    :host { display: block; min-height: 100vh; background: var(--fondo, #f7f7f9); color: var(--texto, #17171a); }
    .afiche { display: grid; gap: 1rem; max-width: 52rem; margin: 0 auto; padding: 1.2rem 1rem 2rem; }
    header { text-align: center; }
    .sello { margin: 0; color: var(--texto-suave); font-weight: 600; }
    h1 { margin: .2rem 0; font-size: clamp(2rem, 6vw, 3rem); }
    .bajada { margin: 0; font-size: 1.25rem; }
    .pasos { display: grid; gap: .7rem; margin: 0; padding: 0; list-style: none; }
    .pasos li { display: grid; grid-template-columns: auto auto 1fr; align-items: center; gap: .9rem; padding: .8rem 1rem; border: 2px solid var(--borde, #ddd);
      border-radius: 18px; background: var(--superficie, #fff); }
    .numero { display: grid; place-items: center; width: 2.6rem; height: 2.6rem; border-radius: 50%; background: var(--primario, #5146e5); color: #fff; font-size: 1.4rem; font-weight: 800; }
    .dibujo { font-size: 2.8rem; line-height: 1; }
    .texto small { font-weight: 700; text-transform: uppercase; letter-spacing: .05em; color: var(--primario, #5146e5); }
    .texto h2 { margin: .1rem 0; font-size: 1.35rem; }
    .texto p { margin: 0; font-size: 1.05rem; }
    .llevar { display: flex; flex-wrap: wrap; gap: .4rem; margin-top: .4rem !important; }
    .llevar span:not(.solo-lector) { padding: .15rem .55rem; border-radius: 999px; background: var(--campo, #f1f1f3); font-weight: 600; }
    footer { display: flex; align-items: center; gap: 1rem; padding: .9rem 1rem; border: 2px dashed var(--primario-borde, #ccc); border-radius: 18px; background: var(--superficie, #fff); }
    footer p { margin: .2rem 0 0; font-size: 1.05rem; }
    footer .chico { font-size: .9rem; color: var(--texto-suave); }
    .imprimir { justify-self: center; min-height: 48px; }
    .solo-lector { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
    @media (max-width: 560px) { .pasos li { grid-template-columns: auto 1fr; } .dibujo { display: none; } footer { flex-direction: column; text-align: center; } }
    @media print {
      @page { size: A4; margin: 12mm; }
      :host { background: #fff; min-height: 0; }
      .afiche { padding: 0; gap: .6rem; }
      .solo-pantalla { display: none !important; }
      .pasos { gap: .45rem; }
      .pasos li { break-inside: avoid; padding: .45rem .8rem; gap: .7rem; border-radius: 14px; }
      h1 { font-size: 2.1rem; }
      .bajada { font-size: 1.1rem; }
      .numero { width: 2.2rem; height: 2.2rem; font-size: 1.2rem; }
      .dibujo { font-size: 2.2rem; }
      .texto h2 { font-size: 1.15rem; }
      .texto p { font-size: .95rem; }
      footer { break-inside: avoid; padding: .6rem .9rem; }
      footer img { width: 120px; height: 120px; }
      * { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
    }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ComoFuncionaComponent {
  readonly pasos: readonly Paso[] = [
    { numero: 1, dibujo: '🏛️', lugar: 'MOP', titulo: 'Pide el material', detalle: 'Dices qué material y cuántos m³ necesitas. El MOP revisa que haya, lo guarda para ti y te imprime el memo. El memo vale 15 días.', llevar: ['🪪 Cédula'] },
    { numero: 2, dibujo: '🏦', lugar: 'Banco', titulo: 'Pagas', detalle: 'Pagas el total del memo en el banco y te dan un comprobante. Guárdalo.', llevar: ['📄 Memo', '💵 Total del memo'] },
    { numero: 3, dibujo: '🏢', lugar: 'Municipalidad', titulo: 'Te dan el CIM', detalle: 'Con el comprobante del banco y el memo, la Municipalidad te imprime el CIM.', llevar: ['🪪 Cédula', '📄 Memo', '🧾 Comprobante del banco'] },
    { numero: 4, dibujo: '🏛️', lugar: 'MOP', titulo: 'Te dan la fecha de retiro', detalle: 'El MOP registra tu CIM, timbra el CIM y anota la fecha de retiro, el camión y el conductor. Tienes 21 días para retirar.', llevar: ['🪪 Cédula', '🧾 CIM', '🚚 Patente y conductor'] },
    { numero: 5, dibujo: '🚚', lugar: 'Planta', titulo: 'Retiras tu material', detalle: 'Vas en el camión y con el conductor que anotó el MOP. Si no cabe todo, puedes volver por lo que falta.', llevar: ['🪪 Cédula', '🧾 CIM timbrado', '🚚 Camión'] },
  ];

  imprimir(): void { window.print(); }
}
