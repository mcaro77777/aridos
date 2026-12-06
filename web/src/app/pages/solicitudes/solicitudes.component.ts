import { DatePipe, DecimalPipe, DOCUMENT } from '@angular/common';
import { afterRenderEffect, ChangeDetectionStrategy, Component, computed, DestroyRef, ElementRef, inject, OnInit, signal, viewChild } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Scroller } from 'primeng/scroller';
import type { ScrollerLazyLoadEvent } from 'primeng/types/scroller';
import { debounceTime, finalize, Subscription, tap } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { mensajeError } from '../../core/errores';
import { Solicitante, SolicitudFila } from '../../core/modelos';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-solicitudes',
  imports: [FormatoDirective, ReactiveFormsModule, RouterLink, DatePipe, DecimalPipe, Scroller, EstadoVacioComponent, IconoComponent],
  template: `
    <header class="encabezado-pagina">
      <div><h1>Solicitudes</h1><p>Consulta las compras y controla cuánto falta por entregar.</p></div>
      <a class="boton" routerLink="/solicitudes/nueva"><app-icono nombre="mas" />Nueva solicitud</a>
    </header>
    <section class="tarjeta filtros" [formGroup]="filtros" aria-label="Filtros de solicitudes">
      <div class="campo campo--buscar"><label for="buscar">Buscar</label><span><app-icono nombre="buscar" /><input id="buscar" type="search" formControlName="buscar" placeholder="Código, solicitante o memo" /></span></div>
      <div class="campo"><label for="estado">Estado de entrega</label><select id="estado" formControlName="estado"><option value="">Todos</option><option value="sin_entrega">Sin entrega</option><option value="parcial">Parcial</option><option value="completa">Completa</option><option value="sobreentrega">Sobreentrega</option><option value="anulada">Anulada</option></select></div>
      <div class="campo">
        <label for="solicitante">Solicitante</label>
        <select id="solicitante" formControlName="solicitanteId" (focus)="cargarSolicitantes()" (pointerdown)="cargarSolicitantes()"
          [attr.aria-busy]="cargandoSolicitantes()" aria-describedby="estado-solicitantes">
          <option value="">{{ cargandoSolicitantes() ? 'Cargando solicitantes…' : 'Todos' }}</option>
          @for (item of solicitantes() ?? []; track item.id) { <option [value]="item.id">{{ item.nombre }}</option> }
        </select>
        <small id="estado-solicitantes" role="status" [class.solo-lector]="!errorSolicitantes()">
          @if (errorSolicitantes()) { No se pudo cargar el filtro. <button class="boton boton--texto" type="button" (click)="cargarSolicitantes()">Reintentar</button> }
          @else if (cargandoSolicitantes()) { Cargando solicitantes… }
        </small>
      </div>
      <div class="campo"><label for="anio">Año</label><input id="anio" type="number" inputmode="numeric" appFormato="entero" min="2000" max="2100" formControlName="anio" /></div>
      <button class="boton boton--secundario limpiar" type="button" (click)="limpiar()">Limpiar</button>
    </section>
    @if (error()) { <div class="alerta alerta--error separacion" role="alert">{{ error() }} <button class="boton boton--texto" type="button" (click)="reintentar()">Reintentar</button></div> }
    <section class="tarjeta listado" [attr.aria-busy]="cargando()" aria-labelledby="titulo-registros">
      <div class="tarjeta__cabecera">
        <div>
          <h2 id="titulo-registros">Registros</h2>
          @if (!cargando() && (!error() || total() > 0)) {
            <small class="texto-suave" role="status">{{ total() | number:'1.0-0' }} {{ total() === 1 ? 'solicitud' : 'solicitudes' }}</small>
          }
        </div>
      </div>
      @if (cargando()) { <div class="cargando" role="status">Buscando solicitudes…</div> }
      @else if (total() > 0) {
        <div class="tabla-virtual" role="table" aria-label="Solicitudes" aria-colcount="7"
          [attr.aria-rowcount]="total() + 1" [style.--alto-fila]="altoFila() + 'px'">
          <div class="encabezado-tabla" role="row" aria-rowindex="1">
            <div role="columnheader">Referencia</div>
            <div role="columnheader">Solicitante</div>
            <div role="columnheader">Compra</div>
            <div role="columnheader" class="numero">Comprado</div>
            <div role="columnheader" class="numero">Entregado</div>
            <div role="columnheader">Avance</div>
            <div role="columnheader">Estado</div>
          </div>
          <p-virtualscroller [items]="solicitudes()" [itemSize]="altoFila()" [scrollHeight]="altoVista()"
            [unstyled]="true" [tabindex]="0" [pt]="atributosScroller" [lazy]="true" [delay]="60"
            [numToleratedItems]="3" (onLazyLoad)="cargarRango($event)">
            <ng-template #item let-solicitud let-opciones="options">
              @if (solicitud) {
                <div class="fila-solicitud" role="row" [attr.aria-rowindex]="opciones.index + 2">
                  <div class="celda-referencia" role="cell">
                    <div class="referencia-contenido">
                      <a class="referencia-enlace" [routerLink]="['/solicitudes', solicitud.id]" [attr.aria-label]="'Abrir detalle de la solicitud ' + solicitud.codigoReferencia">
                        <span class="codigo-referencia" [title]="solicitud.codigoReferencia">{{ solicitud.codigoReferencia }}</span><span class="referencia-accion">Ver detalle <b aria-hidden="true">→</b></span>
                      </a>
                      <small>{{ etiquetaTipo(solicitud.tipoReferencia) }}</small>
                    </div>
                  </div>
                  <div class="celda-solicitante" role="cell" [title]="solicitud.nombreSolicitante">{{ solicitud.nombreSolicitante }}</div>
                  <div class="celda-compra" data-etiqueta="Compra" role="cell">{{ solicitud.fechaCompra | date:'dd/MM/yyyy' }}</div>
                  <div class="celda-comprado numero" data-etiqueta="Comprado" role="cell">{{ solicitud.cantidadTotalComprada | number:'1.0-2' }}</div>
                  <div class="celda-entregado numero" data-etiqueta="Entregado" role="cell">{{ solicitud.cantidadTotalEntregada | number:'1.0-2' }}</div>
                  <div class="celda-avance" data-etiqueta="Avance" role="cell">
                    <div class="avance"><span>{{ solicitud.porcentajeEntregado | number:'1.0-0' }}%</span><div class="barra-progreso" aria-hidden="true"><i [style.width.%]="solicitud.porcentajeEntregado"></i></div></div>
                  </div>
                  <div class="celda-estado" role="cell"><span [class]="'insignia insignia--' + solicitud.estadoCumplimiento">{{ etiquetaEstado(solicitud.estadoCumplimiento) }}</span></div>
                </div>
              } @else {
                <div class="fila-solicitud fila-pendiente" aria-hidden="true"><span></span><span></span><span></span></div>
              }
            </ng-template>
          </p-virtualscroller>
        </div>
      }
      @else if (!error()) { <app-estado-vacio titulo="No encontramos solicitudes" detalle="Prueba con otros filtros o registra una solicitud nueva." /> }
    </section>
  `,
  styleUrl: './solicitudes.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SolicitudesComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly fb = inject(FormBuilder);
  private readonly destruccion = inject(DestroyRef);
  private readonly documento = inject(DOCUMENT);
  private readonly porPagina = 25;
  private readonly scroller = viewChild(Scroller);
  private readonly contenedorFilas = viewChild<Scroller, ElementRef<HTMLElement>>(Scroller, { read: ElementRef });
  private readonly altoDisponible = signal(0);
  private readonly medioCompacto = this.documento.defaultView?.matchMedia?.('(max-width: 1050px)');
  private readonly vistaCompacta = signal(this.medioCompacto?.matches ?? false);
  private peticiones = new Subscription();
  private readonly solicitados = new Set<number>();
  private readonly completados = new Set<number>();
  private readonly fallidos = new Set<number>();
  readonly solicitudes = signal<(SolicitudFila | undefined)[]>([]);
  readonly solicitantes = signal<Pick<Solicitante, 'id' | 'nombre'>[] | null>(null);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly cargandoSolicitantes = signal(false);
  readonly errorSolicitantes = signal(false);
  readonly total = computed(() => this.solicitudes().length);
  readonly altoFila = computed(() => this.vistaCompacta() ? 132 : 54);
  readonly altoVista = computed(() => {
    const altoFila = this.altoFila();
    return `${Math.min(this.total() * altoFila, Math.max(altoFila, this.altoDisponible()))}px`;
  });
  readonly atributosScroller = {
    root: { class: 'viewport-solicitudes', role: 'rowgroup' },
    content: { class: 'contenido-solicitudes' },
    spacer: { class: 'espaciador-solicitudes', 'aria-hidden': 'true' },
  };
  readonly filtros = this.fb.nonNullable.group({ buscar: '', estado: '', solicitanteId: '', anio: new Date().getFullYear() });

  constructor() {
    afterRenderEffect({
      read: (alLimpiar) => {
        const filas = this.contenedorFilas()?.nativeElement;
        const contenido = filas?.closest('main');
        const ventana = this.documento.defaultView;
        if (!filas || !contenido || !ventana) return;

        const ajustarAlto = () => {
          // El borde inferior de main incluye los filtros, las cabeceras y el relleno final.
          const altoOcupado = contenido.getBoundingClientRect().bottom + ventana.scrollY - filas.getBoundingClientRect().height;
          this.altoDisponible.set(Math.floor(this.documento.documentElement.clientHeight - altoOcupado));
        };
        const observador = new ResizeObserver(ajustarAlto);
        observador.observe(contenido, { box: 'border-box' });
        ventana.addEventListener('resize', ajustarAlto);
        ajustarAlto();
        alLimpiar(() => {
          observador.disconnect();
          ventana.removeEventListener('resize', ajustarAlto);
        });
      },
    });
  }

  ngOnInit(): void {
    const alCambiarVista = (evento: MediaQueryListEvent) => {
      this.scroller()?.scrollToIndex(0);
      this.vistaCompacta.set(evento.matches);
    };
    this.medioCompacto?.addEventListener('change', alCambiarVista);
    this.destruccion.onDestroy(() => this.medioCompacto?.removeEventListener('change', alCambiarVista));
    this.filtros.valueChanges.pipe(
      tap(() => this.reiniciar()),
      debounceTime(250),
      takeUntilDestroyed(this.destruccion),
    ).subscribe(() => this.cargarBloque(1));
    this.cargarBloque(1);
  }

  cargarRango(rango: ScrollerLazyLoadEvent): void {
    if (this.cargando()) return;
    const primerBloque = Math.floor(rango.first / this.porPagina) + 1;
    const ultimoBloque = Math.ceil(Math.min(rango.last, this.total()) / this.porPagina);
    for (let numero = primerBloque; numero <= ultimoBloque; numero++) {
      this.cargarBloque(numero);
    }
  }

  reintentar(): void {
    const pendientes = [...this.fallidos];
    this.fallidos.clear();
    this.error.set('');
    if (this.total() === 0) this.cargando.set(true);
    for (const numero of pendientes) this.cargarBloque(numero);
  }

  private cargarBloque(numero: number): void {
    if (this.solicitados.has(numero) || this.completados.has(numero) || this.fallidos.has(numero)) return;
    this.solicitados.add(numero);
    const f = this.filtros.getRawValue();
    this.peticiones.add(this.api.solicitudesPaginadas(numero, this.porPagina, {
      busqueda: f.buscar.trim(), estado: f.estado, solicitanteId: f.solicitanteId, anio: f.anio,
    }).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.solicitados.delete(numero)),
    ).subscribe({
      next: (datos) => {
        const anteriores = this.solicitudes();
        if (numero > 1 && anteriores.length !== datos.total) {
          this.reiniciar();
          this.cargarBloque(1);
          return;
        }
        const filas = anteriores.length === datos.total ? anteriores.slice() : new Array<SolicitudFila | undefined>(datos.total);
        const inicio = (numero - 1) * this.porPagina;
        datos.items.forEach((fila, indice) => filas[inicio + indice] = fila);
        this.completados.add(numero);
        this.solicitudes.set(filas);
        this.cargando.set(false);
      },
      error: (error) => {
        this.fallidos.add(numero);
        this.error.set(mensajeError(error, 'No pudimos cargar las solicitudes.'));
        this.cargando.set(false);
      },
    }));
  }

  private reiniciar(): void {
    this.peticiones.unsubscribe();
    this.peticiones = new Subscription();
    this.completados.clear();
    this.fallidos.clear();
    this.cargando.set(true);
    this.error.set('');
    this.solicitudes.set([]);
  }

  cargarSolicitantes(): void {
    if (this.solicitantes() !== null || this.cargandoSolicitantes()) return;
    this.cargandoSolicitantes.set(true);
    this.errorSolicitantes.set(false);
    this.api.solicitantesDeSolicitudes().pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.cargandoSolicitantes.set(false)),
    ).subscribe({
      next: (datos) => this.solicitantes.set(datos),
      error: () => this.errorSolicitantes.set(true),
    });
  }

  limpiar(): void { this.filtros.reset({ buscar: '', estado: '', solicitanteId: '', anio: new Date().getFullYear() }); }
  etiquetaEstado(estado: string): string { return ({ sin_entrega: 'Sin entrega', parcial: 'Parcial', completa: 'Completa', sobreentrega: 'Sobreentrega', anulada: 'Anulada' } as Record<string,string>)[estado] ?? estado; }
  etiquetaTipo(tipo: string): string { return tipo === 'centro_costo' ? 'Centro de costo' : 'CIM'; }
}
