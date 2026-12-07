import { DatePipe } from '@angular/common';
import { HttpClient } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { finalize } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { FormatoDirective } from '../../shared/formato.directive';

interface Configuracion {
  rutOrganizacionDesde: number;
  mesInicio: number;
  segundosRotacion: number;
  enlaceActivo: boolean;
  enlaceCreadoEn: string | null;
}

const meses = ['enero', 'febrero', 'marzo', 'abril', 'mayo', 'junio', 'julio', 'agosto', 'septiembre', 'octubre', 'noviembre', 'diciembre'];

/** Administración: enlace del televisor y reglas provisorias del dashboard. */
@Component({
  selector: 'app-configuracion-pantalla',
  imports: [DatePipe, FormsModule, FormatoDirective],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (error()) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
    @if (config(); as c) {
      <div class="rejilla">
        <section class="tarjeta tarjeta__contenido" aria-labelledby="titulo-enlace">
          <h3 id="titulo-enlace">Enlace del televisor</h3>
          <p class="texto-suave">El televisor abre este enlace en pantalla completa y no necesita una sesión abierta. Solo muestra totales, sin nombres ni RUT.</p>
          @if (enlace(); as url) {
            <div class="alerta alerta--exito" role="status">
              <strong>Enlace nuevo.</strong> Cópialo ahora: por seguridad no se vuelve a mostrar.
              <div class="enlace">
                <input class="control" type="text" readonly [value]="url" aria-label="Enlace de pantalla" (focus)="$any($event.target).select()">
                <button class="boton" type="button" (click)="copiar(url)">{{ copiado() ? 'Copiado' : 'Copiar' }}</button>
              </div>
              <a [href]="url" target="_blank" rel="noopener">Abrir la pantalla en otra pestaña</a>
            </div>
          } @else if (c.enlaceActivo) {
            <p>Hay un enlace activo desde el {{ c.enlaceCreadoEn | date:'dd/MM/yyyy' }}. Si se perdió o alguien más lo tiene, crea uno nuevo: el anterior deja de funcionar al instante.</p>
          } @else {
            <p>No hay un enlace activo. El televisor no muestra datos hasta que crees uno.</p>
          }
          <div class="acciones">
            <button class="boton" type="button" (click)="crearEnlace()" [disabled]="guardando()">{{ c.enlaceActivo ? 'Crear enlace nuevo' : 'Crear enlace' }}</button>
            @if (c.enlaceActivo) {
              <button class="boton boton--peligro" type="button" (click)="anularEnlace()" [disabled]="guardando()">{{ confirmarAnular() ? '¿Anular? Confirmar' : 'Anular enlace' }}</button>
            }
          </div>
          <p class="texto-suave nota">Para instalarlo: abre el enlace en el navegador del televisor, un mini PC o un Chromecast y presiona F11 (pantalla completa).</p>
        </section>

        <form class="tarjeta tarjeta__contenido" aria-labelledby="titulo-reglas" (ngSubmit)="guardar()" #f="ngForm">
          <h3 id="titulo-reglas">Reglas del dashboard</h3>
          <p class="texto-suave">Son provisorias: ajústalas cuando el MOP las confirme.</p>
          <div class="campo">
            <label for="rut-desde">Es organización desde el RUT</label>
            <input id="rut-desde" type="number" inputmode="numeric" appFormato="entero" min="1000000" max="99999999" step="1" name="rut" required [(ngModel)]="c.rutOrganizacionDesde">
            <small>Además, cuenta como organización todo cliente marcado como empresa o institución.</small>
          </div>
          <div class="campo">
            <label for="mes-inicio">El año de los indicadores parte en</label>
            <select id="mes-inicio" name="mes" [(ngModel)]="c.mesInicio">
              @for (m of meses; track m; let i = $index) { <option [ngValue]="i + 1">{{ m }}</option> }
            </select>
            <small>Enero = año calendario. Se usa para familias beneficiadas y presupuesto.</small>
          </div>
          <div class="campo">
            <label for="rotacion">Segundos por lámina en el televisor</label>
            <input id="rotacion" type="number" inputmode="numeric" appFormato="entero" min="10" max="300" step="1" name="rotacion" required [(ngModel)]="c.segundosRotacion">
          </div>
          @if (aviso()) { <p class="alerta alerta--exito" role="status">{{ aviso() }}</p> }
          <div class="acciones"><button class="boton" type="submit" [disabled]="guardando() || f.invalid">{{ guardando() ? 'Guardando…' : 'Guardar reglas' }}</button></div>
        </form>
      </div>
    } @else if (!error()) {
      <p class="tarjeta cargando" role="status">Cargando configuración…</p>
    }
  `,
  styles: [`
    .rejilla { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1rem; align-items: start; }
    .tarjeta__contenido { display: grid; gap: .8rem; }
    h3, p { margin: 0; }
    .enlace { display: flex; gap: .5rem; margin: .6rem 0; }
    .enlace input { flex: 1; min-width: 0; font-family: ui-monospace, monospace; font-size: .85rem; }
    .nota { font-size: .88rem; }
    @media (max-width: 900px) { .rejilla { grid-template-columns: 1fr; } }
  `],
})
export class ConfiguracionPantallaComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly destruccion = inject(DestroyRef);
  readonly cambio = output<void>();
  readonly meses = meses;
  readonly config = signal<Configuracion | null>(null);
  readonly enlace = signal('');
  readonly error = signal('');
  readonly aviso = signal('');
  readonly guardando = signal(false);
  readonly copiado = signal(false);
  readonly confirmarAnular = signal(false);

  ngOnInit(): void { this.cargar(); }

  cargar(): void {
    this.http.get<Configuracion>('/api/dashboard/configuracion').pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (c) => this.config.set(c),
      error: (err) => this.error.set(mensajeError(err, 'No pudimos cargar la configuración.')),
    });
  }

  guardar(): void {
    const c = this.config();
    if (!c) return;
    this.guardando.set(true);
    this.aviso.set('');
    this.error.set('');
    this.http.put<Configuracion>('/api/dashboard/configuracion', {
      rutOrganizacionDesde: Number(c.rutOrganizacionDesde), mesInicio: Number(c.mesInicio), segundosRotacion: Number(c.segundosRotacion),
    }).pipe(finalize(() => this.guardando.set(false)), takeUntilDestroyed(this.destruccion)).subscribe({
      next: (nueva) => { this.config.set(nueva); this.aviso.set('Reglas guardadas.'); this.cambio.emit(); },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos guardar las reglas.')),
    });
  }

  crearEnlace(): void {
    this.guardando.set(true);
    this.error.set('');
    this.copiado.set(false);
    this.http.post<{ token: string }>('/api/dashboard/enlace', {}).pipe(finalize(() => this.guardando.set(false)), takeUntilDestroyed(this.destruccion)).subscribe({
      next: ({ token }) => { this.enlace.set(`${location.origin}/pantalla#${token}`); this.cargar(); },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos crear el enlace.')),
    });
  }

  anularEnlace(): void {
    if (!this.confirmarAnular()) {
      this.confirmarAnular.set(true);
      return;
    }
    this.confirmarAnular.set(false);
    this.guardando.set(true);
    this.http.delete('/api/dashboard/enlace').pipe(finalize(() => this.guardando.set(false)), takeUntilDestroyed(this.destruccion)).subscribe({
      next: () => { this.enlace.set(''); this.cargar(); },
      error: (err) => this.error.set(mensajeError(err, 'No pudimos anular el enlace.')),
    });
  }

  copiar(url: string): void {
    void navigator.clipboard?.writeText(url).then(() => this.copiado.set(true)).catch(() => undefined);
  }
}
