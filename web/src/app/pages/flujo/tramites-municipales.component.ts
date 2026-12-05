import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { HttpClient, HttpParams } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, DestroyRef, inject, input, OnInit, output, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Subscription } from 'rxjs';
import { mensajeError } from '../../core/errores';
import { EstadoTramite, nombresEstadoTramite, TramiteMunicipal } from '../../core/tramite-municipal';
import { IconoComponent } from '../../shared/icono.component';
import { AutorizacionDisponibilidadComponent } from './autorizacion-disponibilidad.component';

type Oficina = 'mop' | 'atencion' | 'tesoreria';
const indicaciones: Record<EstadoTramite, string> = {
  pendiente_giro: 'Presenta esta autorización en Atención municipal para obtener el giro.',
  pendiente_pago: 'Presenta el giro en Caja municipal para pagar.',
  pendiente_visacion: 'Presenta el comprobante municipal y tu cédula en el MOP para autorizar el retiro.',
  autorizado: 'Acude a la planta con tu cédula y el comprobante de retiro timbrado.',
  parcial: 'Puedes retirar el material pendiente en la misma planta.',
  entregado: 'La planta completó la entrega.',
  anulado: 'Este trámite quedó anulado.',
};

@Component({
  selector: 'app-tramites-municipales',
  imports: [FormsModule, DatePipe, CurrencyPipe, DecimalPipe, RouterLink, IconoComponent, AutorizacionDisponibilidadComponent],
  templateUrl: './tramites-municipales.component.html',
  styleUrl: './tramites-municipales.component.scss',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TramitesMunicipalesComponent implements OnInit {
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private consulta?: Subscription;
  private readonly api = '/api/tramites-municipales';
  readonly oficina = input.required<Oficina>();
  readonly procesando = output<boolean>();
  readonly estados = nombresEstadoTramite;
  readonly claves = Object.keys(nombresEstadoTramite) as EstadoTramite[];
  readonly indicaciones = indicaciones;
  readonly seleccion = signal<TramiteMunicipal | null>(null);
  readonly filas = signal<TramiteMunicipal[]>([]);
  readonly total = signal(0);
  readonly cargando = signal(false);
  readonly enviando = signal(false);
  readonly error = signal('');
  readonly aviso = signal('');
  readonly mostrandoAnulacion = signal(false);
  modo: 'lista' | 'nueva' | 'detalle' = 'lista';
  filtro = '';
  buscar = '';
  pagina = 1;
  pagados = false;
  materialId = '';
  giro = '';
  comprobante = '';
  pago: number | null = null;
  fechaPago = '';
  motivo = '';

  ngOnInit(): void {
    this.ruta.queryParamMap.pipe(takeUntilDestroyed(this.destruccion)).subscribe(q => {
      if (q.get('seccion') && q.get('seccion') !== 'tramites') return;
      const estado = q.get('estado') ?? (q.get('buscar') || q.get('pagados') || q.get('materialId') ? 'todos'
        : this.oficina() === 'atencion' ? 'pendiente_giro' : this.oficina() === 'tesoreria' ? 'pendiente_pago' : 'todos');
      this.filtro = this.claves.includes(estado as EstadoTramite) ? estado : 'todos';
      this.buscar = q.get('buscar') || '';
      this.materialId = q.get('materialId') || '';
      this.pagados = q.get('pagados') === '1';
      if (this.oficina() === 'tesoreria') {
        this.filtro = this.pagados ? 'pagados' : 'pendiente_pago';
        this.materialId = '';
      }
      if (this.oficina() === 'atencion') {
        this.filtro = q.get('girados') === '1' ? 'girados' : 'pendiente_giro';
        this.materialId = '';
        this.pagados = false;
      }
      this.pagina = Math.max(1, Number(q.get('pagina')) || 1);
      this.modo = q.has('folio') ? 'detalle' : this.oficina() === 'mop' && q.get('nueva') === '1' ? 'nueva' : 'lista';
      this.mostrandoAnulacion.set(false);
      this.giro = this.comprobante = this.motivo = '';
      this.fechaPago = '';
      this.pago = null;
      this.seleccion.set(null);
      this.actualizar();
    });
  }

  actualizar(): void {
    this.consulta?.unsubscribe();
    this.error.set('');
    if (this.modo === 'nueva') { this.cargando.set(false); return; }
    this.cargando.set(true);
    if (this.modo === 'detalle') {
      const folio = this.ruta.snapshot.queryParamMap.get('folio') || '';
      this.consulta = this.http.get<TramiteMunicipal>(this.api + '/' + encodeURIComponent(folio))
        .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
          next: datos => {
            this.seleccion.set(datos);
            this.pago = datos.total;
            this.fechaPago = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Pacific/Easter' }).format(new Date());
            this.cargando.set(false);
          },
          error: err => this.fallo(err),
        });
      return;
    }
    let params = new HttpParams().set('pagina', this.pagina);
    if (this.filtro === 'girados') params = params.set('girados', '1');
    else if (this.filtro !== 'todos' && this.filtro !== 'pagados') params = params.set('estado', this.filtro);
    if (this.buscar.trim()) params = params.set('buscar', this.buscar.trim());
    if (this.pagados) params = params.set('pagados', '1');
    if (this.materialId) params = params.set('materialId', this.materialId);
    this.consulta = this.http.get<{ filas: TramiteMunicipal[]; total: number }>(this.api, {params})
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: datos => { this.filas.set(datos.filas); this.total.set(datos.total); this.cargando.set(false); },
        error: err => this.fallo(err),
      });
  }

  private fallo(err: unknown): void {
    this.cargando.set(false);
    this.error.set(mensajeError(err, 'No pudimos consultar los trámites. Vuelve a intentar.'));
  }

  navegar(cambios: Record<string, string | number | null>): void {
    if (this.enviando()) return;
    this.aviso.set('');
    void this.router.navigate([], { relativeTo: this.ruta, queryParamsHandling: 'merge', queryParams: { seccion: 'tramites', ...cambios } });
  }

  filtrar(pagina = 1): void {
    if (this.oficina() === 'atencion') {
      this.navegar({ girados: this.filtro === 'girados' ? 1 : null, estado: null, buscar: this.buscar.trim() || null, pagina, folio: null, nueva: null });
      return;
    }
    if (this.oficina() === 'tesoreria') {
      this.navegar({ pagados: this.filtro === 'pagados' ? 1 : null, estado: null, buscar: this.buscar.trim() || null, pagina, folio: null, nueva: null });
      return;
    }
    this.navegar({ estado: this.filtro, buscar: this.buscar.trim() || null, pagina, folio: null, nueva: null });
  }

  creado(tramite: TramiteMunicipal): void {
    this.navegar({ nueva: null, folio: tramite.folio });
    this.aviso.set('Autorización registrada. Puedes imprimirla para el vecino.');
  }

  accionFila(t: TramiteMunicipal): string {
    if (t.estado === 'pendiente_giro' && this.oficina() === 'atencion') return 'Registrar giro';
    if (this.oficina() === 'tesoreria') return t.comprobante ? 'Ver comprobante' : 'Registrar pago';
    if (t.estado === 'pendiente_visacion' && this.oficina() === 'mop') return 'Revisar retiro';
    return 'Ver trámite';
  }

  registrar(accion: 'giro' | 'pago' | 'anular'): void {
    const t = this.seleccion();
    if (this.enviando() || !t) return;
    if (accion === 'pago' && this.pago !== t.total) {
      this.error.set('El monto del comprobante debe coincidir con el total del giro.'); return;
    }
    const datos = accion === 'giro' ? { giro: this.giro.trim() } : accion === 'pago'
      ? { comprobante: this.comprobante.trim(), fecha: this.fechaPago, monto: this.pago } : { motivo: this.motivo.trim() };
    this.enviando.set(true);
    this.procesando.emit(true);
    this.error.set('');
    this.aviso.set('');
    this.http.post<TramiteMunicipal>(this.api + '/' + encodeURIComponent(t.folio) + '/' + accion, datos)
      .pipe(takeUntilDestroyed(this.destruccion)).subscribe({
        next: actualizado => {
          this.seleccion.set(actualizado);
          this.enviando.set(false);
          this.procesando.emit(false);
          this.mostrandoAnulacion.set(false);
          this.aviso.set(accion === 'pago' ? 'Pago registrado. El vecino puede presentar su comprobante en el MOP para autorizar el retiro.' : accion === 'giro' ? 'Giro ' + actualizado.giro + ' registrado. El vecino ya puede pagar en Tesorería municipal.' : 'Trámite anulado.');
        },
        error: err => {
          this.procesando.emit(false);
          this.enviando.set(false);
          this.error.set(mensajeError(err, 'No pudimos guardar el cambio. Consulta el trámite antes de reintentar.'));
        },
      });
  }

  imprimir(): void { window.print(); }
}
