import { HttpClient, HttpErrorResponse, HttpHeaders } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { DashboardMOP, horaRapaNui, laminasDashboard, recargaDashboardMs } from '../../core/dashboard';
import { TableroDashboardComponent } from './tablero-dashboard.component';

type WakeLock = { release(): Promise<void> };
type NavegadorConWakeLock = Navigator & { wakeLock?: { request(tipo: 'screen'): Promise<WakeLock> } };

/**
 * Pantalla del televisor del MOP. Se abre con el enlace de pantalla que genera Administración
 * (/pantalla#<enlace>) o, sin enlace, con la sesión de un funcionario del MOP.
 * Rota las láminas sola, recarga cada 5 minutos y, si se corta internet, mantiene los últimos datos.
 */
@Component({
  selector: 'app-pantalla-dashboard',
  imports: [TableroDashboardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <main class="pantalla" [class.sin-cursor]="cursorOculto()" (mousemove)="moverCursor()">
      @if (datos(); as d) {
        <header class="barra">
          <div class="barra__titulo">
            <span class="marca">Áridos Rapa Nui · MOP</span>
            <h1>{{ laminaActual().titulo }}</h1>
          </div>
          <div class="barra__estado">
            <span class="puntos" aria-hidden="true">
              @for (l of laminas(); track l.titulo; let i = $index) { <i [class.activo]="i === posicion()"></i> }
            </span>
            <span>Lámina {{ posicion() + 1 }} de {{ laminas().length }} · {{ d.mes }}</span>
            @if (sinConexionDesde(); as desde) {
              <strong class="aviso" role="status">Sin conexión desde las {{ desde }}. Se muestran los últimos datos.</strong>
            } @else {
              <span>Actualizado a las {{ hora(d.generadoEn) }}</span>
            }
          </div>
          <span class="reloj" aria-hidden="true">{{ reloj() }}</span>
        </header>
        <app-tablero-dashboard class="tablero" modo="tv" [datos]="d" [laminas]="[laminaActual()]" />
        <footer class="pie">
          Cifras del mes en curso. Las flechas comparan con {{ d.mesAnterior }}.
          <button type="button" class="completa" (click)="pantallaCompleta()">Pantalla completa</button>
        </footer>
      } @else if (error()) {
        <div class="mensaje" role="alert"><h1>Dashboard del MOP</h1><p>{{ error() }}</p></div>
      } @else {
        <div class="mensaje" role="status"><h1>Dashboard del MOP</h1><p>Conectando…</p></div>
      }
    </main>
  `,
  styles: [`
    :host { position: fixed; inset: 0; display: block; background: #0d111a; color: #f3f5fa; color-scheme: dark; }
    .pantalla { display: grid; height: 100dvh; grid-template-rows: auto minmax(0, 1fr) auto; gap: 1.6vh; padding: 2.4vh 2.6vw; overflow: hidden; }
    .sin-cursor, .sin-cursor * { cursor: none !important; }
    .barra { display: grid; grid-template-columns: 1fr auto auto; align-items: end; gap: 3vw; }
    .marca { color: #9aa4ba; font-size: max(20px, 2.4vh); font-weight: 700; letter-spacing: .06em; text-transform: uppercase; }
    h1 { margin: .4vh 0 0; font-size: max(40px, 5.4vh); letter-spacing: -.02em; line-height: 1.05; }
    .barra__estado { display: grid; justify-items: end; gap: .6vh; color: #aeb6c8; font-size: max(20px, 2.5vh); text-align: right; }
    .puntos { display: flex; gap: .8vh; }
    .puntos i { width: 1.4vh; height: 1.4vh; border-radius: 50%; background: #3a4560; }
    .puntos i.activo { background: #f3f5fa; }
    .aviso { color: #fcd34d; }
    .reloj { font-size: max(48px, 7.4vh); font-weight: 800; font-variant-numeric: tabular-nums; letter-spacing: -.02em; line-height: 1; }
    .tablero { min-height: 0; }
    .pie { display: flex; align-items: center; justify-content: space-between; gap: 2vw; color: #8b95ab; font-size: max(18px, 2.1vh); }
    .completa { padding: .5vh 1.2vh; border: 1px solid #3a4560; border-radius: 1vh; background: transparent; color: #aeb6c8; font: inherit; opacity: 0; cursor: pointer; transition: opacity .2s; }
    .pantalla:hover .completa, .completa:focus-visible { opacity: 1; }
    .sin-cursor .completa { opacity: 0 !important; }
    .mensaje { display: grid; place-content: center; height: 100dvh; padding: 5vw; text-align: center; }
    .mensaje p { max-width: 40ch; color: #c9d0de; font-size: max(24px, 3.2vh); }
  `],
})
export class PantallaDashboardComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  /** Solo rotan las láminas que tienen al menos un cuadro con datos. */
  readonly laminas = computed(() => {
    const d = this.datos();
    if (!d) return laminasDashboard;
    const listos = new Set(d.indicadores.filter((i) => i.listo).map((i) => i.clave));
    const conDatos = laminasDashboard.filter((l) => l.claves.some((c) => listos.has(c)));
    return conDatos.length ? conDatos : laminasDashboard;
  });
  readonly datos = signal<DashboardMOP | null>(null);
  readonly error = signal('');
  readonly sinConexionDesde = signal('');
  readonly indice = signal(0);
  readonly reloj = signal(horaRapaNui(new Date()));
  readonly cursorOculto = signal(false);
  readonly posicion = computed(() => this.indice() % this.laminas().length);
  readonly laminaActual = computed(() => this.laminas()[this.posicion()]);
  private readonly token = decodeURIComponent(location.hash.replace(/^#/, '').replace(/^t=/, ''));
  private rotacion?: ReturnType<typeof setInterval>;
  private segundosRotacion = 0;
  private temporizadorCursor?: ReturnType<typeof setTimeout>;
  private bloqueoPantalla?: WakeLock;

  ngOnInit(): void {
    this.cargar();
    const recarga = setInterval(() => this.cargar(), recargaDashboardMs);
    const reloj = setInterval(() => this.reloj.set(horaRapaNui(new Date())), 15_000);
    const teclas = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') this.mover(1);
      if (e.key === 'ArrowLeft') this.mover(-1);
    };
    const visibilidad = () => { if (document.visibilityState === 'visible') void this.mantenerEncendida(); };
    addEventListener('keydown', teclas);
    document.addEventListener('visibilitychange', visibilidad);
    void this.mantenerEncendida();
    this.moverCursor();
    this.destruccion.onDestroy(() => {
      clearInterval(recarga);
      clearInterval(reloj);
      clearInterval(this.rotacion);
      clearTimeout(this.temporizadorCursor);
      removeEventListener('keydown', teclas);
      document.removeEventListener('visibilitychange', visibilidad);
      void this.bloqueoPantalla?.release().catch(() => undefined);
    });
  }

  cargar(): void {
    const peticion = this.token
      ? this.http.get<DashboardMOP>('/api/pantalla/dashboard', { headers: new HttpHeaders({ 'X-Pantalla': this.token }) })
      : this.http.get<DashboardMOP>('/api/dashboard');
    peticion.subscribe({
      next: (d) => {
        this.datos.set(d);
        this.error.set('');
        this.sinConexionDesde.set('');
        this.programarRotacion(d.segundosRotacion);
      },
      error: (err: unknown) => {
        const estado = err instanceof HttpErrorResponse ? err.status : 0;
        if (estado === 401 || estado === 403) {
          this.datos.set(null);
          this.error.set(this.token
            ? 'Este enlace de pantalla ya no es válido. Pide un enlace nuevo a Administración (Dashboard → Pantalla).'
            : 'Para ver el dashboard, abre el enlace de pantalla que entrega Administración o ingresa con una cuenta de Ventas o Estadísticas.');
          return;
        }
        if (!this.datos()) this.error.set('No pudimos conectar con el sistema. Se reintentará en 5 minutos.');
        else if (!this.sinConexionDesde()) this.sinConexionDesde.set(horaRapaNui(new Date()));
      },
    });
  }

  private programarRotacion(segundos: number): void {
    const s = Math.min(Math.max(segundos || 20, 10), 300);
    if (s === this.segundosRotacion) return;
    this.segundosRotacion = s;
    clearInterval(this.rotacion);
    this.rotacion = setInterval(() => this.mover(1), s * 1000);
  }

  mover(paso: number): void {
    const n = this.laminas().length;
    this.indice.update((i) => (i + paso + n) % n);
  }

  moverCursor(): void {
    this.cursorOculto.set(false);
    clearTimeout(this.temporizadorCursor);
    this.temporizadorCursor = setTimeout(() => this.cursorOculto.set(true), 3000);
  }

  pantallaCompleta(): void {
    void document.documentElement.requestFullscreen?.().catch(() => undefined);
  }

  hora(fecha: string): string { return horaRapaNui(fecha); }

  /** Evita que el televisor o el computador se apaguen por inactividad, si el navegador lo permite. */
  private async mantenerEncendida(): Promise<void> {
    try {
      this.bloqueoPantalla = await (navigator as NavegadorConWakeLock).wakeLock?.request('screen');
    } catch {
      // Sin permiso o sin soporte: la pantalla sigue funcionando igual.
    }
  }
}
