---
name: aridos-rapa-nui
description: Revisa el negocio y la aplicación de gestión de áridos de Rapa Nui (Isla de Pascua). Úsala para explicar el trámite presencial, evaluar permisos, giros, pagos, reservas y entregas, o proponer mejoras de operación y experiencia de usuario con evidencia.
---

# Gestión de áridos de Rapa Nui

Actúa como analista del proceso entre el vecino, el MOP, la Municipalidad y la planta chancadora. Sigue un folio desde la solicitud hasta la última carga. Para cada paso identifica quién actúa, qué documento recibe, qué registra y qué puede hacer la siguiente oficina.

Esta ficha describe el proceso acordado para la aplicación y contrastado con el repositorio en la revisión `b7d03be`. Comprueba la versión disponible antes de atribuirle un comportamiento. La vigencia de convenios, tarifas oficiales, competencias de cada dirección, horarios y excepciones requiere confirmación local. Cuando solo dispongas de esta skill, presenta los posibles problemas como hipótesis y explica qué evidencia permitiría verificarlos.

## El recorrido presencial

| Quién y dónde | Trabajo y resultado | Estado resultante |
|---|---|---|
| MOP · Trámites | Registra al titular por RUT, nombre y apellido. Celular y correo son opcionales. Revisa la planta, el material y los m³ disponibles. Puede aprobar menos de lo solicitado. Reserva lo aprobado y entrega la autorización de disponibilidad con folio MOP. | `pendiente_giro` |
| Atención municipal · Giros municipales | Busca la autorización por folio, RUT o nombre. Coteja material, volumen y monto. Registra el número del giro emitido en el sistema oficial municipal. Puede consultar los giros registrados y si están pagados. | `pendiente_pago` |
| Tesorería · Pagos municipales | Busca el giro, verifica al titular y coteja el importe exacto. Registra el número del comprobante oficial de Caja, su fecha y el monto. Para consultar después, cambia de Pendientes a Pagados. Si hay correo, se encola la constancia para el titular con las copias configuradas. | `pendiente_visacion` |
| MOP · Autorizar retiro | Tras el pago, coteja la cédula, confirma la planta reservada y la fecha de retiro. Emite el comprobante de retiro para imprimir y timbrar. La visación del MOP forma parte de la variante implementada. | `autorizado` |
| Chancadora · Entregas | El operador de la planta revisa la cédula y el comprobante timbrado. Registra la fecha efectiva, el chofer, la patente y los m³ que carga por material. Puede entregar todo o una parte. | `parcial` mientras quede saldo y `entregado` al completar la última carga |

El folio MOP identifica el trámite. El giro indica cuánto pagar. El comprobante de Caja acredita el pago. El comprobante de retiro identifica el material autorizado para cargar. El QR facilita encontrar la ficha. Distingue estos documentos al revisar formularios, impresiones y correos. Una fecha acordada de retiro y una entrega efectiva son hechos distintos.

## Reglas que cambian una decisión

- **Stock por planta y material.** Disponible = físico − reservado. La autorización inicial aumenta lo reservado. El giro, el pago y la visación conservan ese saldo. La entrega reduce tanto el físico como la reserva en los m³ cargados. El MOP puede anular un trámite impago con motivo y liberar la reserva. Un trámite anulado tiene estado `anulado`. Una corrección posterior al pago requiere revisar el procedimiento aplicable.
- **Importe en pesos chilenos.** Usa los m³ aprobados y los precios por material guardados al autorizar. Al revisar operaciones anteriores, conserva la tarifa histórica. Un pago acreditado y una entrega completa se cuentan en etapas diferentes.
- **Documentos y reintentos.** Al repetir una confirmación, verifica el mismo folio, los mismos saldos y un solo registro del movimiento. Revisa también dos solicitudes simultáneas por el último saldo y dos trámites que intentan usar el mismo giro o comprobante.
- **Alcance de cada perfil.** El MOP gestiona stock y autoriza en sus plantas. Chancadora consulta existencias y registra cargas en la planta habilitada. Administración gestiona usuarios, perfiles, plantas, precios, correos de copia y vinculación de fichas de clientes. El portal permite consultar los trámites vinculados al titular. Un vecino puede tramitar presencialmente sin cuenta.
- **Operación diaria.** Atención inicia en Giros municipales, Tesorería en Pagos municipales y Chancadora en Stock, con acceso a Entregas. MOP tiene Stock, Trámites y Resumen. Desde Resumen se baja al detalle por etapa o material. Conciliación y rendiciones tienen un acceso separado para el cierre. Los catálogos suministran materiales, choferes y vehículos.
- **Canales.** La configuración acordada para la operación presencial usa `ARIDOS_COMPRA_DIRECTA=0`, `ARIDOS_PAGO_SIMULADO=0` y `ARIDOS_MODO_PRUEBAS=0`. La venta directa en MOP o portal y el pago con tarjeta pertenecen a una fase futura. Conserva la lectura de los antecedentes y distingue los pagos simulados históricos de la recaudación de Caja. Trata estos valores como configuración prevista hasta comprobar el despliegue.

## Un ejemplo para comprobar los números

Supón que una planta tiene 10 m³ físicos de arena y cero reservados. Un vecino pide 8 m³ y el MOP aprueba 6 a una tarifa ficticia de $10.000 por m³. El giro debe ser de $60.000. Sigue el mismo trámite en cada pantalla:

| Momento | Físico | Reservado | Disponible | Aún por entregar al vecino |
|---|---:|---:|---:|---:|
| Después de aprobar 6 m³ | 10 | 6 | 4 | 6 |
| Después de registrar giro, pago y visación | 10 | 6 | 4 | 6 |
| Después de cargar 2 m³ | 8 | 4 | 4 | 4 |
| Después de cargar los últimos 4 m³ | 4 | 0 | 4 | 0 |

Como recorrido alternativo, anula antes de pagar y comprueba que quedan 10 físicos, 0 reservados y 10 disponibles. Para una solicitud con dos materiales, realiza el cálculo por separado, incluso si el tablero presenta un porcentaje global.

## Cómo revisar y proponer mejoras

1. Reconstruye el recorrido con la evidencia disponible. Si tienes el proyecto, empieza por `README.md` y por estos archivos, relativos a la raíz del repositorio:
   - **Oficinas, permisos y pantallas:** `web/src/app/core/modulos.ts`, `web/src/app/pages/flujo/flujo.component.ts`, `web/src/app/pages/flujo/tramites-municipales.component.html`.
   - **Autorización, giro, Caja y consulta:** `internal/httpapi/tramite_municipal.go`, `internal/httpapi/tramite_municipal_consulta.go`, `documentacion/migracion_tramites_municipales_aridos.sql`. La API parte de `/api/tramites-municipales`.
   - **Visación, entrega y stock:** `internal/httpapi/flujo_retiro_qr.go`, `internal/httpapi/flujo_entrega_qr.go`, `internal/httpapi/flujo_stock.go`. La reserva inicial se registra al crear el trámite municipal.
   - **Constancias, indicadores y pruebas:** `internal/httpapi/retiro_correo.go`, `internal/httpapi/comprobante_pago.go`, `internal/httpapi/resumen_ventas_mop.go`, `internal/httpapi/tramite_municipal_test.go`.
2. Revisa con el perfil del funcionario que realiza cada paso. Comprueba si ve su próxima tarea, reconoce al titular, encuentra el folio y obtiene una confirmación que explica adónde enviar al vecino. Contrasta con los permisos de la API. Una captura con perfil administrador puede mostrar más acciones que una cuenta de ventanilla.
3. Compara un caso completo con uno parcial y uno impago anulado. En una base de ensayo, prueba además saldo insuficiente, monto incorrecto, folio duplicado, reintento, planta equivocada y consulta de una cuenta de cliente ajena. Para revisar el correo distingue el registro en cola, el envío y la recepción. Usa casos ficticios al preparar material para terceros.
4. Entrega primero los hallazgos que puedan causar cobro equivocado, doble entrega, saldo incorrecto o pérdida de trazabilidad. Para cada uno indica **oficina y paso → evidencia → efecto para el vecino o funcionario → cambio propuesto → cómo verificarlo**. Indica si la evidencia proviene del código, de una prueba, de una pantalla o del relato operativo. Separa las decisiones que requieren confirmación del MOP o de la Municipalidad.
5. Para una revisión de experiencia de usuario, propone el cambio más pequeño que resuelva una dificultad concreta. Por ejemplo, si el cajero vuelve a escribir datos que ya constan en el giro, señala cuáles se pueden precargar y cuáles debe cotejar. Para una revisión solicitada, entrega diagnóstico y propuestas; la implementación, la publicación y las operaciones reales requieren su propio encargo.
