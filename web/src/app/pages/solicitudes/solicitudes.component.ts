import { DatePipe, DecimalPipe } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, DestroyRef, inject, OnInit, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormBuilder, ReactiveFormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { debounceTime, finalize, Subscription, tap } from 'rxjs';
import { ApiService } from '../../core/api.service';
import { mensajeError } from '../../core/errores';
import { Solicitante, SolicitudFila } from '../../core/modelos';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';

@Component({
  selector: 'app-solicitudes',
  imports: [ReactiveFormsModule, RouterLink, DatePipe, DecimalPipe, EstadoVacioComponent, IconoComponent],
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
      <div class="campo"><label for="anio">Año</label><input id="anio" type="number" min="2000" max="2100" formControlName="anio" /></div>
      <button class="boton boton--secundario limpiar" type="button" (click)="limpiar()">Limpiar</button>
    </section>
    @if (error()) { <div class="alerta alerta--error separacion" role="alert">{{ error() }} <button class="boton boton--texto" type="button" (click)="cargar()">Reintentar</button></div> }
    <section class="tarjeta listado" [attr.aria-busy]="cargando()" aria-labelledby="titulo-registros">
      <div class="tarjeta__cabecera">
        <div>
          <h2 id="titulo-registros">Registros</h2>
          @if (!cargando() && !error()) {
            <small class="texto-suave" role="status">
              @if (total() > 0) { Mostrando {{ desde() }}–{{ hasta() }} de {{ total() | number:'1.0-0' }} {{ total() === 1 ? 'solicitud' : 'solicitudes' }} }
              @else { 0 solicitudes }
            </small>
          }
        </div>
        @if (paginas() > 1 && !error()) {
          <nav class="acciones paginacion" aria-label="Paginación de solicitudes">
            <button class="boton boton--secundario" type="button" (click)="cambiarPagina(-1)" [disabled]="cargando() || pagina() === 1">Anterior</button>
            <span class="texto-suave">Página {{ pagina() }} de {{ paginas() }}</span>
            <button class="boton boton--secundario" type="button" (click)="cambiarPagina(1)" [disabled]="cargando() || pagina() >= paginas()">Siguiente</button>
          </nav>
        }
      </div>
      @if (cargando()) { <div class="cargando" role="status">Buscando solicitudes…</div> }
      @else if (!error() && solicitudes().length === 0) { <app-estado-vacio titulo="No encontramos solicitudes" detalle="Prueba con otros filtros o registra una solicitud nueva." /> }
      @else if (!error()) {
        <div class="tabla-contenedor">
          <table class="tabla tabla--adaptable">
            <thead><tr><th>Referencia</th><th>Solicitante</th><th>Compra</th><th class="numero">Comprado</th><th class="numero">Entregado</th><th>Avance</th><th>Estado</th></tr></thead>
            <tbody>
              @for (solicitud of solicitudes(); track solicitud.id) {
                <tr>
                  <td data-etiqueta="Referencia">
                    <div class="referencia-contenido">
                      <a class="referencia-enlace" [routerLink]="['/solicitudes', solicitud.id]" [attr.aria-label]="'Abrir detalle de la solicitud ' + solicitud.codigoReferencia">
                        <span>{{ solicitud.codigoReferencia }}</span><span class="referencia-accion">Ver detalle <b aria-hidden="true">→</b></span>
                      </a>
                      <small>{{ etiquetaTipo(solicitud.tipoReferencia) }}</small>
                    </div>
                  </td>
                  <td data-etiqueta="Solicitante">{{ solicitud.nombreSolicitante }}</td>
                  <td data-etiqueta="Compra">{{ solicitud.fechaCompra | date:'dd/MM/yyyy' }}</td>
                  <td data-etiqueta="Comprado" class="numero">{{ solicitud.cantidadTotalComprada | number:'1.0-2' }}</td>
                  <td data-etiqueta="Entregado" class="numero">{{ solicitud.cantidadTotalEntregada | number:'1.0-2' }}</td>
                  <td data-etiqueta="Avance"><div class="avance"><span>{{ solicitud.porcentajeEntregado | number:'1.0-0' }}%</span><div class="barra-progreso"><i [style.width.%]="solicitud.porcentajeEntregado"></i></div></div></td>
                  <td data-etiqueta="Estado"><span [class]="'insignia insignia--' + solicitud.estadoCumplimiento">{{ etiquetaEstado(solicitud.estadoCumplimiento) }}</span></td>
                </tr>
              }
            </tbody>
          </table>
        </div>
      }
    </section>
  `,
  styleUrl: './solicitudes.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SolicitudesComponent implements OnInit {
  private readonly api = inject(ApiService);
  private readonly fb = inject(FormBuilder);
  private readonly destruccion = inject(DestroyRef);
  private readonly porPagina = 25;
  private peticion?: Subscription;
  readonly solicitudes = signal<SolicitudFila[]>([]);
  readonly solicitantes = signal<Pick<Solicitante, 'id' | 'nombre'>[] | null>(null);
  readonly cargando = signal(true);
  readonly error = signal('');
  readonly cargandoSolicitantes = signal(false);
  readonly errorSolicitantes = signal(false);
  readonly pagina = signal(1);
  readonly total = signal(0);
  readonly paginas = computed(() => this.cantidadPaginas(this.total()));
  readonly desde = computed(() => (this.pagina() - 1) * this.porPagina + 1);
  readonly hasta = computed(() => this.desde() + this.solicitudes().length - 1);
  readonly filtros = this.fb.nonNullable.group({ buscar: '', estado: '', solicitanteId: '', anio: new Date().getFullYear() });

  ngOnInit(): void {
    this.filtros.valueChanges.pipe(
      tap(() => {
        this.peticion?.unsubscribe();
        this.pagina.set(1);
        this.cargando.set(true);
        this.error.set('');
      }),
      debounceTime(250),
      takeUntilDestroyed(this.destruccion),
    ).subscribe(() => this.cargar());
    this.cargar();
  }

  cargar(pagina = this.pagina()): void {
    this.peticion?.unsubscribe();
    this.pagina.set(pagina);
    this.cargando.set(true);
    this.error.set('');
    const f = this.filtros.getRawValue();
    this.peticion = this.api.solicitudesPaginadas(pagina, this.porPagina, {
      busqueda: f.buscar.trim(), estado: f.estado, solicitanteId: f.solicitanteId, anio: f.anio,
    }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        const ultima = this.cantidadPaginas(datos.total);
        if (pagina > ultima) {
          this.cargar(ultima);
          return;
        }
        this.pagina.set(datos.pagina);
        this.solicitudes.set(datos.items);
        this.total.set(datos.total);
        this.cargando.set(false);
      },
      error: (error) => {
        this.solicitudes.set([]);
        this.error.set(mensajeError(error, 'No pudimos cargar las solicitudes.'));
        this.cargando.set(false);
      },
    });
  }

  cambiarPagina(desplazamiento: -1 | 1): void {
    const pagina = this.pagina() + desplazamiento;
    if (!this.cargando() && pagina >= 1 && pagina <= this.paginas()) this.cargar(pagina);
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

  private cantidadPaginas(total: number): number {
    return Math.max(1, Math.ceil(total / this.porPagina));
  }
  limpiar(): void { this.filtros.reset({ buscar: '', estado: '', solicitanteId: '', anio: new Date().getFullYear() }); }
  etiquetaEstado(estado: string): string { return ({ sin_entrega: 'Sin entrega', parcial: 'Parcial', completa: 'Completa', sobreentrega: 'Sobreentrega', anulada: 'Anulada' } as Record<string,string>)[estado] ?? estado; }
  etiquetaTipo(tipo: string): string { return tipo === 'centro_costo' ? 'Centro de costo' : 'CIM'; }
}
