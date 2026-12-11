import { ChangeDetectionStrategy, Component } from '@angular/core';
import { DashboardComponent } from './dashboard.component';

/**
 * Módulo Estadísticas: el dashboard del MOP solo para mirar. Sin trámites, sin carga de datos
 * y sin la configuración del televisor; sí permite verlo en modo televisor con la propia sesión.
 */
@Component({
  selector: 'app-estadisticas',
  imports: [DashboardComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <section class="estadisticas" aria-labelledby="titulo-estadisticas">
      <header class="encabezado-pagina">
        <h1 id="titulo-estadisticas">Estadísticas</h1>
      </header>
      <app-dashboard [soloVer]="true" />
    </section>
  `,
  styles: [`.estadisticas { display: grid; gap: 1rem; }`],
})
export class EstadisticasComponent {}
