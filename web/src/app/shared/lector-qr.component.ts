import { afterNextRender, ChangeDetectionStrategy, Component, DestroyRef, ElementRef, inject, output, signal, viewChild } from '@angular/core';

interface CodigoDetectado { rawValue: string; }
interface DetectorCodigos { detect(fuente: HTMLVideoElement): Promise<CodigoDetectado[]>; }
type ConstructorDetector = new (opciones: { formats: string[] }) => DetectorCodigos;

/**
 * Lee un QR con la cámara del celular. Usa el lector que trae el navegador (Chrome en Android).
 * Si el navegador no lo trae, explica cómo abrir el QR con la app de cámara del teléfono.
 */
@Component({
  selector: 'app-lector-qr',
  template: `
    <div class="velo" (click)="cerrar.emit()" aria-hidden="true"></div>
    <section class="dialogo" role="dialog" aria-modal="true" aria-labelledby="titulo-lector" (keydown.escape)="cerrar.emit()">
      <h2 id="titulo-lector">Escanear QR</h2>
      @if (mensaje()) {
        <p class="aviso" role="status">{{ mensaje() }}</p>
      } @else {
        <p>Apunta la cámara al QR del comprobante. Se abre solo cuando lo reconoce.</p>
      }
      <div class="visor" [hidden]="!!mensaje()"><video #video playsinline muted></video><span class="marco" aria-hidden="true"></span></div>
      <button class="boton boton--secundario" type="button" (click)="cerrar.emit()">Cerrar</button>
    </section>
  `,
  styles: [`
    .velo { position: fixed; inset: 0; z-index: 90; background: rgb(15 13 30 / .6); }
    .dialogo { position: fixed; z-index: 91; inset: auto 0 0 0; margin: 0 auto; width: min(30rem, 100vw); display: grid; gap: .75rem;
      padding: 1rem 1rem 1.4rem; border-radius: var(--radio) var(--radio) 0 0; background: var(--superficie); box-shadow: var(--sombra-elevada); }
    h2, p { margin: 0; }
    .aviso { padding: .75rem; border-radius: var(--radio-control); background: var(--advertencia-suave); color: var(--advertencia); line-height: 1.45; }
    .visor { position: relative; overflow: hidden; border-radius: var(--radio-control); background: #000; aspect-ratio: 1; }
    video { width: 100%; height: 100%; object-fit: cover; }
    .marco { position: absolute; inset: 18%; border: 3px solid #fff; border-radius: 16px; box-shadow: 0 0 0 999px rgb(0 0 0 / .35); }
    .boton { min-height: 48px; font-size: 1.05rem; }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LectorQrComponent {
  private readonly video = viewChild.required<ElementRef<HTMLVideoElement>>('video');
  readonly leido = output<string>();
  readonly cerrar = output<void>();
  readonly mensaje = signal('');
  private flujo?: MediaStream;
  private activo = true;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.detener());
    afterNextRender(() => void this.iniciar());
  }

  private async iniciar(): Promise<void> {
    const Detector = (window as unknown as { BarcodeDetector?: ConstructorDetector }).BarcodeDetector;
    if (!Detector || !navigator.mediaDevices?.getUserMedia) {
      this.mensaje.set('Este navegador no puede leer QR. Abre la cámara del teléfono, apunta al QR y toca el enlace que aparece: se abre el retiro con el botón «Entregar en Chancadora».');
      return;
    }
    try {
      this.flujo = await navigator.mediaDevices.getUserMedia({ video: { facingMode: 'environment' }, audio: false });
    } catch {
      this.mensaje.set('No pudimos usar la cámara. Revisa que el navegador tenga permiso para usarla, o escribe el folio a mano.');
      return;
    }
    if (!this.activo) { this.detener(); return; }
    const video = this.video().nativeElement;
    video.srcObject = this.flujo;
    await video.play().catch(() => undefined);
    const detector = new Detector({ formats: ['qr_code'] });
    const leer = async (): Promise<void> => {
      if (!this.activo) return;
      try {
        const codigos = await detector.detect(video);
        const valor = codigos[0]?.rawValue?.trim();
        if (valor) { this.detener(); this.leido.emit(valor); return; }
      } catch { /* Cuadro sin imagen todavía: se intenta de nuevo. */ }
      setTimeout(() => void leer(), 250);
    };
    void leer();
  }

  private detener(): void {
    this.activo = false;
    this.flujo?.getTracks().forEach((pista) => pista.stop());
    this.flujo = undefined;
  }
}
