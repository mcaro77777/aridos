import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute } from '@angular/router';
import { mensajeError } from '../../core/errores';
import { ClaveTexto, Idioma, rapanuiDisponible, texto } from '../../core/idioma';
import { camionadas } from '../../core/materiales';
import { nombresEstadoTramite, queHacerVecino, queLlevar } from '../../core/tramite-municipal';
import { AyudaComponent } from '../../shared/ayuda.component';
import { MaterialComponent } from '../../shared/material.component';
import { PasosTramiteComponent } from '../../shared/pasos-tramite.component';
import { QueLlevarComponent } from '../../shared/que-llevar.component';

interface MaterialSeguimiento { material: string; cantidadM3: number; entregadoM3: number; }
interface Seguimiento {
  folio: string; estado: keyof typeof nombresEstadoTramite; creadoEn: string; total: number; giro: string; fechaPago: string;
  planta: string; ubicacion: string; fechaRetiro: string; m3PorCamion: number; materiales: MaterialSeguimiento[];
  modalidad?: string; memo?: string; memoVenceEn?: string; cim?: string; retiroVenceEn?: string;
  puedeOpinar: boolean; encuesta: number;
}

const m3 = new Intl.NumberFormat('es-CL', { maximumFractionDigits: 3 });

/** Página pública: el vecino abre el QR de su papel y ve en qué va su trámite, sin clave. */

/**
 * Prepara el texto para leerlo en voz alta: los montos se dicen en pesos chilenos
 * («$60.000» → «60000 pesos»; con el signo $ algunas voces dicen «dólares»), y las
 * unidades se dicen completas (m³ → metros cúbicos, N.º → número).
 */
export function textoParaVoz(texto: string): string {
  return texto
    .replace(/\$\s?(\d{1,3}(?:\.\d{3})+|\d+)/g, (_, monto: string) => `${monto.replace(/\./g, '')} pesos`)
    .replace(/\s?m³/g, ' metros cúbicos')
    .replace(/N\.\s?º/g, 'número')
    .replace(/[\u{1F300}-\u{1FAFF}\u{2600}-\u{27BF}]\uFE0F?/gu, '')
    .replace(/\s{2,}/g, ' ')
    .trim();
}
@Component({
  selector: 'app-seguimiento',
  imports: [CurrencyPipe, DatePipe, DecimalPipe, PasosTramiteComponent, MaterialComponent, AyudaComponent, QueLlevarComponent],
  template: `
    <main class="pagina" [attr.lang]="idioma() === 'rap' ? 'rap' : 'es'">
      <header class="cabecera">
        <span class="marca" aria-hidden="true">A</span>
        <div><small>Control de Áridos · Rapa Nui</small><h1>{{ t('titulo') }}</h1></div>
        @if (rapanui) {
          <button class="idioma solo-pantalla" type="button" (click)="cambiarIdioma()">{{ idioma() === 'es' ? 'Reo Rapa Nui' : 'Español' }}</button>
        }
      </header>
      @if (cargando()) {
        <p class="tarjeta mensaje" role="status">{{ t('cargando') }}</p>
      } @else if (error()) {
        <section class="tarjeta mensaje" role="alert">
          <h2>{{ t('errorTitulo') }}</h2>
          <p>{{ error() }}</p>
          <button class="boton" type="button" (click)="cargar()">{{ t('reintentar') }}</button>
        </section>
      } @else if (datos(); as d) {
        <section class="tarjeta estado" [attr.data-estado]="d.estado" aria-labelledby="titulo-estado">
          <div class="estado__cabecera">
            <p class="folio">{{ t('folio') }} <strong>{{ d.folio }}</strong><app-ayuda termino="folio" etiqueta="Folio" /></p>
            @if (puedeHablar) {
              <button class="escuchar solo-pantalla" type="button" (click)="escuchar()" [attr.aria-pressed]="hablando()">
                <span aria-hidden="true">{{ hablando() ? '⏹' : '🔊' }}</span> {{ hablando() ? t('detener') : t('escuchar') }}
              </button>
            }
          </div>
          <h2 id="titulo-estado">{{ titulo() }}</h2>
          <div class="ahora"><small>{{ t('ahoraTeToca') }}</small><p>{{ queHacer() }}</p></div>
          <app-que-llevar [estado]="d.estado" [total]="d.total" [idioma]="idioma()" [modalidad]="d.modalidad" />
          <app-pasos-tramite [estado]="d.estado" [modalidad]="d.modalidad" />
        </section>

        @if (d.puedeOpinar) {
          <section class="tarjeta encuesta solo-pantalla" aria-labelledby="titulo-encuesta">
            <h2 id="titulo-encuesta">{{ encuesta() ? t('gracias') : t('comoTeFue') }}</h2>
            <div class="caritas" role="group" [attr.aria-label]="t('comoTeFue')">
              @for (c of caritas; track c.nota) {
                <button type="button" [class.elegida]="encuesta() === c.nota" [attr.aria-pressed]="encuesta() === c.nota" [disabled]="enviandoEncuesta()"
                  (click)="opinar(c.nota)"><span aria-hidden="true">{{ c.cara }}</span><small>{{ t(c.texto) }}</small></button>
              }
            </div>
            @if (errorEncuesta()) { <p class="error" role="alert">{{ errorEncuesta() }}</p> }
          </section>
        }

        @if (d.materiales.length) {
          <section class="tarjeta" aria-labelledby="titulo-material">
            <h2 id="titulo-material">{{ t('tuMaterial') }}</h2>
            <ul class="materiales">
              @for (m of d.materiales; track m.material) {
                <li>
                  <div class="fila"><app-material [nombre]="m.material" />
                    <span><strong>{{ m.cantidadM3 | number:'1.0-3' }} m³</strong><app-ayuda termino="m3" etiqueta="m³" />
                      @if (camion(m.cantidadM3, d.m3PorCamion); as c) { <small>· {{ t('masOMenos') }} {{ c }}</small> }</span></div>
                  @if (d.estado !== 'anulado') {
                    <div class="barra" role="progressbar" [attr.aria-valuenow]="porcentaje(m)" aria-valuemin="0" aria-valuemax="100"
                      [attr.aria-label]="porcentaje(m) + '%'"><span [style.width.%]="porcentaje(m)"></span></div>
                    <small class="detalle">{{ avance(m) }}</small>
                  }
                </li>
              }
            </ul>
          </section>
        }

        <section class="tarjeta" aria-labelledby="titulo-datos">
          <h2 id="titulo-datos">{{ t('datos') }}</h2>
          <dl class="datos">
            <div><dt>{{ t('dondeRetiras') }}<app-ayuda termino="planta" etiqueta="Planta" /></dt><dd>{{ d.planta }}@if (d.ubicacion) { <small>{{ d.ubicacion }}</small> }</dd></div>
            @if (d.fechaRetiro) { <div><dt>{{ t('fechaRetiro') }}</dt><dd>{{ d.fechaRetiro | date:'dd/MM/yyyy':'UTC' }}</dd></div> }
            <div><dt>{{ t('totalPagar') }}</dt><dd>{{ d.total | currency:'CLP':'symbol-narrow':'1.0-0' }}</dd></div>
            @if (d.memo) { <div><dt>{{ t('memo') }}<app-ayuda termino="memo" etiqueta="Memo" /></dt><dd>N° {{ d.memo }}@if (d.memoVenceEn && !d.cim) { <small>{{ t('venceEl') }} {{ d.memoVenceEn | date:'dd/MM/yyyy':'UTC' }}</small> }</dd></div> }
            @if (d.cim) { <div><dt>CIM<app-ayuda termino="cim" etiqueta="CIM" /></dt><dd>{{ d.cim }}</dd></div> }
            @if (d.retiroVenceEn) { <div><dt>{{ t('plazoRetiro') }}</dt><dd>{{ d.retiroVenceEn | date:'dd/MM/yyyy':'UTC' }}</dd></div> }
            @if (d.giro) { <div><dt>{{ t('giro') }}<app-ayuda termino="giro" etiqueta="Giro" /></dt><dd>{{ d.giro }}</dd></div> }
            @if (d.fechaPago) { <div><dt>{{ t('pagasteEl') }}</dt><dd>{{ d.fechaPago | date:'dd/MM/yyyy':'UTC' }}</dd></div> }
            <div><dt>{{ t('solicitudEl') }}</dt><dd>{{ d.creadoEn | date:'dd/MM/yyyy' }}</dd></div>
          </dl>
          <p class="nota">{{ t('notaFinal') }}</p>
        </section>
        <div class="acciones solo-pantalla">
          <button class="boton boton--secundario" type="button" (click)="cargar()">{{ t('actualizar') }}</button>
          <button class="boton boton--secundario" type="button" (click)="imprimir()">{{ t('imprimir') }}</button>
        </div>
      }
    </main>
  `,
  styles: [`
    :host { display: block; min-height: 100vh; background: var(--fondo); }
    .pagina { display: grid; gap: .9rem; max-width: 44rem; margin: 0 auto; padding: 1rem 1rem 2.5rem; }
    .cabecera { display: flex; align-items: center; gap: .75rem; }
    .cabecera > div { flex: 1; }
    .cabecera small { color: var(--texto-suave); }
    .cabecera h1 { margin: 0; font-size: 1.5rem; }
    .marca { display: grid; place-items: center; width: 2.4rem; height: 2.4rem; border-radius: 12px; background: var(--primario); color: #fff; font-weight: 800; }
    .idioma { min-height: 40px; padding: .3rem .7rem; border: 1px solid var(--borde); border-radius: 999px; background: var(--superficie); font: inherit; font-weight: 600; cursor: pointer; }
    .tarjeta { display: grid; gap: .75rem; padding: 1rem 1.1rem; border: 1px solid var(--borde); border-radius: var(--radio); background: var(--superficie); box-shadow: var(--sombra); }
    .tarjeta h2 { margin: 0; font-size: 1.15rem; }
    .mensaje { text-align: center; }
    .estado__cabecera { display: flex; align-items: center; justify-content: space-between; gap: .5rem; flex-wrap: wrap; }
    .folio { margin: 0; color: var(--texto-suave); }
    .escuchar { display: inline-flex; align-items: center; gap: .35rem; min-height: 44px; padding: .35rem .9rem; border: 1px solid var(--primario-borde); border-radius: 999px;
      background: var(--primario-suave); color: var(--primario); font: inherit; font-weight: 700; cursor: pointer; }
    .escuchar span { font-size: 1.2rem; }
    .estado h2 { font-size: 1.45rem; }
    .ahora { padding: .85rem 1rem; border-radius: var(--radio-control); background: var(--primario-suave); border: 1px solid var(--primario-borde); }
    .ahora small { display: block; font-weight: 700; color: var(--primario); text-transform: uppercase; letter-spacing: .04em; font-size: .75rem; }
    .ahora p { margin: .2rem 0 0; font-size: 1.15rem; font-weight: 600; line-height: 1.45; }
    .estado[data-estado='entregado'] .ahora { background: var(--exito-suave); border-color: var(--exito-suave); }
    .estado[data-estado='entregado'] .ahora small { color: var(--exito); }
    .estado[data-estado='anulado'] .ahora { background: var(--peligro-suave); border-color: var(--peligro-suave); }
    .estado[data-estado='anulado'] .ahora small { color: var(--peligro); }
    .encuesta { text-align: center; }
    .caritas { display: flex; justify-content: center; gap: .75rem; }
    .caritas button { display: grid; justify-items: center; gap: .2rem; min-width: 5rem; padding: .6rem .5rem; border: 2px solid var(--borde); border-radius: 16px;
      background: var(--superficie); font: inherit; cursor: pointer; }
    .caritas button span { font-size: 2.4rem; line-height: 1; }
    .caritas button.elegida { border-color: var(--primario); background: var(--primario-suave); }
    .error { margin: 0; color: var(--peligro); }
    .materiales { display: grid; gap: .9rem; margin: 0; padding: 0; list-style: none; }
    .fila { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .4rem; }
    .fila small { color: var(--texto-suave); }
    .barra { height: .7rem; margin-top: .4rem; border-radius: 999px; background: var(--campo); overflow: hidden; }
    .barra span { display: block; height: 100%; background: var(--exito); border-radius: inherit; }
    .detalle { display: block; margin-top: .3rem; color: var(--texto-suave); }
    .datos { display: grid; grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr)); gap: .65rem 1rem; margin: 0; }
    .datos dt { color: var(--texto-suave); font-size: .85rem; }
    .datos dd { margin: .1rem 0 0; font-weight: 600; }
    .datos dd small { display: block; font-weight: 400; color: var(--texto-suave); }
    .nota { margin: 0; color: var(--texto-suave); }
    .acciones { display: flex; gap: .6rem; justify-content: center; }
    .boton { min-height: 44px; }
    @media print { .solo-pantalla { display: none !important; } .tarjeta { box-shadow: none; } :host { background: #fff; } }
  `],
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SeguimientoComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly destruccion = inject(DestroyRef);
  private readonly clave = this.ruta.snapshot.paramMap.get('clave') ?? '';
  private notaPedida = Number(this.ruta.snapshot.queryParamMap.get('nota')) || 0;
  readonly rapanui = rapanuiDisponible;
  readonly puedeHablar = typeof window !== 'undefined' && 'speechSynthesis' in window;
  readonly caritas = [{ nota: 1, cara: '🙁', texto: 'malo' }, { nota: 2, cara: '😐', texto: 'regular' }, { nota: 3, cara: '😀', texto: 'bueno' }] as const;
  readonly idioma = signal<Idioma>('es');
  readonly datos = signal<Seguimiento | null>(null);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly hablando = signal(false);
  readonly encuesta = signal(0);
  readonly enviandoEncuesta = signal(false);
  readonly errorEncuesta = signal('');
  readonly titulo = computed(() => {
    const d = this.datos();
    return d ? texto(('estado_' + d.estado) as ClaveTexto, this.idioma()) : '';
  });
  readonly queHacer = computed(() => {
    const d = this.datos();
    return d ? queHacerVecino(d.estado, d.total, d.planta, this.idioma(), d.modalidad, { vence: d.memoVenceEn, retiro: d.fechaRetiro }) : '';
  });

  constructor() {
    this.destruccion.onDestroy(() => { if (this.puedeHablar) window.speechSynthesis.cancel(); });
    // Chrome carga la lista de voces de a poco: se pide antes para tener la voz en español lista.
    if (this.puedeHablar) window.speechSynthesis.getVoices();
  }

  ngOnInit(): void { this.cargar(); }

  t(clave: ClaveTexto): string { return texto(clave, this.idioma()); }

  cambiarIdioma(): void {
    this.detenerVoz();
    this.idioma.update((i) => i === 'es' ? 'rap' : 'es');
  }

  cargar(): void {
    this.cargando.set(true);
    this.error.set('');
    this.http.get<Seguimiento>('/api/seguimiento/' + encodeURIComponent(this.clave)).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        this.datos.set(datos);
        this.encuesta.set(datos.encuesta);
        this.cargando.set(false);
        // Si llegó desde la carita del correo, se guarda esa respuesta sin pedir otro toque.
        if (datos.puedeOpinar && this.notaPedida >= 1 && this.notaPedida <= 3) this.opinar(this.notaPedida);
        this.notaPedida = 0;
      },
      error: (err) => {
        this.cargando.set(false);
        this.error.set(mensajeError(err, 'Revisa tu conexión a internet e inténtalo de nuevo.'));
      },
    });
  }

  opinar(nota: number): void {
    if (this.enviandoEncuesta()) return;
    this.enviandoEncuesta.set(true);
    this.errorEncuesta.set('');
    this.http.post<{ encuesta: number }>('/api/seguimiento/' + encodeURIComponent(this.clave) + '/encuesta', { nota })
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: (r) => { this.encuesta.set(r.encuesta); this.enviandoEncuesta.set(false); },
        error: (err) => { this.enviandoEncuesta.set(false); this.errorEncuesta.set(mensajeError(err, 'No pudimos guardar tu respuesta. Inténtalo de nuevo.')); },
      });
  }

  /** Lee en voz alta el estado, qué hacer y qué llevar. Lo hace el mismo celular, sin costo. */
  escuchar(): void {
    if (!this.puedeHablar) return;
    if (this.hablando()) { this.detenerVoz(); return; }
    const d = this.datos();
    if (!d) return;
    const llevar = queLlevar(d.estado, d.total, this.idioma(), d.modalidad).map((c) => c.texto);
    const frases = [this.titulo() + '.', this.t('ahoraTeToca') + ': ' + this.queHacer()];
    if (llevar.length) frases.push(this.t('queLlevar') + ': ' + llevar.join(', ') + '.');
    const voz = new SpeechSynthesisUtterance(textoParaVoz(frases.join(' ')));
    voz.lang = 'es-CL';
    // Si el teléfono tiene una voz en español, se usa esa; una voz en inglés diría «dólares».
    const voces = window.speechSynthesis.getVoices();
    const espanol = voces.find((v) => v.lang.replace('_', '-') === 'es-CL') ?? voces.find((v) => v.lang.toLowerCase().startsWith('es'));
    if (espanol) voz.voice = espanol;
    voz.rate = 0.9;
    voz.onend = voz.onerror = () => this.hablando.set(false);
    window.speechSynthesis.cancel();
    window.speechSynthesis.speak(voz);
    this.hablando.set(true);
  }

  private detenerVoz(): void {
    if (this.puedeHablar) window.speechSynthesis.cancel();
    this.hablando.set(false);
  }

  camion(cantidad: number, porCamion: number): string { return camionadas(cantidad, porCamion); }

  porcentaje(m: MaterialSeguimiento): number {
    return m.cantidadM3 > 0 ? Math.min(100, Math.round((m.entregadoM3 / m.cantidadM3) * 100)) : 0;
  }

  avance(m: MaterialSeguimiento): string {
    if (m.entregadoM3 <= 0) return this.t('todaviaNo');
    if (m.entregadoM3 >= m.cantidadM3) return this.t('todoRetirado');
    return texto('yaRetiraste', this.idioma(), { retirado: m3.format(m.entregadoM3), pendiente: m3.format(m.cantidadM3 - m.entregadoM3) });
  }

  imprimir(): void { window.print(); }
}
