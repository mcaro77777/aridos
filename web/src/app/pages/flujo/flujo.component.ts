import { formatDate } from '@angular/common';
import { HttpClient, HttpErrorResponse, HttpParams } from '@angular/common/http';
import { afterNextRender, ChangeDetectionStrategy, Component, computed, DestroyRef, effect, ElementRef, inject, Injector, signal, untracked, viewChild } from '@angular/core';
import { FormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { debounceTime, finalize, Subject, Subscription, switchMap } from 'rxjs';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { AuthService } from '../../core/auth.service';
import { mensajeError } from '../../core/errores';
import { ErrorApi } from '../../core/modelos';
import { ModuloPersonal, modulosPersonal, seccionesAnterioresMop, seccionesAnterioresTesoreria, seccionesMop, seccionesTesoreria } from '../../core/modulos';
import { patronTokenRetiro } from '../../core/retiro-qr';
import { EstadoVacioComponent } from '../../shared/estado-vacio.component';
import { IconoComponent } from '../../shared/icono.component';
import { BuscarRetiroComponent } from '../retiro-qr/buscar-retiro.component';
import { VentasMopComponent } from './ventas-mop.component';
import { FichaRetiroComponent } from '../retiro-qr/ficha-retiro.component';
import { AccesoCuentaComponent, CambioPerfiles, CuentaAcceso, OperacionCuenta } from './acceso-cuenta.component';
import { AtencionComprasComponent } from './atencion-compras.component';
import { CompraDirectaComponent, ConfiguracionPago } from './compra-directa.component';
import { CorreosCopiaComponent } from './correos-copia.component';
import { ComoVaComponent } from './como-va.component';
import { DashboardComponent } from '../dashboard/dashboard.component';
import { CotizacionPropuestaComponent, EnvioCotizacion } from './cotizacion-propuesta.component';
import { Accion, Campo, secciones, tiposCliente } from './flujo-menus';
import { InventarioChancadoraComponent } from './inventario-chancadora.component';
import { MisComprasComponent } from './mis-compras.component';
import { MopResumenComponent } from './mop-resumen.component';
import { PreciosAridosComponent } from './precios-aridos.component';
import { CatalogosComponent } from '../catalogos/catalogos.component';
import { ResumenVentasMopComponent } from './resumen-ventas-mop.component';
import { FiltroPagoTesoreria, TesoreriaPagosComponent } from './tesoreria-pagos.component';
import { VentaPresencialComponent } from './venta-presencial.component';
import { TramitesMunicipalesComponent } from './tramites-municipales.component';

type Valor = string | number | boolean | null;
type Fila = Record<string, Valor>;
type Datos = { columnas: string[]; filas: Fila[]; permiteCarga?: boolean };
type Linea = { material: number; cantidad: number; precio: number };
type RegistroSeleccionado = { id: number; folio: string; etiqueta: string };

const seccionesPortal = new Set(['comprar', 'mis-compras']);
const seccionesAnterioresCompras = new Set(['pedidos', 'cotizaciones', 'ordenes', 'pagos', 'viajes', 'historico-cliente']);
const seccionesOcultasAdministracion = new Set(['cuentas']);
const seccionesConVistaPropia = new Set(['tramites', 'comprobantes-retiro', 'precios-aridos', 'seguimiento', 'venta-presencial', 'correos-copia', 'resumen-ventas', 'como-va', 'dashboard', 'catalogos']);

const operacionesDePagoReal = new Set(['informar-pago', 'confirmar-pago', 'rechazar-pago', 'conciliar-flow']);
const revisionPagoBancario = new Set(['confirmar-pago', 'rechazar-pago']);

const encabezadosTesoreria: Record<string, { titulo: string; ayuda: string }> = {
  tramites: { titulo: 'Pagos municipales', ayuda: 'Busca el giro y registra el comprobante entregado por Caja.' },
  pagos: { titulo: 'Pagos anteriores', ayuda: 'Consulta el estado, el monto y el comprobante de las compras directas.' },
  abonos: { titulo: 'Conciliación', ayuda: 'Compara los pagos de Flow con los depósitos de la cuenta recaudadora.' },
  rendiciones: { titulo: 'Rendiciones', ayuda: 'Agrupa los abonos conciliados de un período y emite la rendición para el MOP.' },
  inventario: { titulo: 'Disponibilidad', ayuda: 'Consulta cuánto material hay disponible en cada planta.' },
};

const encabezadosMop: Record<string, { titulo: string; ayuda: string }> = {
  tramites: { titulo: 'Trámites', ayuda: 'Emite el memo con «Nueva solicitud» y sigue cada trámite hasta que el cliente retira en la planta.' },
  'comprobantes-retiro': { titulo: 'Ventas directas', ayuda: 'Consulta las compras registradas y sus retiros.' },
  'venta-presencial': { titulo: 'Venta presencial', ayuda: 'Ingresa los datos del cliente, el material y el medio de pago.' },
  panel: { titulo: 'Resumen', ayuda: 'Revisa las compras, la recaudación y las entregas por período.' },
  inventario: { titulo: 'Stock', ayuda: 'Consulta y actualiza las existencias de áridos por planta.' },
  rendiciones: { titulo: 'Rendiciones', ayuda: 'Revisa los cierres enviados por Tesorería y registra tu respuesta.' },
  abonos: { titulo: 'Depósitos conciliados', ayuda: 'Consulta el detalle de los depósitos registrados por Tesorería.' },
  viajes: { titulo: 'Despachos', ayuda: 'Consulta las cargas programadas y las entregas realizadas en cada planta.' },
};

const etiquetasAuditoria: Record<string, Record<string, string>> = {
  entidad: {
    chofer: 'Chofer', cliente: 'Cliente', correo_compra: 'Correo de compra',
    entrega: 'Entrega', flujo: 'Operación', material: 'Material',
    pago: 'Pago', retiro_qr: 'Retiro con QR', solicitante: 'Solicitante', solicitud: 'Solicitud', usuario: 'Usuario',
    vehiculo: 'Vehículo', venta_presencial: 'Venta presencial',
  },
  origen: { usuario: 'Cuenta de usuario', sistema: 'Sistema', flow: 'Flow' },
  accion: {
    aceptar: 'Aceptar cotización', 'actualizar-correos-copia': 'Actualizar correos en copia',
    actualizar_perfiles: 'Actualizar perfiles', anular: 'Anular registro',
    autorizar: 'Autorizar retiro', cambiar_clave: 'Cambiar contraseña', cliente: 'Registrar cliente',
    confirmar: 'Confirmar pago', 'confirmar-pago': 'Confirmar abono bancario', 'conciliar-flow': 'Conciliar liquidación Flow',
    coordinar: 'Programar viaje', cotizar: 'Emitir cotización', cuenta: 'Registrar cuenta recaudadora',
    despachar: 'Registrar carga efectiva', emitir_comprobante: 'Emitir comprobante de retiro',
    entregar: 'Registrar entrega con QR', entregar_contingencia: 'Registrar entrega de contingencia',
    'habilitar-portal': 'Habilitar acceso al portal', 'informar-pago': 'Informar pago bancario',
    'informar-transferencia': 'Informar transferencia de venta presencial', orden: 'Emitir orden de pago',
    pedido: 'Registrar solicitud', planta: 'Registrar planta', 'precio-actualizado': 'Cambiar precio',
    'rechazar-pago': 'Rechazar comprobante de pago', rechazar: 'Rechazar cotización',
    registro_directo: 'Registrar cuenta de cliente', registro_publico: 'Confirmar registro de cliente',
    'registrar-venta-presencial': 'Registrar venta presencial', rendir: 'Emitir rendición',
    'revertir-despacho': 'Corregir despacho y reintegrar stock', 'revisar-rendicion': 'Revisar rendición', rol: 'Agregar perfil',
    'simular-tarjeta': 'Simular pago con tarjeta', stock: 'Registrar movimiento de stock', usuario: 'Crear cuenta de usuario',
    'vincular-historial': 'Vincular historial de cliente',
  },
};

import { FormatoDirective } from '../../shared/formato.directive';
@Component({
  selector: 'app-flujo',
  imports: [FormatoDirective, FormsModule, RouterLink, EstadoVacioComponent, IconoComponent, AccesoCuentaComponent, AtencionComprasComponent, TesoreriaPagosComponent,
    CompraDirectaComponent, CotizacionPropuestaComponent, InventarioChancadoraComponent, BuscarRetiroComponent,
    FichaRetiroComponent, PreciosAridosComponent, MisComprasComponent, MopResumenComponent, VentaPresencialComponent, VentasMopComponent, CorreosCopiaComponent, ComoVaComponent, DashboardComponent, CatalogosComponent,
    ResumenVentasMopComponent, TramitesMunicipalesComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (actual(); as pantalla) {
      <header class="encabezado-pagina cabecera-flujo" [class.cabecera-flujo--portal]="enPortal"
        [class.cabecera-flujo--compacta]="enMop || enChancadora" [class.cabecera-flujo--detalle]="detalleDeVenta()">
        <div>
          <h1 #tituloPantalla tabindex="-1">{{ detalleDeVenta() ? 'Detalle de la venta' : pantalla.titulo }}</h1>
          @if (!detalleDeVenta()) { <p>{{ pantalla.ayuda }}</p> }
        </div>
        @if (vistaVentas()) {
          <div class="acciones acciones-pagina">
            @if (listaVentas() && compraDirectaHabilitada()) {
              <button type="button" class="boton" (click)="abrirVentaPresencial()"><app-icono nombre="mas" /> Venta presencial</button>
            } @else if (listaVentas()) {
              <button type="button" class="boton boton--secundario" (click)="abrir('tramites')"><app-icono nombre="volver" /> Volver a trámites</button>
            } @else {
              <button type="button" class="boton boton--secundario" (click)="volverVentas()" [disabled]="guardando()">
                <app-icono nombre="volver" /> Volver a ventas
              </button>
            }
          </div>
        } @else if (accionesVisibles().length) {
          <div class="acciones acciones-pagina">
            @for (accion of accionesVisibles(); track accion.clave; let primera = $first) {
              <button class="boton" [class.boton--secundario]="!primera" type="button"
                (click)="preparar(accion)" [disabled]="guardando()">
                @if (accion.clave === 'pedido') { <app-icono nombre="mas" /> }
                {{ accion.titulo }}
              </button>
            }
          </div>
        }
      </header>
      <nav class="secciones" [hidden]="detalleDeVenta() || ((enTesoreria || enAtencion) && seccion() === 'tramites')" [class.secciones--portal]="enPortal" [class.secciones--operacion]="enMop || enChancadora" [class.secciones--visibles]="enAtencion || enTesoreria || enMop || enChancadora"
        [attr.aria-label]="enPortal ? 'Opciones de tu portal' : modulo ? 'Opciones de ' + modulo.nombre : 'Secciones del módulo'">
        <div class="secciones__opciones">
          @for (item of disponibles(); track item.clave) {
            <button type="button" class="seccion" [class.activa]="seccionNavegacion() === item.clave"
              [attr.aria-current]="seccionNavegacion() === item.clave ? 'page' : null" [disabled]="guardando()" (click)="abrir(item.clave)">
              @if (enMop || enChancadora) { <app-icono [nombre]="iconosSeccion[item.clave]" /> }
              {{ item.titulo }}
            </button>
          }
        </div>
        @if (!enPortal && !enAtencion && !enTesoreria && !enMop && !enChancadora) {
          <label class="campo secciones__selector">
            <span class="campo__etiqueta">Sección</span>
            <select [ngModel]="seccion()" (ngModelChange)="abrir($event)" [disabled]="guardando()">
              @for (item of disponibles(); track item.clave) { <option [value]="item.clave">{{ item.titulo }}</option> }
            </select>
          </label>
        }
      </nav>
      @if (pantalla.clave === 'usuarios' && otrosModulosAdministrativos().length) {
        <details class="tarjeta otros-modulos">
          <summary>Acceso a otros módulos</summary>
          <nav class="acciones otros-modulos__enlaces" aria-label="Acceso administrativo a otros módulos">
            @for (area of otrosModulosAdministrativos(); track area.ruta) {
              <a class="boton boton--secundario" [routerLink]="['/', area.ruta]">{{ area.nombre }}</a>
            }
          </nav>
        </details>
      }
      @if (!usaInventario() && error() && !edicionCuenta() && accionActual()?.clave !== 'cotizar' && (!errorCarga() || accionActual())) { <p class="alerta alerta--error" role="alert">{{ error() }}</p> }
      @if (accionActual()?.clave === 'usuario' && cuentaExistente(); as existente) {
        <div class="alerta alerta--info">
          <p role="status">Ese correo ya tiene una cuenta. Puedes agregarle perfiles desde su ficha.</p>
          <button class="boton boton--secundario" type="button" (click)="mostrarCuentaExistente(existente)">Editar perfiles de esa cuenta</button>
        </div>
      }
      @if (aviso()) { <p class="alerta alerta--exito" #mensajeExito tabindex="-1" role="status">{{ aviso() }}</p> }
      @if (edicionCuenta(); as edicion) {
        <app-acceso-cuenta [cuenta]="edicion.cuenta" [operacion]="edicion.operacion" [cuentaPropia]="cuentaPropia()"
          [guardando]="guardando()" [errorEnvio]="error()" (enviarPerfiles)="guardarAccesoCuenta($event)"
          (enviarClave)="guardarAccesoCuenta({ clave: $event })" (cancelar)="cerrarEditorCuenta()" />
      }
      @if (accionActual()?.clave === 'cotizar') {
        <app-cotizacion-propuesta [pedidoInicial]="pedidoCotizar()" [guardando]="guardando()" [errorEnvio]="error()"
          (enviar)="enviarCotizacion($event)" (cancelar)="accionActual.set(null)" (preparado)="error.set('')" />
      }
      @if (accionActual()?.clave !== 'cotizar' ? accionActual() : null; as accion) {
        <form class="tarjeta formulario-flujo" (ngSubmit)="guardar()" aria-labelledby="titulo-operacion">
          <h2 id="titulo-operacion" #tituloOperacion tabindex="-1">{{ accion.titulo }}</h2>
          @if (accion.clave === 'revisar-rendicion') {
            <p>Marca la rendición como revisada si está conforme. Si hay algo que corregir, elige Observada y explica el motivo.</p>
          }
          @if (clienteGestion; as ficha) {
            @if (accion.clave !== 'editar-cliente') { <p>{{ ficha['nombre'] }}</p> }
            @if (accion.clave === 'vincular-historial') {
              <label class="verificacion">
                <input type="checkbox" name="identidadVerificada" [(ngModel)]="identidadVerificada">
                Verifiqué la identidad de la persona y que esta ficha le corresponde.
              </label>
            }
          }
          @if (accion.clave === 'pedido' && !esVentanilla()) {
            @if (opciones()['clientes']?.length === 0) {
              <p class="alerta alerta--error" role="alert">No encontramos la ficha de tu cuenta. Pide ayuda a Atención municipal.</p>
            }
          }
          <div class="rejilla-formulario">
            @for (campo of accion.campos; track campo[0]) {
              @if (campo[0] === 'id' ? registroSeleccionado() : null; as registro) {
                <div class="campo"><span class="campo__etiqueta">{{ registro.etiqueta }}</span><strong>{{ registro.folio }}</strong></div>
              } @else if (campoVisible(campo, accion)) {
              @if (campo[2] === 'clientes' && esVentanilla() && !altaCliente()) {
                <label class="campo">
                  <span class="campo__etiqueta">Buscar cliente existente</span>
                  <input name="busquedaCliente" placeholder="Escribe un nombre" [ngModel]="busquedaCliente" (ngModelChange)="buscarClientePedido($event)">
                </label>
              }
              <label class="campo">
                @let motivoObligatorio = accion.clave === 'revisar-rendicion' && campo[0] === 'nota' && valores['tipo'] === 'observada';
                <span class="campo__etiqueta">{{ motivoObligatorio ? 'Motivo de la observación (obligatorio)' : campo[1] }}</span>
                @if (campo[2].startsWith('multi:')) {
                  <select multiple [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]">
                    @for (opcion of opcionesCampo(campo, accion); track opcion.id) {
                      <option [ngValue]="opcion.id">{{ opcion.nombre }}</option>
                    }
                  </select>
                } @else if (esOpcion(campo[2])) {
                  <select [name]="campo[0]" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3]">
                    <option [ngValue]="null">Selecciona</option>
                    @for (opcion of opcionesCampo(campo, accion); track opcion.id) {
                      <option [ngValue]="opcion.id">{{ opcion.nombre }}</option>
                    }
                  </select>
                } @else if (campo[2] === 'boolean') {
                  <input type="checkbox" [name]="campo[0]" [(ngModel)]="valores[campo[0]]">
                } @else {
                  <input [type]="campo[2]" [name]="campo[0]" [appFormato]="campo[2] === 'number' ? 'entero' : campo[0] === 'rut' ? 'rut' : null" [attr.inputmode]="campo[2] === 'number' ? 'numeric' : null" [(ngModel)]="valores[campo[0]]" [required]="!!campo[3] || motivoObligatorio" [attr.min]="campo[2] === 'number' ? 0 : null"
                    [attr.minlength]="campo[2] === 'password' ? 12 : null" [attr.autocomplete]="campo[2] === 'password' ? 'new-password' : null"
                    [attr.maxlength]="campo[0] === 'nombre' && (accion.clave === 'cliente' || accion.clave === 'editar-cliente') ? 150 : null">
                }
              </label>
              }
            }
          </div>
          @if (accion.clave === 'pedido' && esVentanilla()) {
            @if (altaCliente()) {
              <fieldset class="alta-cliente">
                <legend>Registrar cliente</legend>
                <div class="rejilla-formulario">
                  <label class="campo"><span class="campo__etiqueta">Nombre o razón social</span>
                    <input name="clienteNuevoNombre" [(ngModel)]="clienteNuevoNombre" maxlength="150" required>
                  </label>
                  <label class="campo"><span class="campo__etiqueta">Tipo de cliente</span>
                    <select name="clienteNuevoTipo" [(ngModel)]="clienteNuevoTipo">
                      @for (tipo of tiposCliente; track tipo) {
                        <option [value]="tipo">{{ etiqueta(tipo) }}</option>
                      }
                    </select>
                  </label>
                </div>
                <button class="boton boton--texto" type="button" (click)="altaCliente.set(false)" [disabled]="guardando()">Elegir cliente existente</button>
              </fieldset>
            } @else {
              <button class="boton boton--texto" type="button" (click)="altaCliente.set(true)" [disabled]="guardando()">Registrar cliente nuevo</button>
            }
          }
          @if (accion.lineas; as modo) {
            <h3>{{ modo === 'comision' ? 'Pagos de la liquidación' : 'Materiales' }}</h3>
            @for (linea of lineas; track $index; let i = $index) {
              <div class="linea-flujo">
                <label class="campo"><span class="campo__etiqueta">{{ modo === 'comision' ? 'Pago confirmado' : 'Material' }}</span>
                  <select [name]="'material'+i" [(ngModel)]="linea.material" required>
                    <option [ngValue]="0">Selecciona</option>
                    @for (item of opcionesLinea(modo); track item.id) {
                      <option [ngValue]="item.id">{{ item.nombre }}</option>
                    }
                  </select>
                </label>
                @if (modo !== 'comision') {
                  <label class="campo"><span class="campo__etiqueta">Cantidad en m³</span>
                    <input type="number" inputmode="decimal" appFormato="decimal" min="0.001" step="0.001" [name]="'cantidad'+i" [(ngModel)]="linea.cantidad" required>
                  </label>
                }
                @if (modo === 'comision') {
                  <label class="campo"><span class="campo__etiqueta">Comisión en pesos</span>
                    <input type="number" inputmode="numeric" appFormato="entero" min="0" step="1" [name]="'precio'+i" [(ngModel)]="linea.precio" required>
                  </label>
                }
                @if (lineas.length > 1) {
                  <button class="boton boton--secundario" type="button" (click)="lineas.splice(i,1)">Quitar</button>
                }
              </div>
            }
            <button class="boton boton--texto" type="button" (click)="agregarLinea()">{{ modo === 'comision' ? 'Agregar otro pago' : 'Agregar otro material' }}</button>
          }
          <div class="acciones barra">
            <button class="boton" type="submit" [disabled]="!puedeGuardar(accion)">{{ guardando() ? 'Guardando…' : textoGuardar(accion) }}</button>
            <button class="boton boton--secundario" type="button" (click)="cancelarOperacion()" [disabled]="guardando()">Cancelar</button>
          </div>
        </form>
      }
      @if (pantalla.clave === 'tramites') {
        <app-tramites-municipales [oficina]="enMop ? 'mop' : enAtencion ? 'atencion' : 'tesoreria'"
          (procesando)="guardando.set($event)" />
      } @else if (pantalla.clave === 'seguimiento') {
        <app-atencion-compras [compraDirectaHabilitada]="compraDirectaHabilitada()" />
      } @else if (usaPagosTesoreria()) {
        <app-tesoreria-pagos [filas]="datos().filas" [cargando]="cargando()" [guardando]="guardando()" [error]="errorCarga() ? error() : ''" [csv]="enlaceCsv()"
          (filtrar)="filtrarPagosTesoreria($event)" (abrirDetalle)="verDetalle($event.fila, $event.origen)" (actualizar)="cargar()" />
      } @else if (usaInventario()) {
        <app-inventario-chancadora [compacto]="enMop || enChancadora" [ambitoChancadora]="enChancadora" [tableroGestion]="enMop || modulo?.rol === 'administrador'"
          [permiteAjustes]="enMop || (!enChancadora && puedeAdministrar())" [permiteAdministrar]="!enChancadora && puedeAdministrar()" />
      } @else if (pantalla.clave === 'resumen-ventas') {
        @if (enMop) { <div class="acciones-tablero"><button type="button" class="boton boton--secundario" (click)="abrir('dashboard')"><app-icono nombre="volver" /> Volver al dashboard</button></div> }
        <app-resumen-ventas-mop />
      } @else if (vistaVentas()) {
        <div class="listado-ventas-mop" [hidden]="!listaVentas()">
          @defer (when listaVentas()) {
            <app-ventas-mop #grillaVentas [visible]="listaVentas()" (abrirVenta)="abrirVentaPresencial($event)" (abrirRetiro)="abrirRetiroVenta($event)" />
          } @loading (after 180ms) {
            <p class="tarjeta cargando" role="status">Cargando ventas…</p>
          }
        </div>
        @if (pantalla.clave === 'venta-presencial') {
          <app-venta-presencial [folio]="folioDevuelto()" (procesando)="guardando.set($event)" />
        } @else if (retiroEnVentas(); as token) {
          <app-ficha-retiro [tokenVenta]="token" (emitiendo)="guardando.set($event)" />
        }
      } @else if (enChancadora && pantalla.clave === 'comprobantes-retiro') {
        <app-buscar-retiro />
      } @else if (pantalla.clave === 'correos-copia') {
        <app-correos-copia />
      } @else if (pantalla.clave === 'como-va') {
        <app-como-va />
      } @else if (pantalla.clave === 'dashboard') {
        <app-dashboard [administrar]="puedeAdministrar()" [conResumen]="enMop" (verResumen)="abrir('resumen-ventas')" />
      } @else if (pantalla.clave === 'precios-aridos') {
        <app-precios-aridos />
      } @else if (pantalla.clave === 'catalogos') {
        <app-catalogos [enModulo]="true" />
      } @else if (pantalla.clave === 'comprar') {
        @if (errorConfiguracionPago()) {
          <div class="alerta alerta--error" role="alert">No pudimos consultar el pago en línea.
            <button class="boton boton--secundario" type="button" (click)="consultarConfiguracionPago()">Reintentar</button>
          </div>
        }
        <app-compra-directa [config]="configuracionPago()" (procesando)="guardando.set($event)" />
      } @else if (pantalla.clave === 'mis-compras') {
        <app-mis-compras [folio]="folioDevuelto()" [compraDirectaHabilitada]="compraDirectaHabilitada()" />
      } @else {
      <div class="tarjeta herramientas-flujo">
        <div class="herramientas-flujo__fila">
          @if (pantalla.clave === 'clientes') {
            <label class="busqueda-flujo">
              <app-icono nombre="buscar" />
              <span class="solo-lector">Buscar cliente</span>
              <input type="search" placeholder="Buscar cliente por nombre" [ngModel]="filtroClientes" (ngModelChange)="buscarClientes($event)">
            </label>
            @if (puede(['mop']) || puede([])) {
              <label class="filtro-verificacion"><input type="checkbox" [ngModel]="mostrarInactivos" (ngModelChange)="cambiarFiltroInactivos($event)"> Mostrar inactivos</label>
            }
          }
          @if (filtraPendientes(pantalla.clave)) {
            <label class="filtro-verificacion"><input type="checkbox" [ngModel]="soloPendientes" (ngModelChange)="cambiarFiltroPendientes($event)"> Solo pendientes</label>
          }
          @if (!usaPanelMop() && !cargando() && datos().filas.length) {
            <span class="total-registros"><strong>{{ datos().filas.length }}</strong> {{ datos().filas.length === 1 ? 'resultado' : 'resultados' }}</span>
          }
          <div class="acciones herramientas-flujo__acciones">
            @if (enMop && pantalla.clave === 'panel') {
              <button class="boton boton--secundario" type="button" (click)="abrir('viajes')">Ver despachos</button>
            }
            @if (enMop && pantalla.clave === 'rendiciones') {
              <button class="boton boton--secundario" type="button" (click)="abrir('abonos')" [disabled]="guardando()">Ver depósitos conciliados</button>
            }
            @if (conPeriodo(pantalla.clave)) {
              <button class="boton boton--secundario" type="button" [attr.aria-expanded]="mostrarFechas" aria-controls="fechas-flujo"
                [class.filtro-activo]="periodoAplicado.desde || periodoAplicado.hasta" (click)="mostrarFechas = !mostrarFechas">
                <app-icono nombre="calendario" /> {{ periodoAplicado.desde || periodoAplicado.hasta ? 'Fechas filtradas' : 'Filtrar por fecha' }}
              </button>
            }
            <button class="boton boton--secundario" type="button" (click)="cargar()" [disabled]="cargando() || guardando()">Actualizar</button>
            @if (pantalla.clave !== 'panel' && pantalla.clave !== 'clientes' && !cargando() && datos().filas.length) {
              <a class="boton boton--secundario" [href]="enlaceCsv()">Exportar CSV</a>
            }
          </div>
        </div>
        @if (conPeriodo(pantalla.clave)) {
          <form id="fechas-flujo" class="fechas-flujo" [hidden]="!mostrarFechas" (ngSubmit)="aplicarFechas()">
            <label class="campo"><span class="campo__etiqueta">Desde</span><input name="desde" type="date" [(ngModel)]="desde"></label>
            <label class="campo"><span class="campo__etiqueta">Hasta</span><input name="hasta" type="date" [(ngModel)]="hasta"></label>
            <div class="acciones">
              <button class="boton" type="submit" [disabled]="fechaInvalida()">Aplicar fechas</button>
              @if (desde || hasta || periodoAplicado.desde || periodoAplicado.hasta) {
                <button class="boton boton--texto" type="button" (click)="limpiarFechas()">Quitar fechas</button>
              }
            </div>
            @if (fechaInvalida()) { <p class="error-campo" role="alert">La fecha final debe ser igual o posterior a la inicial.</p> }
          </form>
        }
      </div>
      @if (usaPanelMop()) {
        <app-mop-resumen [filas]="datos().filas" [cargando]="cargando()" [error]="errorCarga() ? error() : ''" />
      } @else {
      @let revisar = accionRevisarRendicion();
      <section class="tarjeta listado-flujo" [attr.aria-label]="pantalla.titulo" [attr.aria-busy]="cargando()">
        @if (cargando()) { <div class="cargando" role="status">Cargando registros…</div> }
        @else if (!datos().filas.length) {
          @if (estadoVacio(pantalla.clave); as vacio) {
            <app-estado-vacio [titulo]="vacio.titulo" [detalle]="vacio.detalle" [icono]="vacio.icono" />
          }
        }
        @else {
          <div class="tabla-contenedor">
            <table class="tabla tabla-flujo" [class.tabla-cuentas]="pantalla.clave === 'usuarios'" role="table">
              <thead role="rowgroup"><tr role="row">@for (col of columnasVisibles(); track col) { <th scope="col" role="columnheader" [class.numero]="esNumero(col)">{{ etiqueta(col) }}</th> }
                @if (tieneDetalle(pantalla.clave)) { <th scope="col" role="columnheader">Detalle</th> }
                @if (revisar || ((pantalla.clave === 'clientes' || pantalla.clave === 'usuarios') && puede([]))) { <th scope="col" role="columnheader">Acciones</th> }
              </tr></thead>
              <tbody role="rowgroup">
                @for (fila of datos().filas; track $index) {
                  <tr role="row">
                    @for (col of columnasVisibles(); track col) {
                      <td role="cell" [attr.data-etiqueta]="etiqueta(col)" [class.numero]="esNumero(col)">
                        @if (pantalla.clave === 'usuarios' && col === 'perfiles') {
                          <div class="perfiles-asignados">
                            @for (perfil of perfilesAsignados(fila[col]); track perfil) {
                              <span class="insignia insignia-flujo" data-tono="primario">{{ perfil }}</span>
                            } @empty { <span class="insignia">Sin perfil</span> }
                          </div>
                        } @else if (esEstado(col) && fila[col] != null) {
                          <span class="insignia insignia-flujo" [attr.data-tono]="tonoEstado(fila[col], col)">{{ mostrar(fila[col],col) }}</span>
                        } @else {
                          <span>{{ mostrar(fila[col],col) }}</span>
                        }
                      </td>
                    }
                    @if (revisar) {
                      <td role="cell" class="celda-acciones">
                        @if (fila['estado'] === 'emitida' || fila['estado'] === 'observada') {
                          <button class="boton boton--secundario" type="button" [disabled]="guardando()"
                            [attr.aria-label]="'Revisar rendición ' + fila['folio']"
                            (click)="preparar(revisar, null, { id: idSolicitud(fila), folio: mostrar(fila['folio'], 'folio'), etiqueta: 'Rendición seleccionada' })">
                            Revisar rendición
                          </button>
                        }
                      </td>
                    }
                    @if (tieneDetalle(pantalla.clave)) {
                      <td role="cell" class="celda-acciones">
                        <div class="acciones">
                          @if (accionCotizar(); as cotizar) {
                            @if (fila['estado'] === 'recibido' || fila['estado'] === 'en_revision') {
                              <button class="boton boton--texto" type="button" (click)="preparar(cotizar, idSolicitud(fila))" [disabled]="guardando()">Preparar cotización</button>
                            }
                          }
                          <button class="boton boton--texto" type="button" (click)="verDetalle(fila, $event.currentTarget)">Ver detalle</button>
                        </div>
                      </td>
                    }
                    @if (pantalla.clave === 'clientes' && puede([])) {
                      <td role="cell" class="celda-acciones">
                        <div class="acciones acciones-cliente">
                          <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('editar-cliente', fila)">Editar</button>
                          @if (fila['activo'] && !fila['acceso_portal']) {
                            <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('habilitar-portal', fila)">Habilitar portal</button>
                            <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="gestionarCliente('vincular-historial', fila)">Vincular historial</button>
                          }
                          <button class="boton boton--texto" type="button" [disabled]="guardando()" (click)="cambiarEstadoCliente(fila)">{{ fila['activo'] ? 'Desactivar' : 'Activar' }}</button>
                        </div>
                      </td>
                    }
                    @if (pantalla.clave === 'usuarios' && puede([])) {
                      <td role="cell" class="celda-acciones">
                        <div class="acciones acciones-cuenta">
                          <button class="boton boton--secundario boton-cuenta" type="button" [disabled]="guardando()"
                            [attr.aria-label]="'Editar perfiles de ' + fila['nombre']"
                            [attr.aria-expanded]="edicionCuenta()?.cuenta.id === fila['id'] && edicionCuenta()?.operacion === 'perfiles'"
                            [attr.aria-controls]="edicionCuenta()?.cuenta.id === fila['id'] && edicionCuenta()?.operacion === 'perfiles' ? 'editor-acceso-cuenta' : null"
                            (click)="abrirEditorCuenta(fila, 'perfiles', $event.currentTarget)">
                            <app-icono nombre="editar" /> Editar perfiles
                          </button>
                          <button class="boton boton--secundario boton-cuenta" type="button" [disabled]="guardando()"
                            [attr.aria-label]="'Cambiar contraseña de ' + fila['nombre']"
                            [attr.aria-expanded]="edicionCuenta()?.cuenta.id === fila['id'] && edicionCuenta()?.operacion === 'clave'"
                            [attr.aria-controls]="edicionCuenta()?.cuenta.id === fila['id'] && edicionCuenta()?.operacion === 'clave' ? 'editor-acceso-cuenta' : null"
                            (click)="abrirEditorCuenta(fila, 'clave', $event.currentTarget)">Cambiar contraseña</button>
                        </div>
                      </td>
                    }
                  </tr>
                }
              </tbody>
            </table>
          </div>
        }
      </section>
      }
      }
      @if (detalle(); as ficha) {
        <section class="tarjeta ficha-flujo" aria-labelledby="titulo-detalle-flujo">
          <div class="tarjeta__cabecera"><h2 id="titulo-detalle-flujo" #tituloDetalle tabindex="-1">{{ ficha.titulo }}</h2><div class="acciones">
            @if (seccion() === 'cotizaciones' || seccion() === 'ordenes') {
              <button class="boton boton--secundario" type="button" (click)="imprimir()">Imprimir o guardar PDF</button>
            }
            @if (ficha.memo && puede(['atencion_municipal','tesoreria','mop'])) {
              <button class="boton boton--secundario" type="button" (click)="imprimirMemo(ficha.memo)">Imprimir memo</button>
            }
            <button class="boton boton--texto" type="button" (click)="cerrarDetalle()">Cerrar detalle</button>
          </div></div>
          <div class="tarjeta__contenido">
            @if (ficha.cliente) { <p>{{ ficha.cliente }}</p> }
            @if (ficha.monto) { <p><strong>Monto total {{ mostrar(ficha.monto,'monto_clp') }}</strong></p> }
            @if (ficha.instrucciones) { <p class="instrucciones">{{ ficha.instrucciones }}</p> }
            @if (seccion() === 'pagos') {
              @if (usaPagosTesoreria()) {
                <p>{{ mostrar(ficha.canalPago, 'canal') }} · {{ mostrar(ficha.estadoPago, 'estado') }}</p>
                @if (ficha.fechaPago) {
                  <p>{{ ficha.pagoPendiente ? 'Fecha informada' : 'Fecha de pago' }} <strong>{{ mostrar(ficha.fechaPago, 'pagado_en') }}</strong></p>
                }
                @if (ficha.referenciaBanco) {
                  <p>{{ ficha.pagoPendiente ? 'Referencia informada' : 'Referencia u observación' }} <strong>{{ ficha.referenciaBanco }}</strong></p>
                }
                @if (ficha.comprobantePago) {
                  <a class="boton boton--secundario" [href]="'/api/tesoreria/pagos/' + ficha.id + '/comprobante'">Descargar comprobante de pago</a>
                }
              }
              @if (ficha.datos.filas.length) {
                <ul>
                  @for (archivo of ficha.datos.filas; track archivo['id']) {
                    <li><a [href]="apiFlujo + 'archivo/' + archivo['id']">{{ archivo['nombre_archivo'] }}</a></li>
                  }
                </ul>
              }
              @if (ficha.datos.permiteCarga && ficha.pagoPendiente && puede(['cliente', 'tesoreria'])) {
                <label class="campo">Adjuntar comprobante en PDF, PNG o JPG
                  <input type="file" accept=".pdf,.png,.jpg,.jpeg" (change)="adjuntar(ficha.id, $event)" [disabled]="guardando()">
                </label>
              }
              @if (accionesDelPago().length) {
                <p>Compara el monto y la fecha del comprobante con la cartola bancaria.</p>
                <div class="acciones barra">
                  @for (accion of accionesDelPago(); track accion.clave; let primera = $first) {
                    <button type="button" class="boton" [class.boton--secundario]="!primera" [disabled]="guardando()"
                      (click)="preparar(accion, null, { id: ficha.id, folio: ficha.titulo, etiqueta: 'Pago seleccionado' })">{{ accion.titulo }}</button>
                  }
                </div>
              }
            } @else {
            <div class="tabla-contenedor"><table class="tabla">
              <thead><tr>@for (col of ficha.datos.columnas; track col) { <th scope="col">{{ etiqueta(col) }}</th> }</tr></thead>
              <tbody>@for (fila of ficha.datos.filas; track $index) {
                <tr>@for (col of ficha.datos.columnas; track col) { <td>{{ mostrar(fila[col],col) }}</td> }</tr>
              }</tbody>
            </table></div>
            }
          </div>
        </section>
      }
    }
  `,
  styleUrl: './flujo.component.scss',
})
export class FlujoComponent {
  private readonly auth = inject(AuthService);
  private readonly http = inject(HttpClient);
  private readonly ruta = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly destruccion = inject(DestroyRef);
  private readonly inyector = inject(Injector);
  private readonly tituloOperacion = viewChild<ElementRef<HTMLElement>>('tituloOperacion');
  private readonly tituloDetalle = viewChild<ElementRef<HTMLElement>>('tituloDetalle');
  private readonly formularioCotizacion = viewChild(CotizacionPropuestaComponent);
  private readonly editorCuenta = viewChild(AccesoCuentaComponent);
  private readonly mensajeExito = viewChild<ElementRef<HTMLElement>>('mensajeExito');
  private readonly parametros = toSignal(this.ruta.queryParamMap, { initialValue: this.ruta.snapshot.queryParamMap });
  private readonly filtrarClientes = new Subject<void>();
  private readonly filtrarClientePedido = new Subject<void>();
  private peticionClientes?: Subscription;
  private peticionDatos?: Subscription;
  private peticionDetalle?: Subscription;
  private origenDetalle?: HTMLElement;
  private origenEditorCuenta?: HTMLElement;
  readonly modulo = (this.ruta.snapshot.data['modulo'] ?? this.ruta.parent?.snapshot.data['modulo']) as ModuloPersonal | undefined;
  readonly enPortal = this.ruta.parent?.snapshot.data['portalCliente'] === true;
  readonly enAtencion = this.modulo?.rol === 'atencion_municipal';
  readonly enChancadora = this.modulo?.rol === 'operador_chancadora';
  readonly enTesoreria = this.modulo?.rol === 'tesoreria';
  readonly enMop = this.modulo?.rol === 'mop';
  readonly apiFlujo = this.enPortal ? '/api/portal/flujo/' : '/api/flujo/';
  readonly seccion = signal('');
  readonly configuracionPago = signal<ConfiguracionPago | null>(null);
  readonly compraDirectaHabilitada = computed(() => this.configuracionPago()?.compraDirectaHabilitada === true);
  readonly modoPruebas = computed(() => this.configuracionPago()?.modoPruebas === true);
  readonly errorConfiguracionPago = signal(false);
  readonly folioDevuelto = computed(() => this.parametros().get('folio') ?? '');
  private readonly grillaVentas = viewChild<VentasMopComponent>('grillaVentas');
  private readonly tituloPantalla = viewChild<ElementRef<HTMLElement>>('tituloPantalla');
  readonly vistaVentas = computed(() => this.enMop && ['comprobantes-retiro', 'venta-presencial'].includes(this.seccion()));
  readonly retiroEnVentas = computed(() => {
    const token = this.parametros().get('retiro') ?? '';
    return this.enMop && this.seccion() === 'comprobantes-retiro' && patronTokenRetiro.test(token) ? token : '';
  });
  readonly listaVentas = computed(() => this.seccion() === 'comprobantes-retiro' && !this.retiroEnVentas());
  readonly detalleDeVenta = computed(() => this.enMop && (!!this.retiroEnVentas() || (this.seccion() === 'venta-presencial' && !!this.folioDevuelto())));
  private readonly disponiblesEnRuta = computed(() => {
    if (this.enPortal) {
      return secciones.filter((s) => seccionesPortal.has(s.clave) && this.puede(s.roles)
        && (s.clave !== 'comprar' || this.compraDirectaHabilitada()));
    }
    const visibles = secciones.filter((s) => s.clave !== 'movimientos' && !seccionesPortal.has(s.clave));
    if (!this.modulo) return visibles.filter((s) => this.puede(s.roles));
    const { rol, seccionInicial } = this.modulo;
    if (this.enMop) {
      return [...seccionesMop, 'comprobantes-retiro', 'venta-presencial', 'viajes', 'abonos'].flatMap((clave) => {
        if (seccionesAnterioresMop.has(clave)) return [];
        const seccion = visibles.find((s) => s.clave === clave && s.roles.includes(rol));
        if (!seccion) return [];
        const encabezado = clave === 'comprobantes-retiro' && !this.compraDirectaHabilitada()
          ? { titulo: 'Ventas anteriores', ayuda: 'Consulta el pago y la entrega de una venta registrada anteriormente.' }
          : encabezadosMop[clave];
        return [{ ...seccion, ...encabezado }];
      });
    }
    const permitidas = visibles.filter((s) => s.roles.includes(rol) || (rol === 'administrador' && s.roles.length === 0))
      .filter((s) => rol !== 'administrador' || !seccionesOcultasAdministracion.has(s.clave))
      .filter((s) => !this.enChancadora || s.clave === 'comprobantes-retiro')
      .filter((s) => !this.enAtencion || s.clave === 'tramites')
      .filter((s) => !this.enTesoreria || seccionesTesoreria.has(s.clave))
      .map((s) => this.enTesoreria ? { ...s, ...encabezadosTesoreria[s.clave] }
        : this.enAtencion && s.clave === 'tramites'
        ? { ...s, titulo: 'Giros municipales', ayuda: 'Busca la autorización del MOP y registra el número del giro municipal.' }
        : this.enChancadora && s.clave === 'inventario'
        ? { ...s, titulo: 'Stock', ayuda: 'Consulta cuánto árido hay en planta, cuánto está disponible y cuánto está reservado.' }
        : rol === 'administrador' && s.clave === 'inventario'
        ? { ...s, ...encabezadosMop['inventario'] }
        : s);
    const inicial = permitidas.find((s) => s.clave === seccionInicial);
    return inicial ? [inicial, ...permitidas.filter((s) => s !== inicial)] : permitidas;
  });
  readonly actual = computed(() => this.disponiblesEnRuta().find((s) => s.clave === this.seccion()));
  readonly iconosSeccion: Record<string, string> = {
    'comprobantes-retiro': this.enChancadora ? 'camion' : 'solicitudes', tramites: 'solicitudes', inventario: 'catalogos', 'resumen-ventas': 'grafico', 'como-va': 'grafico', dashboard: 'grafico',
  };
  readonly disponibles = computed(() => {
    const todas = this.disponiblesEnRuta();
    // En el MOP, el Resumen se abre con un botón dentro del Dashboard.
    if (this.enMop) return todas.filter((s) => seccionesMop.includes(s.clave) && s.clave !== 'resumen-ventas');
    return todas;
  });
  readonly seccionNavegacion = computed(() => {
    const seccion = this.seccion();
    if (this.vistaVentas()) return 'tramites';
    if (this.enMop && seccion === 'resumen-ventas') return 'dashboard';
    if (this.enMop && seccion === 'abonos') return 'rendiciones';
    if (this.enMop && seccion === 'viajes') return 'panel';
    return seccion;
  });
  readonly usaInventario = computed(() => !this.enPortal && this.seccion() === 'inventario');
  readonly usaPanelMop = computed(() => this.enMop && this.seccion() === 'panel');
  readonly usaPagosTesoreria = computed(() => this.enTesoreria && this.seccion() === 'pagos');
  readonly puedeAdministrar = computed(() => this.auth.sesion()?.roles.includes('administrador') ?? false);
  readonly otrosModulosAdministrativos = computed(() => {
    const roles = this.auth.sesion()?.roles ?? [];
    return roles.includes('administrador') ? modulosPersonal.filter((modulo) => !roles.includes(modulo.rol)) : [];
  });
  readonly accionesVisibles = computed(() => (this.actual()?.acciones ?? []).filter((accion) =>
    this.puede(accion.roles) && !this.accionesClienteFila.includes(accion.clave)
    && (!this.enTesoreria || !this.usaPagosTesoreria() && accion.roles.includes('tesoreria'))
    && !this.enMop
    && (!this.modoPruebas() || !operacionesDePagoReal.has(accion.clave))));
  readonly accionRevisarRendicion = computed(() => this.enMop && this.seccion() === 'rendiciones'
    ? this.actual()?.acciones.find((accion) => accion.clave === 'revisar-rendicion' && this.puede(accion.roles))
    : undefined);
  readonly accionCotizar = computed(() => this.accionesVisibles().find((accion) => accion.clave === 'cotizar'));
  readonly pedidoCotizar = signal<number | null>(null);
  readonly datos = signal<Datos>({ columnas: [], filas: [] });
  readonly columnasVisibles = computed(() => this.enMop && this.seccion() === 'rendiciones'
    ? this.datos().columnas.filter((columna) => columna !== 'id')
    : this.datos().columnas);
  readonly detalle = signal<{
    id: number; titulo: string; cliente: string; instrucciones: string; monto: Valor; datos: Datos; pagoPendiente: boolean;
    comprobantePago: boolean; canalPago: Valor; estadoPago: Valor; fechaPago: Valor; referenciaBanco: Valor; memo: string;
  } | null>(null);
  readonly accionesDelPago = computed(() => this.usaPagosTesoreria() && this.detalle()?.pagoPendiente && !this.modoPruebas()
    ? (this.actual()?.acciones ?? []).filter((accion) => revisionPagoBancario.has(accion.clave) && this.puede(accion.roles))
    : []);
  readonly registroSeleccionado = signal<RegistroSeleccionado | null>(null);
  readonly accionActual = signal<Accion | null>(null);
  readonly edicionCuenta = signal<{ cuenta: CuentaAcceso; operacion: OperacionCuenta } | null>(null);
  readonly cuentaPropia = computed(() => {
    const cuenta = this.edicionCuenta()?.cuenta;
    return !!cuenta && cuenta.correo.toLowerCase() === this.auth.sesion()?.usuario.toLowerCase();
  });
  readonly cuentaExistente = signal<CuentaAcceso | null>(null);
  readonly error = signal('');
  readonly aviso = signal('');
  readonly guardando = signal(false);
  readonly cargando = signal(false);
  readonly errorCarga = signal(false);
  readonly opciones = signal<Record<string, Fila[]>>({});
  readonly altaCliente = signal(false);
  readonly tiposCliente = tiposCliente;
  readonly accionesClienteFila = ['editar-cliente', 'habilitar-portal', 'vincular-historial'];
  valores: Record<string, unknown> = {};
  lineas: Linea[] = [];
  desde = '';
  hasta = '';
  periodoAplicado = { desde: '', hasta: '' };
  mostrarFechas = false;
  busquedaCliente = '';
  filtroClientes = '';
  mostrarInactivos = false;
  soloPendientes = false;
  filtroPagosTesoreria: FiltroPagoTesoreria = { buscar: '', segmento: 'todos' };
  clienteNuevoNombre = '';
  clienteNuevoTipo = 'persona';
  clienteGestion: Fila | null = null;
  identidadVerificada = false;

  constructor() {
    if (this.enPortal || this.puede(['mop','tesoreria','atencion_municipal','operador_chancadora'])) {
      this.consultarConfiguracionPago();
    }
    this.filtrarClientes.pipe(debounceTime(250), takeUntilDestroyed()).subscribe(() => {
      if (this.seccion() === 'clientes') this.cargar();
    });
    this.filtrarClientePedido.pipe(debounceTime(250), takeUntilDestroyed()).subscribe(() => {
      if (this.accionActual()?.clave === 'pedido' && this.esVentanilla()) this.cargarOpciones('clientes');
    });
    effect(() => {
      const permitidas = this.disponiblesEnRuta();
      const pedida = this.parametros().get('seccion');
      if (this.enMop && pedida === 'precios-aridos' && this.puedeAdministrar()) {
        void this.router.navigate(['/administracion'], { queryParams: { seccion: pedida }, replaceUrl: true });
        return;
      }
      if (this.enAtencion && pedida === 'clientes' && this.puedeAdministrar()) {
        void this.router.navigate(['/administracion'], { queryParams: { seccion: 'clientes' }, replaceUrl: true });
        return;
      }
      const accesoAnteriorAtencion = this.enAtencion && pedida !== null && pedida !== 'tramites';
      const esCierre = pedida === 'abonos' || pedida === 'rendiciones';
      const accesoAnteriorTesoreria = this.enTesoreria && pedida !== null
        && (seccionesAnterioresTesoreria.has(pedida) || esCierre && this.parametros().get('cierre') !== '1');
      const accesoAnteriorMop = this.enMop && pedida !== null && seccionesAnterioresMop.has(pedida);
      const accesoAnteriorChancadora = this.enChancadora && (pedida === 'retiros' || pedida === 'viajes');
      const accesoOcultoAdministracion = this.modulo?.rol === 'administrador' && pedida !== null && seccionesOcultasAdministracion.has(pedida);
      const claveActualizada = this.enPortal && pedida && seccionesAnterioresCompras.has(pedida)
        ? 'mis-compras' : pedida === 'movimientos' ? 'inventario' : pedida;
      const configuracionCargada = !!this.configuracionPago() || this.errorConfiguracionPago();
      const compraCerrada = !this.compraDirectaHabilitada() && (this.enPortal && pedida === 'comprar'
        || this.enMop && pedida === 'venta-presencial' && !this.folioDevuelto());
      if (compraCerrada && !configuracionCargada) return;
      const clave = compraCerrada ? (this.enPortal ? 'mis-compras' : 'tramites')
        : accesoAnteriorAtencion || accesoAnteriorTesoreria ? 'tramites'
        : accesoAnteriorMop ? 'comprobantes-retiro' : accesoAnteriorChancadora ? 'inventario'
        : accesoOcultoAdministracion ? this.modulo?.seccionInicial : claveActualizada;
      const destino = permitidas.find((s) => s.clave === clave) ?? permitidas[0];
      if (destino && destino.clave !== this.seccion() && !this.guardando()) {
        untracked(() => this.seleccionarSeccion(destino.clave));
      }
      if ((this.enPortal || accesoAnteriorAtencion || this.enTesoreria || this.enMop || this.enChancadora || accesoOcultoAdministracion) && pedida && clave !== pedida) {
        void this.router.navigate([], { relativeTo: this.ruta, queryParams: { seccion: clave }, queryParamsHandling: 'merge', replaceUrl: true });
      }
    });
  }

  consultarConfiguracionPago(): void {
    this.errorConfiguracionPago.set(false);
    this.http.get<ConfiguracionPago>(this.apiFlujo + 'configuracion-pago').pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (config) => this.configuracionPago.set(config),
      error: () => this.errorConfiguracionPago.set(true),
    });
  }

  puede(roles: string[]): boolean {
    if (this.enPortal) return this.auth.tienePerfilCliente() && roles.includes('cliente');
    const propios = this.auth.sesion()?.roles ?? [];
    if (this.puedeAdministrar()) return roles.length === 0 || roles.some((rol) => rol !== 'cliente');
    if (!this.modulo) return roles.some((rol) => propios.includes(rol));
    const { rol } = this.modulo;
    return roles.includes(rol) && propios.includes(rol);
  }

  esVentanilla(): boolean {
    return this.puede(['atencion_municipal']);
  }

  buscarClientes(valor: string): void {
    this.filtroClientes = valor;
    this.filtrarClientes.next();
  }

  cambiarFiltroInactivos(valor: boolean): void {
    this.mostrarInactivos = valor;
    this.cargar();
  }

  filtraPendientes(clave: string): boolean {
    return clave === 'pedidos' && this.modulo?.rol === 'atencion_municipal';
  }

  cambiarFiltroPendientes(valor: boolean): void {
    this.soloPendientes = valor;
    this.cargar();
  }

  estadoVacio(clave: string): { titulo: string; detalle: string; icono: string } {
    if (this.errorCarga()) return { titulo: 'No pudimos cargar estos registros', detalle: this.error() || 'Usa Actualizar para intentarlo de nuevo.', icono: 'alerta' };
    if (clave === 'clientes' && this.filtroClientes) {
      return { titulo: 'No encontramos clientes con ese nombre', detalle: 'Prueba buscando otro nombre.', icono: 'buscar' };
    }
    if (this.periodoAplicado.desde || this.periodoAplicado.hasta) {
      return { titulo: 'No hay resultados en esas fechas', detalle: 'Cambia el período o quita el filtro para ver todos los registros.', icono: 'calendario' };
    }
    if (this.filtraPendientes(clave) && this.soloPendientes) {
      return { titulo: 'No hay pendientes para mostrar', detalle: 'Desmarca Solo pendientes para ver también los registros que ya revisaste.', icono: 'cheque' };
    }
    if (clave === 'disponibilidad') {
      return { titulo: 'Aún no hay stock registrado', detalle: 'La disponibilidad aparecerá aquí cuando la planta registre su stock.', icono: 'solicitudes' };
    }
    if (clave === 'auditoria') {
      return { titulo: 'Aún no hay cambios registrados', detalle: 'Las operaciones registradas aparecerán aquí con su responsable y la fecha.', icono: 'solicitudes' };
    }
    return { titulo: 'Aún no hay registros', detalle: 'Los datos de esta sección aparecerán aquí cuando estén disponibles.', icono: 'solicitudes' };
  }

  buscarClientePedido(valor: string): void {
    this.busquedaCliente = valor;
    this.filtrarClientePedido.next();
  }

  abrir(id: string): void {
    if (id === 'comprobantes-retiro' && this.vistaVentas()) {
      this.volverVentas();
      return;
    }
    if (this.guardando() || id === this.seccion()) return;
    const cierre = this.enTesoreria && (id === 'abonos' || id === 'rendiciones');
    void this.router.navigate([], { relativeTo: this.ruta, queryParams: { seccion: id, cierre: cierre ? 1 : null }, replaceUrl: true });
  }

  abrirVentaPresencial(folio?: string): void {
    this.navegarVentas({ seccion: 'venta-presencial', folio });
  }

  abrirRetiroVenta(token: string): void {
    if (patronTokenRetiro.test(token)) this.navegarVentas({ seccion: 'comprobantes-retiro', retiro: token });
  }

  volverVentas(): void {
    if (this.listaVentas() || this.guardando()) return;
    this.grillaVentas()?.actualizar();
    this.navegarVentas({ seccion: 'comprobantes-retiro' });
  }

  private navegarVentas(queryParams: { seccion: string; folio?: string; retiro?: string }): void {
    if (this.guardando()) return;
    const abreFichaDesdeResumen = !!(queryParams.folio || queryParams.retiro) && this.parametros().has('etapa');
    void this.router.navigate([], {
      relativeTo: this.ruta, queryParams: { folio: null, retiro: null, ...queryParams },
      queryParamsHandling: 'merge', replaceUrl: !abreFichaDesdeResumen,
    }).then((navego) => {
      if (navego) this.tituloPantalla()?.nativeElement.focus();
    });
  }

  private seleccionarSeccion(id: string): void {
    const anterior = this.seccion();
    const conservarPeriodo = this.enMop
      && ((anterior === 'panel' && id === 'viajes') || (anterior === 'viajes' && id === 'panel'));
    this.seccion.set(id);
    this.peticionClientes?.unsubscribe();
    this.cancelarOperacion();
    this.cerrarEditorCuenta(false);
    this.cerrarDetalle(false);
    this.aviso.set('');
    if (!conservarPeriodo) this.periodoAplicado = { desde: '', hasta: '' };
    this.desde = this.periodoAplicado.desde;
    this.hasta = this.periodoAplicado.hasta;
    this.mostrarFechas = false;
    this.filtroClientes = '';
    this.mostrarInactivos = false;
    this.soloPendientes = this.filtraPendientes(id);
    this.filtroPagosTesoreria = { buscar: '', segmento: 'todos' };
    this.cargar();
  }

  filtrarPagosTesoreria(filtro: FiltroPagoTesoreria): void {
    if (this.guardando()) return;
    this.filtroPagosTesoreria = filtro;
    this.cerrarDetalle(false);
    this.cancelarOperacion();
    this.cargar();
  }

  cargar(): void {
    const seccion = this.seccion();
    if (!seccion) return;
    this.error.set('');
    this.errorCarga.set(false);
    this.peticionDatos?.unsubscribe();
    if (this.usaInventario() || seccionesConVistaPropia.has(seccion) || seccionesPortal.has(seccion)) {
      this.peticionDatos = undefined;
      this.datos.set({ columnas: [], filas: [] });
      this.cargando.set(false);
      return;
    }
    this.cargando.set(true);
    this.peticionDatos = this.http.get<Datos>(this.apiFlujo + seccion, { params: this.filtros() }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (d) => { if (seccion === this.seccion()) { this.datos.set(d); this.cargando.set(false); } },
      error: (err) => {
        if (seccion !== this.seccion()) return;
        this.datos.set({ columnas: [], filas: [] });
        this.error.set(mensajeError(err, 'No se pudieron cargar los registros.'));
        this.errorCarga.set(true);
        this.cargando.set(false);
      },
    });
  }

  filtros(): HttpParams {
    const params = new HttpParams().set('desde', this.periodoAplicado.desde).set('hasta', this.periodoAplicado.hasta);
    if (this.usaPagosTesoreria()) {
      const { buscar, segmento, desde, hasta } = this.filtroPagosTesoreria;
      let pagos = params.set('ambito', 'tesoreria').set('desde', desde ?? '').set('hasta', hasta ?? '');
      if (buscar) pagos = pagos.set('buscar', buscar);
      if (segmento === 'revision') return pagos.set('pendientes', '1');
      if (segmento === 'confirmados') return pagos.set('estado', 'confirmado').set('tipo', 'real');
      if (segmento === 'simulados') return pagos.set('tipo', 'simulado');
      return pagos;
    }
    if (this.filtraPendientes(this.seccion()) && this.soloPendientes) return params.set('pendientes', '1');
    if (this.seccion() !== 'clientes') return params;
    return params.set('buscar', this.filtroClientes.trim()).set('incluir_inactivos', this.mostrarInactivos ? '1' : '0');
  }

  fechaInvalida(): boolean {
    return Boolean(this.desde && this.hasta && this.desde > this.hasta);
  }

  aplicarFechas(): void {
    if (this.fechaInvalida()) return;
    this.periodoAplicado = { desde: this.desde, hasta: this.hasta };
    this.cargar();
  }

  limpiarFechas(): void {
    this.desde = '';
    this.hasta = '';
    this.aplicarFechas();
  }

  conPeriodo(clave: string): boolean {
    return ['panel','pedidos','cotizaciones','ordenes','pagos','viajes','abonos','rendiciones','auditoria'].includes(clave);
  }

  enlaceCsv(): string {
    return this.apiFlujo + this.seccion() + '?' + this.filtros().set('formato','csv').toString();
  }

  tieneDetalle(clave: string): boolean {
    return ['pedidos','cotizaciones','ordenes','pagos'].includes(clave);
  }

  verDetalle(fila: Fila, origen?: EventTarget | null): void {
    const seccion = this.seccion();
    if (this.guardando() && origen) return;
    if (this.usaPagosTesoreria()) {
      if (this.registroSeleccionado()) this.cancelarOperacion();
      this.detalle.set(null);
      this.origenDetalle = undefined;
    }
    this.peticionDetalle?.unsubscribe();
    const recursos: Record<string,string> = { pedidos:'pedido-lineas', cotizaciones:'cotizacion-lineas', ordenes:'orden-materiales', pagos:'comprobantes' };
    this.peticionDetalle = this.http.get<Datos>(this.apiFlujo + recursos[seccion] + '/' + fila['id']).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (datos) => {
        if (seccion === this.seccion()) {
          if (origen instanceof HTMLElement) this.origenDetalle = origen;
          this.detalle.set({ id: Number(fila['id']), titulo: String(fila['folio'] ?? 'Solicitud ' + fila['id']), cliente: String(fila['cliente'] ?? ''),
            instrucciones: String(fila['instrucciones_pago'] ?? ''), monto: fila['monto_clp'], datos,
            pagoPendiente: fila['estado'] === 'en_revision' && fila['canal'] === 'banco',
            comprobantePago: Number(fila['comprobante_disponible']) === 1, canalPago: fila['canal'], estadoPago: fila['estado'],
            fechaPago: fila['pagado_en'], referenciaBanco: fila['canal'] === 'banco' ? fila['observaciones'] : null,
            memo: String(fila['numero_memo'] ?? '') });
          if (origen) afterNextRender(() => this.tituloDetalle()?.nativeElement.focus(), { injector: this.inyector });
        }
      },
      error: (error) => this.error.set(mensajeError(error, 'No se pudo abrir el detalle.')),
    });
  }

  cerrarDetalle(restaurarFoco = true): void {
    this.peticionDetalle?.unsubscribe();
    this.detalle.set(null);
    if (restaurarFoco) this.origenDetalle?.focus();
    this.origenDetalle = undefined;
  }

  imprimir(): void { window.print(); }

  imprimirMemo(numero: string): void {
    const ficha = this.detalle();
    if (!ficha) return;
    this.detalle.set({ ...ficha, titulo: 'Memo ' + numero + ' · ' + ficha.titulo, instrucciones: '' });
    window.requestAnimationFrame(() => {
      this.imprimir();
      this.detalle.set(ficha);
    });
  }

  adjuntar(id: number, evento: Event): void {
    const archivo = (evento.target as HTMLInputElement).files?.[0];
    if (!archivo) return;
    this.guardando.set(true);
    this.http.post(this.apiFlujo + 'comprobantes/' + id, archivo).pipe(finalize(() => this.guardando.set(false))).subscribe({
      next: () => {
        const fila = this.datos().filas.find((f) => Number(f['id']) === id);
        if (fila) this.verDetalle(fila);
        this.aviso.set('Comprobante adjuntado.');
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo adjuntar el comprobante.')),
    });
  }

  idSolicitud(fila: Fila): number { return Number(fila['id']); }

  cancelarOperacion(): void {
    if (this.registroSeleccionado()) this.error.set('');
    this.accionActual.set(null);
    this.registroSeleccionado.set(null);
  }

  preparar(accion: Accion, pedidoCotizar: number | null = null, registro: RegistroSeleccionado | null = null): void {
    if (this.guardando()) return;
    this.cuentaExistente.set(null);
    this.cerrarEditorCuenta(false);
    this.peticionClientes?.unsubscribe();
    this.opciones.update(({ clientes, ...resto }) => resto);
    this.pedidoCotizar.set(pedidoCotizar);
    this.registroSeleccionado.set(registro);
    this.accionActual.set(accion);
    this.valores = {};
    this.clienteGestion = null;
    this.identidadVerificada = false;
    this.altaCliente.set(false);
    this.clienteNuevoNombre = '';
    this.clienteNuevoTipo = 'persona';
    this.busquedaCliente = '';
    this.lineas = [];
    this.agregarLinea();
    this.error.set('');
    this.aviso.set('');
    for (const [clave, , tipo] of accion.campos) {
      if (registro && clave === 'id') {
        this.valores[clave] = registro.id;
        continue;
      }
      this.valores[clave] = tipo.startsWith('multi:') ? [] : null;
      if (this.esOpcion(tipo) && !tipo.includes('|') && !(tipo === 'clientes' && accion.clave !== 'pedido')) {
        this.cargarOpciones(tipo.replace('multi:',''));
      }
    }
    if (accion.clave === 'cliente') this.valores['tipo'] = 'persona';
    if (accion.lineas) this.cargarOpciones(accion.lineas === 'comision' ? 'pagos' : 'materiales');
    afterNextRender(() => {
      if (accion.clave === 'cotizar') this.formularioCotizacion()?.enfocar();
      else this.tituloOperacion()?.nativeElement.focus();
    }, { injector: this.inyector });
  }

  perfilesAsignados(valor: Valor): string[] {
    return typeof valor === 'string' && valor ? valor.split(' | ') : [];
  }

  abrirEditorCuenta(fila: Fila, operacion: OperacionCuenta, origen: EventTarget | null): void {
    if (this.guardando()) return;
    const cuenta = { id: Number(fila['id']), nombre: String(fila['nombre']), correo: String(fila['correo']) };
    const edicion = this.edicionCuenta();
    if (edicion?.cuenta.id === cuenta.id && edicion.operacion === operacion) {
      this.cerrarEditorCuenta();
      return;
    }
    this.origenEditorCuenta = origen instanceof HTMLElement ? origen : undefined;
    this.accionActual.set(null);
    this.valores = {};
    this.cuentaExistente.set(null);
    this.error.set('');
    this.aviso.set('');
    this.edicionCuenta.set({ cuenta, operacion });
    afterNextRender(() => this.editorCuenta()?.enfocar(), { injector: this.inyector });
  }

  mostrarCuentaExistente(cuenta: CuentaAcceso): void {
    this.abrirEditorCuenta({ id: cuenta.id, nombre: cuenta.nombre, correo: cuenta.correo }, 'perfiles', null);
  }

  cerrarEditorCuenta(restaurarFoco = true): void {
    if (!this.edicionCuenta()) return;
    this.edicionCuenta.set(null);
    this.error.set('');
    if (restaurarFoco) this.origenEditorCuenta?.focus();
    this.origenEditorCuenta = undefined;
  }

  guardarAccesoCuenta(datos: CambioPerfiles | { clave: string }): void {
    const edicion = this.edicionCuenta();
    if (!edicion || this.guardando()) return;
    const esClave = edicion.operacion === 'clave';
    const propia = this.cuentaPropia();
    this.error.set('');
    this.guardando.set(true);
    this.http.put(`/api/flujo/usuarios/${edicion.cuenta.id}/${edicion.operacion}`, datos).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.cerrarEditorCuenta(false);
        if (propia) {
          this.auth.limpiar();
          void this.router.navigateByUrl(this.router.url, { replaceUrl: true, onSameUrlNavigation: 'reload' });
          return;
        }
        this.aviso.set(esClave ? 'Contraseña actualizada.' : 'Perfiles actualizados.');
        this.cargar();
        afterNextRender(() => this.mensajeExito()?.nativeElement.focus(), { injector: this.inyector });
      },
      error: (err) => this.error.set(mensajeError(err, esClave ? 'No se pudo cambiar la contraseña.' : 'No se pudieron guardar los perfiles.')),
    });
  }

  gestionarCliente(clave: string, ficha: Fila): void {
    const accion = this.actual()?.acciones.find((a) => a.clave === clave);
    if (!accion || this.guardando()) return;
    this.preparar(accion);
    this.clienteGestion = ficha;
    this.valores['id'] = Number(ficha['id']);
    if (clave === 'editar-cliente') {
      this.valores['nombre'] = ficha['nombre'];
      this.valores['tipo'] = ficha['tipo'];
    }
  }

  cambiarEstadoCliente(fila: Fila): void {
    if (this.guardando()) return;
    const activo = !fila['activo'];
    this.error.set('');
    this.aviso.set('');
    this.guardando.set(true);
    this.http.patch('/api/solicitantes/' + Number(fila['id']), { activo }).pipe(
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        if (this.clienteGestion?.['id'] === fila['id']) this.accionActual.set(null);
        this.aviso.set(activo ? 'Ficha del cliente activada.' : 'Ficha del cliente desactivada.');
        this.cargar();
      },
      error: (err) => this.error.set(mensajeError(err, 'No se pudo cambiar el estado del cliente.')),
    });
  }

  campoVisible(campo: Campo, accion: Accion): boolean {
    if (this.clienteGestion && campo[0] === 'id') return false;
    if (campo[0] === 'planta' && accion.clave === 'usuario') {
      return this.valores['rol'] === 'operador_chancadora';
    }
    if (accion.clave !== 'pedido') return true;
    if (this.esVentanilla()) return campo[0] !== 'cliente' || !this.altaCliente();
    return campo[0] === 'nota' || (campo[0] === 'cliente' && (this.opciones()['clientes']?.length ?? 0) > 1);
  }

  puedeGuardar(accion: Accion): boolean {
    if (this.guardando()) return false;
    if (accion.clave === 'vincular-historial') return this.identidadVerificada;
    if (accion.clave !== 'pedido' || this.esVentanilla()) return true;
    return !!this.opciones()['clientes']?.length;
  }

  textoGuardar(accion: Accion): string {
    const etiquetas: Record<string, string> = {
      pedido: 'Enviar solicitud', cliente: 'Guardar cliente', 'editar-cliente': 'Guardar cambios',
      'habilitar-portal': 'Habilitar acceso', 'vincular-historial': 'Vincular historial', usuario: 'Crear cuenta',
      'confirmar-pago': 'Confirmar abono', 'rechazar-pago': 'Rechazar comprobante', 'conciliar-flow': 'Guardar conciliación',
      rendir: 'Emitir rendición', 'revisar-rendicion': 'Guardar revisión',
    };
    return etiquetas[accion.clave] ?? 'Continuar';
  }

  cargarOpciones(recurso: string): void {
    const esCliente = recurso === 'clientes';
    const params = esCliente ? new HttpParams().set('buscar', this.busquedaCliente.trim()) : new HttpParams();
    if (esCliente) this.peticionClientes?.unsubscribe();
    const peticion = this.http.get<Datos>(this.apiFlujo + recurso, { params }).pipe(takeUntilDestroyed(this.destruccion)).subscribe({
      next: (d) => this.opciones.update((actuales) => {
        const seleccionado = esCliente ? actuales[recurso]?.find((f) => Number(f['id']) === this.valores['cliente']) : undefined;
        const filas = seleccionado && !d.filas.some((f) => Number(f['id']) === Number(seleccionado['id']))
          ? [seleccionado, ...d.filas] : d.filas;
        return { ...actuales, [recurso]: filas };
      }),
      error: (err) => this.error.set(mensajeError(err, 'No se pudo cargar la lista de opciones.')),
    });
    if (esCliente) this.peticionClientes = peticion;
  }

  esOpcion(tipo: string): boolean {
    return !['text','email','password','date','number','boolean'].includes(tipo);
  }

  opcionesCampo(campo: Campo, accion: Accion): { id: string | number; nombre: string }[] {
    const tipo = campo[2].replace('multi:','');
    if (tipo.includes('|')) return tipo.split('|').map((id) => ({ id, nombre: this.etiqueta(id) }));
    const estado: Record<string, string[]> = {
      aceptar: ['emitida'], rechazar: ['emitida'], orden: ['aceptada'],
      'confirmar-pago': ['en_revision'], 'rechazar-pago': ['en_revision'], coordinar: ['autorizado'],
      despachar: ['programado'], 'revertir-despacho': ['despachado'], rendir: ['conciliado'], 'revisar-rendicion': ['emitida','observada'],
    };
    const filtrarEstado = campo[0] === 'id' || campo[0] === 'ids' ? estado[accion.clave] : undefined;
    const filas = (this.opciones()[tipo] ?? []).filter((f) => !filtrarEstado || filtrarEstado.includes(String(f['estado'])));
    const unicos = new Map<string | number, string>();
    for (const f of filas) {
      const id = tipo === 'roles' ? String(f['codigo']) : Number(f['id']);
      if (tipo === 'roles' && id === 'cliente') continue;
      unicos.set(id, String(f['nombre'] ?? f['folio'] ?? f['patente'] ?? f['titular'] ?? f['referencia_bancaria'] ?? ('Registro ' + id)));
    }
    return [...unicos].map(([id,nombre]) => ({ id,nombre }));
  }

  opcionesLinea(modo: string): { id: number; nombre: string }[] {
    const pagos = modo === 'comision';
    return (this.opciones()[pagos ? 'pagos' : 'materiales'] ?? [])
      .filter((f) => !pagos || (f['estado'] === 'confirmado' && f['canal'] === 'flow'))
      .map((f) => ({ id: Number(f['id']), nombre: String(pagos ? f['folio'] + ' · pago ' + f['id'] : f['nombre']) }));
  }

  agregarLinea(): void { this.lineas.push({ material: 0, cantidad: 0, precio: 0 }); }

  enviarCotizacion({ datos, accesoPortal }: EnvioCotizacion): void {
    if (this.accionActual()?.clave !== 'cotizar' || this.guardando()) return;
    this.error.set('');
    this.aviso.set('');
    this.guardando.set(true);
    this.http.post('/api/flujo/cotizar', datos).pipe(
      takeUntilDestroyed(this.destruccion),
      finalize(() => this.guardando.set(false)),
    ).subscribe({
      next: () => {
        this.accionActual.set(null);
        this.aviso.set(accesoPortal ? 'Cotización enviada al portal del cliente.' : 'Cotización emitida. Puedes imprimirla desde Cotizaciones.');
        this.cargar();
      },
      error: (err) => this.error.set(mensajeError(err, 'La cotización no se pudo emitir.')),
    });
  }

  guardar(): void {
    const accion = this.accionActual();
    if (!accion || !this.puedeGuardar(accion)) return;
    this.cuentaExistente.set(null);
    this.error.set('');
    this.aviso.set('');
    const payload: Record<string, unknown> = {};
    if (this.clienteGestion) payload['id'] = Number(this.clienteGestion['id']);
    for (const campo of accion.campos) {
      if (!this.campoVisible(campo, accion)) continue;
      const [clave, titulo, tipo, requerido] = campo;
      const val = this.valores[clave];
      if (requerido && (val == null || val === '' || (Array.isArray(val) && val.length === 0))) {
        this.error.set('Completa ' + titulo.toLowerCase() + '.');
        return;
      }
      if (val == null || val === '') continue;
      if (tipo === 'number') {
        const numero = Number(val);
        if (!Number.isFinite(numero)) {
          this.error.set('Escribe un número válido en ' + titulo.toLowerCase() + '.');
          return;
        }
        payload[clave] = numero;
      } else {
        payload[clave] = tipo === 'boolean' ? (val ? 1 : 0) : val;
      }
    }
    if (accion.clave === 'pedido' && this.lineas.some((l) => !l.material || !(l.cantidad > 0))) {
      this.error.set('Elige el material y escribe una cantidad mayor que cero en cada línea.');
      return;
    }
    if (accion.clave === 'revisar-rendicion' && payload['tipo'] === 'observada' && !String(payload['nota'] ?? '').trim()) {
      this.error.set('Escribe qué debe corregir Tesorería.');
      return;
    }
    const crearCliente = accion.clave === 'pedido' && this.esVentanilla() && this.altaCliente();
    const nombre = this.clienteNuevoNombre.trim();
    if (crearCliente && !nombre) {
      this.error.set('Escribe el nombre del cliente.');
      return;
    }
    if (accion.lineas) payload['lineas'] = this.lineas;
    if (accion.lineas === 'comision') payload['ids'] = this.lineas.map((l) => l.material);
    const flow = accion.clave === 'flow';
    const ruta = this.apiFlujo + accion.clave + (flow ? '/' + Number(payload['id']) : '');
    const enviar = () => accion.clave === 'editar-cliente'
      ? this.http.patch<{ url?: string }>('/api/solicitantes/' + payload['id'], { nombre: String(payload['nombre']).trim(), tipo: payload['tipo'] })
      : this.http.post<{ url?: string }>(ruta, flow ? {} : payload);
    this.guardando.set(true);
    const peticion = crearCliente
      ? this.http.post<{ resultado: number }>('/api/flujo/cliente', { nombre, tipo: this.clienteNuevoTipo }).pipe(switchMap(({ resultado }) => {
          const id = Number(resultado);
          this.valores['cliente'] = id;
          payload['cliente'] = id;
          this.opciones.update((opciones) => ({
            ...opciones,
            clientes: [{ id, nombre }, ...(opciones['clientes'] ?? [])],
          }));
          this.altaCliente.set(false);
          this.aviso.set('Cliente registrado.');
          return enviar();
        }))
      : enviar();
    peticion.pipe(takeUntilDestroyed(this.destruccion), finalize(() => this.guardando.set(false))).subscribe({
      next: (r) => {
        if (flow && r.url) { window.location.assign(r.url); return; }
        this.cancelarOperacion();
        if (revisionPagoBancario.has(accion.clave)) this.cerrarDetalle(false);
        this.valores = {};
        const mensajes: Record<string, string> = {
          pedido: 'Solicitud enviada.',
          cliente: 'Cliente registrado.',
          'editar-cliente': 'Ficha del cliente actualizada.',
          'habilitar-portal': 'Acceso al portal habilitado.',
          'vincular-historial': 'Historial vinculado a la cuenta del cliente.',
          'confirmar-pago': 'Abono bancario confirmado.',
          'rechazar-pago': 'Comprobante rechazado.',
          'conciliar-flow': 'Conciliación guardada.',
          rendir: 'Rendición emitida.',
          'revisar-rendicion': 'Revisión de la rendición guardada.',
        };
        this.aviso.set(mensajes[accion.clave] ?? 'Operación guardada.');
        if (accion.clave === 'cliente' || accion.clave === 'editar-cliente') this.filtroClientes = String(payload['nombre']).trim();
        this.cargar();
        if (accion.clave === 'revisar-rendicion') {
          afterNextRender(() => this.mensajeExito()?.nativeElement.focus(), { injector: this.inyector });
        }
      },
      error: (err: unknown) => {
        const api = err instanceof HttpErrorResponse ? (err.error as ErrorApi | null)?.error : null;
        if (accion.clave === 'usuario' && api && typeof api === 'object' && api.codigo === 'correo_existente') {
          const cuenta = api.detalles as Partial<CuentaAcceso> | null | undefined;
          if (cuenta?.id && typeof cuenta.nombre === 'string' && typeof cuenta.correo === 'string') {
            this.cuentaExistente.set({ id: cuenta.id, nombre: cuenta.nombre, correo: cuenta.correo });
            return;
          }
        }
        this.error.set(mensajeError(err, 'La operación no se pudo guardar.'));
      },
    });
  }

  etiqueta(codigo: string): string {
    if (codigo === 'activo' && this.seccion() === 'usuarios') return 'Estado de la cuenta';
    const nombres: Record<string, string> = {
      id: 'N.º', m3: 'm³', clp: '($)', produccion: 'Producción', en_revision: 'En revisión',
      institucion: 'Institución', acceso_portal: 'Acceso al portal', numero_referencia: 'Referencia', activo: 'Estado de la ficha',
      nombre_solicitante: 'Cliente', estado_cumplimiento: 'Estado de entrega',
      total_comprado: 'Comprado (m³)', total_entregado: 'Entregado (m³)', total_pendiente: 'Pendiente (m³)',
      disponible_m3: 'Disponible (m³)',
      periodo_desde: 'Desde', periodo_hasta: 'Hasta', neto_clp: 'Monto neto ($)',
      marca_pago: 'Pago', simulado: 'Pago simulado', tarjeta_simulada: 'Tarjeta simulada',
      ocurrido_en: 'Fecha y hora', accion: 'Acción',
    };
    if (nombres[codigo]) return nombres[codigo];
    return codigo.replaceAll('_', ' ').replace(/m3$/,'m³').replace(/clp$/,'($)').replace(/^./, (c) => c.toUpperCase());
  }

  mostrar(valor: Valor, campo: string): string {
    if (valor == null || valor === '') return '—';
    if (this.seccion() === 'auditoria') {
      if (campo === 'ocurrido_en' && typeof valor === 'string') {
        const fecha = new Date(valor);
        return Number.isNaN(fecha.getTime()) ? valor : formatDate(fecha, 'dd/MM/yyyy HH:mm:ss', 'es-CL');
      }
      if (etiquetasAuditoria[campo]) return etiquetasAuditoria[campo][String(valor)] ?? this.etiqueta(String(valor).replaceAll('-', '_'));
    }
    if (campo.endsWith('_clp')) return new Intl.NumberFormat('es-CL',{style:'currency',currency:'CLP'}).format(Number(valor));
    if (campo.endsWith('_m3') || ['total_comprado', 'total_entregado', 'total_pendiente'].includes(campo)) {
      return new Intl.NumberFormat('es-CL', { maximumFractionDigits: 3 }).format(Number(valor));
    }
    if (campo === 'acceso_portal') return Number(valor) ? 'Habilitado' : 'Sin acceso';
    if (campo === 'activo' && (this.seccion() === 'clientes' || this.seccion() === 'usuarios')) return Number(valor) ? 'Activa' : 'Inactiva';
    if (campo === 'tipo_referencia' && valor === 'cim') return 'CIM';
    if (campo === 'activo' || campo === 'activa' || campo === 'admite_flow') return Number(valor) ? 'Sí' : 'No';
    if ((campo.startsWith('fecha') || campo.startsWith('periodo_') || campo.endsWith('_en') || campo.endsWith('_para')) && typeof valor === 'string' && /^\d{4}-\d{2}-\d{2}/.test(valor)) {
      return valor.slice(0, 10).split('-').reverse().join('/');
    }
    if (['estado', 'estado_cumplimiento', 'tipo', 'tipo_referencia', 'canal', 'medio'].includes(campo)) return this.etiqueta(String(valor));
    return String(valor);
  }

  esNumero(campo: string): boolean {
    return campo.endsWith('_clp') || campo.endsWith('_m3') || ['total_comprado', 'total_entregado', 'total_pendiente'].includes(campo);
  }

  esEstado(campo: string): boolean {
    return ['estado', 'estado_cumplimiento', 'activo', 'activa', 'acceso_portal', 'marca_pago'].includes(campo);
  }

  tonoEstado(valor: Valor, campo: string): string {
    if (campo === 'marca_pago') return 'advertencia';
    if (campo === 'activo' || campo === 'activa' || campo === 'acceso_portal') return Number(valor) ? 'exito' : '';
    const estado = String(valor);
    if (['aceptada', 'pagada', 'confirmado', 'entregado', 'despachado', 'autorizado', 'revisada', 'conciliado', 'completa'].includes(estado)) return 'exito';
    if (['pendiente', 'en_revision', 'parcial', 'observada', 'vencida', 'vencido', 'sin_entrega'].includes(estado)) return 'advertencia';
    if (['rechazada', 'rechazado', 'anulada', 'anulado', 'cancelado', 'cancelada', 'revertido'].includes(estado)) return 'peligro';
    if (['programado', 'recibido', 'emitida', 'emitido', 'cotizado'].includes(estado)) return 'primario';
    return '';
  }
}
