# Gestión de áridos

Aplicación web que reemplaza el libro Excel de entregas de áridos. La API está escrita en Go, el frontend en Angular 22 y los datos se guardan en MySQL. En producción, un único contenedor sirve la API y el Angular compilado.

## Estructura

```text
cmd/api/                         punto de entrada de la API Go
internal/                        lógica de negocio, acceso a datos y HTTP
web/                             código fuente Angular
ClientApp/                       Angular compilado servido por Go
documentacion/base_de_datos.sql  base, tablas, relaciones e índices MySQL
documentacion/poblar_datos_excel_2026.sql  carga local (no se publica: contiene datos reales)
documentacion/validar_importacion_excel_2026.sql  controles posteriores a la carga
scripts/generar_importacion_excel.py  regenerador de los SQL desde el libro
Dockerfile                       compilación reproducible para Easypanel
```

Los directorios `crm-api` y `crm-web` son referencias de arquitectura y no forman parte de esta aplicación.

## Requisitos

- Go 1.24 o superior compatible.
- Node.js 22.12 o superior y npm para trabajar en el frontend.
- MySQL 8.0.16 o superior.
- Docker, opcional pero recomendado para comprobar el mismo artefacto que se desplegará.

## 1. Crear la base de datos con DBeaver

El esquema versionado está en [`documentacion/base_de_datos.sql`](documentacion/base_de_datos.sql). Crea la base `gestion_aridos` y las tablas `solicitantes`, `materiales`, `solicitudes`, `solicitudes_materiales`, `choferes`, `vehiculos`, `entregas` y `entregas_materiales`.

1. Conéctate desde DBeaver a un servidor MySQL 8.
2. Abre `documentacion/base_de_datos.sql` en un editor SQL de esa conexión.
3. Ejecuta el archivo completo con **Ejecutar script SQL**. No ejecutes solamente la sentencia donde esté el cursor.
4. Actualiza el navegador de DBeaver y confirma que aparezca la base `gestion_aridos` con sus ocho tablas.

El script puede volver a ejecutarse porque usa `IF NOT EXISTS`. No crea usuarios MySQL ni incluye contraseñas; el usuario que use la API debe tener permisos sobre `gestion_aridos`.

Ejemplo ejecutado desde la consola, si se prefiere:

```bash
mysql -h HOST -u USUARIO -p < documentacion/base_de_datos.sql
```

### Poblar la base con el Excel

Después de crear el esquema, abre y ejecuta como **script SQL completo** los archivos en este orden:

1. `documentacion/poblar_datos_excel_2026.sql` carga catálogos, 330 solicitudes y 166 entregas.
2. `documentacion/validar_importacion_excel_2026.sql` comprueba conteos, totales, precios históricos y consistencia.

El primer archivo contiene nombres y datos operacionales reales, por lo que está excluido de Git. Se genera y ejecuta localmente; no lo publiques en un repositorio público.

La carga usa una transacción, obtiene un bloqueo exclusivo y conserva una marca con la hoja y fila de origen. Se puede volver a ejecutar sin duplicar datos; si encuentra una solicitud incompatible o una sobreentrega, revierte la operación. Los precios del Excel se guardan como precio aplicado histórico y no reemplazan el precio vigente del catálogo.

No se cargan automáticamente los 198 registros históricos de `Hoja2`: traen fecha de entrega, pero no fecha de compra, que es obligatoria en el modelo. Deben completarse o acordarse antes de migrarlos.

Para regenerar ambos SQL desde una nueva copia del libro:

```powershell
python -m pip install -r documentacion/requirements-importacion.txt
python scripts/generar_importacion_excel.py
```

## 2. Configuración

### Trámite presencial en Rapa Nui

Para actualizar una instalación que ya usa el flujo QR, la venta presencial y la fecha de retiro, selecciona `gestion_aridos` en DBeaver y ejecuta [la migración de trámites municipales](documentacion/migracion_tramites_municipales_aridos.sql) como script completo antes de desplegar esta versión. Después ejecuta [la migración de avisos al vecino](documentacion/migracion_avisos_tramite_aridos.sql) y, al final, [la migración de recordatorios y encuesta](documentacion/migracion_encuesta_tramite_aridos.sql). Para una instalación limpia, aplica primero el esquema base y las migraciones en el orden indicado en [el preparador de la base de ensayo](documentacion/preparar_base_pruebas.ps1). El preparador genera un script para la base de pruebas.

En Easypanel configura el canal presencial:

```dotenv
ARIDOS_COMPRA_DIRECTA=0
ARIDOS_PAGO_SIMULADO=0
ARIDOS_MODO_PRUEBAS=0
```

La compra directa está desactivada por defecto. Con esa configuración el portal permite consultar el avance de los trámites vinculados a la ficha del cliente. Los comprobantes y retiros anteriores conservan su historial.

| Oficina | Dónde entra | Qué hace |
|---|---|---|
| MOP | `/mop` → Trámites → Nueva solicitud | Registra al titular, selecciona planta y materiales, revisa los m³ solicitados y aprueba los disponibles. Entrega la autorización impresa con el folio del trámite. |
| Atención municipal | `/atencion` → Giros municipales | Abre la autorización y registra el número del giro emitido por el sistema municipal. El monto corresponde a los m³ aprobados y a la tarifa guardada al autorizar. |
| Tesorería municipal | `/tesoreria` → Pagos municipales | Busca el giro y digita el número, la fecha y el monto del comprobante oficial de Caja. La pantalla compara el monto con el giro y rechaza fechas anteriores al giro. Si el titular informó un correo, recibe una constancia con las copias configuradas en Administración. |
| MOP | `/mop` → Trámites | Después de acreditado el pago, digita el RUT leído en la cédula, confirma la fecha y emite el comprobante de retiro en la planta autorizada. |
| Chancadora | `/chancadora` → Entregas | Compara la cédula con el titular, digita el folio del comprobante timbrado, elige entrega total o parcial y revisa el resumen de la carga antes de registrarla. Si una carga quedó mal registrada, busca el folio y usa **Me equivoqué, corregir esta carga**. |
| Administración | `/administracion` | Administra usuarios y perfiles, plantas, tarifas y correos de copia. Asigna las plantas correspondientes a los usuarios MOP y de Chancadora. |

En Tesorería, **Pendientes** muestra los giros por cobrar y **Pagados** permite consultar el comprobante de Caja. Una búsqueda revisa todas las etapas y marca los trámites anulados con **Anulado · no cobrar**. El acceso separado para el cierre del período es `/tesoreria?seccion=rendiciones&cierre=1`, con las opciones de conciliación y rendiciones para el personal autorizado.

El mismo folio permite seguir los documentos y el saldo hasta la última carga. Cada ficha muestra **Qué hacer ahora** y la línea de 5 pasos: MOP, Giro, Caja, MOP y Planta. Al aprobar la disponibilidad se reservan los m³. Una anulación del MOP con motivo libera la reserva de un trámite impago. Si el trámite ya tiene giro, el MOP debe confirmar que la Municipalidad lo dejó sin efecto. La visación posterior al pago conserva esa reserva. Cada carga descuenta del stock físico únicamente el volumen entregado.

**Resumen** es la pantalla inicial del MOP. Un semáforo indica lo que se puede autorizar por material, los trámites que esperan al vecino con sus días sin movimiento y lo que hay que revisar: trámites sin movimiento hace 30 días o más y anulaciones con giro emitido. También muestra trámites por etapa, pagos acreditados por Caja y m³ entregados por material. Cada indicador abre su detalle.

#### Que el sistema se explique solo

- **¿En qué va mi trámite?** La autorización impresa del MOP trae un QR. El vecino lo escanea con su celular y abre `/seguimiento/<clave>` sin cuenta ni clave. Ve en qué paso va, qué le toca hacer ahora, cuánto material le queda y dónde retirarlo. La página no muestra RUT, nombre, correo ni celular, y la clave no sirve para retirar material. El MOP puede copiar el mismo enlace desde la ficha del trámite.
- **Avisos por correo en cada paso.** Si el trámite tiene correo, el vecino recibe un aviso corto cuando el MOP registra la solicitud, cuando Atención municipal emite el giro, cuando el MOP entrega el comprobante de retiro, en cada carga de la planta y si el trámite se anula. El pago en Caja ya enviaba su comprobante, y ahora incluye el enlace de seguimiento. Requiere aplicar `documentacion/migracion_avisos_tramite_aridos.sql` y el mismo servidor de correo `ARIDOS_SMTP_*`. Sin esa migración el sistema funciona igual, pero no envía estos avisos.
- **m³ en camionadas.** Junto a los m³ se muestra una idea aproximada, por ejemplo «más o menos 1 camión y medio».
- **Papeles que dicen qué hacer.** La autorización del MOP y el comprobante de retiro impresos empiezan con un recuadro **Qué hacer ahora**, la planta y su ubicación (campo `ubicacion` de la planta).
- **Botón «?»** junto a las palabras difíciles (giro, comprobante de Caja, folio, m³, planta, RUT, saldo y otras). Las explicaciones están en `web/src/app/core/glosario.ts`.
- **Recorrido de bienvenida.** La primera vez que alguien entra a su oficina ve 3 láminas sobre lo que le toca hacer. Puede volver a verlas con **¿Cómo funciona?** en el menú. Los textos están en `web/src/app/shared/bienvenida.component.ts`.
- **Errores que dicen qué hacer**, por ejemplo «Este trámite ya se pagó con el comprobante X. No lo cobres de nuevo».
- **Chancadora en el celular.** Los botones y campos son más grandes en pantallas chicas, y **Escanear QR** usa la cámara para abrir el retiro. Funciona en Chrome para Android. En otros navegadores se explica cómo abrir el QR con la cámara del teléfono.
- **Un color y un dibujo fijos por material**: arena en amarillo, gravilla en café, grava en gris y otros materiales en azul, en pantallas e impresiones.

#### Para el vecino (sin portal)

- **Qué llevar, con dibujitos** (🪪 cédula, 📄 papel, 💵 monto, 🧾 comprobante de Caja, 🚚 camión) en la autorización impresa, el comprobante de retiro, los correos y la página de seguimiento.
- **El correo del pago en Caja abre la página de seguimiento**, que no pide iniciar sesión. Antes abría una ficha interna que pedía clave. El QR del correo sigue siendo el que escanea el MOP.
- **Botón 🔊 Escuchar** en la página de seguimiento: lee en voz alta el paso actual, qué hacer y qué llevar, con la voz del propio teléfono.
- **Afiche para ventanilla** en `/como-funciona`: los 5 pasos con dibujos y un QR, listo para imprimir en una hoja A4. Se abre desde **Administración → ¿Cómo va?**.
- **Recordatorio por correo** cuando un trámite lleva 7 días sin avanzar (uno por cada detención), con lo que le toca hacer y qué llevar.
- **Encuesta de caritas** 🙁 😐 😀 en el correo de la entrega final y en la página de seguimiento. Solo se puede responder cuando el trámite terminó.
- **Versión en rapanui preparada.** Los textos están en `web/src/app/core/idioma.ts`, con el campo `rap` vacío. El botón para cambiar de idioma aparece solo cuando todos los textos estén traducidos.

#### Para cada oficina

- **MOP:** botón **💬 Escribir por WhatsApp** en la ficha del trámite cuando hay celular. Abre WhatsApp con el mensaje listo y el enlace de seguimiento, y la persona lo revisa antes de enviarlo. En **Nueva solicitud**, **Imprimir presupuesto (sin reservar)** imprime materiales, precios, total, camionadas y qué llevar, sin guardar nada ni apartar material.
- **Atención municipal y Tesorería:** opción **Resumen del día** en la lista. Muestra los giros o pagos registrados en un día, con total y botón **Imprimir para cuadrar**. Los giros anulados aparecen tachados y no suman.
- **Chancadora:** arriba de **Entregas**, tarjetas con cuántos vienen hoy, las cargas hechas hoy, los atrasados y cuántos vienen mañana.
- **Administración → ¿Cómo va?:** días promedio de cada paso en los últimos 90 días, cuántos trámites esperan en cada paso, el paso más lento y el resultado de la encuesta.

Reglas provisionales que requieren confirmación del MOP o de la Municipalidad: el plazo de 30 días para revisar reservas (`diasAlertaTramite`), quién deja sin efecto un giro emitido, quién autoriza la corrección de una carga, si un tercero con poder puede retirar en planta y la capacidad del camión usada para las camionadas: 7 m³ (`m3PorCamion` en el servidor y `M3_POR_CAMION` en la web), y el plazo de 7 días para el recordatorio (`diasRecordatorioTramite`). La traducción al rapanui de `web/src/app/core/idioma.ts` debe revisarla la comunidad antes de publicarse. Para consultar documentos anteriores se conserva el acceso al historial.

El personal también puede ingresar por `/acceso`. El vecino puede tramitar presencialmente sin tener cuenta en el portal. Un administrador puede vincular la ficha desde **Administración → Clientes** para que el vecino consulte sus antecedentes.

### Dashboard del MOP para la pantalla de la oficina

Antes de desplegar esta versión, selecciona `gestion_aridos` en DBeaver y ejecuta [la migración del dashboard](documentacion/migracion_dashboard_aridos.sql) como script completo, después de la migración de la encuesta. Crea cuatro tablas: costos de operación por mes, repuestos críticos, presupuesto por ítem y la configuración del dashboard. Sin esta migración, el dashboard igual muestra los 7 indicadores que salen del trámite, y los otros 4 esperan datos.

El dashboard sigue el recorrido real del trámite: el MOP entrega el memo, el vecino paga en el banco, pasa a la municipalidad y vuelve al MOP con el CIM; el MOP lo timbra y el vecino retira en la chancadora. No hay pagos en línea, por eso no muestra conciliación bancaria ni depósitos de Flow.

- **Menú Dashboard** en el MOP y en Administración. Cada cuadro hace una pregunta simple («¿Recibieron lo que pidieron?», «¿Cuánto demora el trámite?») y la responde con una cifra y un gráfico hecho con SVG y CSS, sin librerías ni imágenes. Los cuadros que esperan datos cargados a mano no ocupan espacio: se juntan en una franja «Esperan datos que se cargan a mano», con un botón para cargarlos. Al tocar un cuadro se abre el detalle con el gráfico, las cifras y de dónde sale cada una. Los datos se actualizan cada 5 minutos.
- **Pantalla del televisor** en `/pantalla#<enlace>`. Tiene fondo oscuro y letra grande para leerla a 4 o 5 metros, y se ajusta a 1920×1080, 1366×768 y 1280×720. Las láminas cambian solas (cada 20 segundos por defecto) y solo rotan las que tienen algún cuadro con datos; la grilla se acomoda a la cantidad de cuadros. Muestra la hora de la última actualización. Si se corta internet, mantiene los últimos datos y avisa «Sin conexión desde las HH:MM». Solo muestra totales: no aparecen nombres, RUT, correos ni folios.
- **Enlace de pantalla.** Lo crea Administración en **Dashboard → Pantalla**. Se muestra una sola vez, porque la base guarda solo su resumen SHA-256. Crear uno nuevo o anularlo deja sin datos al televisor anterior de inmediato. El enlace va después de `#`, así que no llega al servidor ni queda en los registros: el navegador lo envía en la cabecera `X-Pantalla`.
- **Cargar datos** (MOP y Administración):
  - Costos de operación por mes (combustible, mantención, remuneraciones, repuestos y otros).
  - Repuestos críticos (cantidad en bodega, uso al mes, días para reponerlos y si llegan en barco o avión).
  - Presupuesto por ítem y año (asignado y gastado).

  Cada cambio queda en **Historial de cambios**.

| Lámina | Cuadro | Gráfico | De dónde sale |
|---|---|---|---|
| La gente y sus trámites | ¿Recibieron lo que pidieron? | anillo | m³ autorizados ÷ m³ pedidos en las solicitudes del mes que ya tienen respuesta |
| | ¿Cuánto demora el trámite? | línea Memo → CIM timbrado → Carga | días promedio de cada tramo (banco y municipalidad; retiro en la chancadora), últimos 90 días, con el mismo cálculo de **¿Cómo va?** |
| | ¿A cuántas personas atendimos? | columnas por mes | RUT distintos que retiraron material en el año y en cada mes |
| | ¿Cuántos memos se pagaron? | barra por partes | memos del mes: pagados (CIM timbrado), esperando pago y vencidos sin pagar |
| | Pagado y aún sin retirar | barras por material | m³ y $ con CIM timbrado que siguen en la chancadora; ámbar si pasó el plazo de retiro |
| | ¿Cuánta plata entró? | barras | lo pagado con CIM timbrado en el mes frente al total de los memos entregados |
| Material y costos | ¿Para cuántos días alcanza? | barras por material | stock sin reservar ÷ salida diaria de los últimos 30 días; rojo hasta 7 días, ámbar hasta 21 |
| | ¿Cuánto cuesta producir 1 m³? | barras | costo del mes ÷ m³ producidos, frente a lo que se cobra; el subsidio es la diferencia |
| | ¿Hay repuestos en riesgo? | — | repuestos que alcanzan para menos días de los que demora reponerlos |
| | ¿Cuánto presupuesto se usó? | anillo | gastado ÷ asignado, junto a la parte del año que ya pasó |
| | ¿Cuánto se necesita el próximo año? | — | m³ autorizados en los últimos 12 meses × costo promedio por m³ |

Los pagos simulados y las órdenes anuladas no cuentan.

Reglas provisorias, editables en **Dashboard → Pantalla**:

- El año de los indicadores es el calendario (parte en enero).
- Las láminas cambian cada 20 segundos.

Los colores verde, ámbar y rojo se usan solo en reglas objetivas, como un memo vencido sin pagar, un material que se acaba o un repuesto en riesgo, y siempre van con su nombre y su cifra escritos. Los umbrales de cada meta debe definirlos el MOP.

### Módulos y perfil Estadísticas

En «Elige un módulo» y en el menú lateral los módulos se llaman **Entregas** (antes Chancadora), **Ventas** (antes MOP), **Administrador** (antes Administración) y, al final, **Estadísticas**. Las direcciones no cambian (`/chancadora`, `/mop`, `/administracion`), así que siguen sirviendo los marcadores, los enlaces de los QR y el del televisor.

- **Estadísticas** (`/estadisticas`) abre directo los indicadores del dashboard, solo para mirar: sin pestañas de carga de datos ni de pantalla, y sin el Resumen de trámites. Permite **Ver como televisor** con la propia sesión.
- Lo ven el perfil **Estadísticas (solo ver el dashboard)**, Ventas (MOP) y el Administrador. Quien tiene solo ese perfil entra directo a Estadísticas; quien tiene un perfil propio sigue entrando directo a su módulo.
- El perfil Estadísticas no ve trámites, nombres ni RUT, ni carga costos, repuestos o presupuesto: el servidor solo le responde `GET /api/dashboard`.
- Se asigna en **Administrador → Usuarios → Editar perfiles**, como cualquier otro perfil.

Antes de desplegar esta versión, selecciona `gestion_aridos` en DBeaver y ejecuta [`migracion_perfil_estadisticas_aridos.sql`](documentacion/migracion_perfil_estadisticas_aridos.sql) como script completo. Crea el perfil y cambia los nombres visibles de los perfiles de chancadora y MOP; los códigos no cambian.

### Venta directa en el MOP (canal opcional)

La activación futura de la compra directa requiere `ARIDOS_COMPRA_DIRECTA=1`. Este ajuste abre el canal en MOP y en el portal. El medio de pago se configura por separado. Los respaldos bancarios se adjuntan desde el pago en revisión si `ARIDOS_DOCUMENTOS_DIR` apunta a un volumen persistente de escritura, por ejemplo `/app/documentos-privados`.

1. En DBeaver, selecciona `gestion_aridos` y ejecuta [`migracion_venta_presencial_aridos.sql`](documentacion/migracion_venta_presencial_aridos.sql) y [`migracion_correos_copia_aridos.sql`](documentacion/migracion_correos_copia_aridos.sql) después de la migración de compra directa. Luego implementa esta versión.
2. En **MOP → Ventas**, pulsa **Venta presencial**. Registra el RUT, nombre, apellido, celular y correo del cliente. El campo de RUT admite guion y puntos, y el celular se ingresa solo con dígitos. Indica los materiales y cantidades. El sistema aplica el precio vigente de cada árido y calcula el total. El cliente puede comprar aunque todavía no tenga cuenta en el portal.
3. Con **Pago con tarjeta**, el cliente completa el pago en la pasarela configurada. Para habilitar Webpay vía Flow en el MOP, usa la configuración real de Flow y agrega `ARIDOS_FLOW_MEDIO_TARJETA` con el identificador de Webpay del comercio. Con `ARIDOS_PAGO_SIMULADO=1` se muestra la tarjeta de prueba. Consulta la [creación de órdenes de Flow](https://developers.flow.cl/docs/tutorial-basics/create-order).
4. Con **Transferencia bancaria**, selecciona la cuenta recaudadora institucional, entrega los datos al cliente y registra la fecha y referencia del depósito. Tesorería coteja la cartola y confirma el abono.
5. Al quedar confirmado el pago, el sistema encola el comprobante con QR para el cliente y la lista de **Administración → Correos de copia**. La lista inicial se toma de `ARIDOS_CORREOS_COPIA`. Los cambios guardados desde Administración se aplican a los siguientes envíos. Desde la misma **Venta presencial**, el MOP coteja la cédula, confirma la planta y la fecha de retiro, y emite e imprime el comprobante para timbrarlo. Los comprobantes ya emitidos pueden reimprimirse al consultar la venta por folio.

### Registro de clientes

Los clientes inician sesión en `/portal` para consultar los trámites vinculados a su ficha y los comprobantes anteriores. Si se habilita la compra directa, también pueden elegir materiales y comprar.

1. En Easypanel, configura `APP_BASE_URL` con el dominio HTTPS que usan los clientes y `ARIDOS_REGISTRO_PUBLICO=1`. El modo `directo` es el predeterminado y utiliza las tablas del flujo comercial.
2. En `/portal`, el cliente elige crear una cuenta y escribe su nombre, correo y contraseña. La cuenta y su ficha se guardan al enviar el formulario y puede iniciar sesión de inmediato.
3. Para vincular **Compras anteriores**, un administrador verifica a quién pertenece la ficha desde **Administración → Clientes**. La vinculación queda disponible para cuentas habilitadas por el personal o confirmadas mediante enlace.

Para solicitar confirmación por correo a los nuevos clientes, cambia `ARIDOS_REGISTRO_MODO` a `correo`. Aplica `documentacion/migracion_registro_publico.sql` y configura `ARIDOS_SMTP_HOST`, `ARIDOS_SMTP_USUARIO`, `ARIDOS_SMTP_CLAVE` y `ARIDOS_SMTP_REMITENTE`. Usa `ARIDOS_SMTP_PUERTO=587` con `ARIDOS_SMTP_TLS=starttls`, o `465` con `implicito`, según el proveedor. El enlace vence a los 30 minutos.

### Puesta en marcha de la compra directa con Flow

- Habilita `ARIDOS_COMPRA_DIRECTA=1` únicamente cuando se abra este canal. Mantén `ARIDOS_PAGO_SIMULADO=0` para cobrar con tarjeta real.
- En DBeaver selecciona la base de operación y ejecuta [`migracion_compra_directa_aridos.sql`](documentacion/migracion_compra_directa_aridos.sql) después de la migración del flujo de áridos. Puedes volver a ejecutar el script sobre la misma base.
- Configura `FLOW_AMBIENTE=produccion`, `FLOW_API_KEY`, `FLOW_SECRET_KEY` y `APP_BASE_URL` con el dominio HTTPS de la aplicación. Para ensayar con la pasarela usa `FLOW_AMBIENTE=sandbox`, un ambiente de desarrollo con HTTPS y credenciales de sandbox.
- Configura una cuenta recaudadora activa habilitada para Flow. Si hay varias, indica el código de la cuenta del portal en `ARIDOS_CUENTA_FLOW`. Configura el remitente con `ARIDOS_SMTP_*` y las copias institucionales en **Administración → Correos de copia** o en el valor inicial de `ARIDOS_CORREOS_COPIA` separado por comas. El correo de compra real se dirige al comprador y a las copias configuradas.
- Flow usa `POST /api/flow/confirmacion` para notificar y `POST /api/flow/retorno` para volver a **Mis compras** o **Venta presencial** según el origen. Al confirmar el pago se habilita la ficha con QR y el comprobante PDF, y se encola el correo. El MOP valida la identidad antes de autorizar y reservar el retiro. Revisa la [confirmación de órdenes de Flow](https://developers.flow.cl/docs/tutorial-basics/order-confirmation).
- El cliente siempre entra a **Comprar áridos** y consulta el estado en **Mis compras**. Cuando el pago en línea está pendiente de configuración, el portal muestra las tarifas y el historial, e indica que el botón de pago aún no está disponible.

### Tarjeta simulada en `gestion_aridos`

La tarjeta de ensayo aprueba la compra en el portal. El comprobante, el QR, la validación del MOP y las entregas usan los mismos registros y actualizan el stock de la planta. Los pesos de una tarjeta de prueba se excluyen de la recaudación. Si corresponde recuperar existencias después del ensayo, registra el ajuste y su motivo en inventario.

1. En DBeaver selecciona `gestion_aridos` y ejecuta completo [`migracion_compra_directa_aridos.sql`](documentacion/migracion_compra_directa_aridos.sql) una vez. Mientras el simulador esté activo, todos los clientes autenticados con cuenta activa pueden usar la tarjeta de prueba, incluidas las cuentas nuevas.

2. En EasyPanel conserva el `DATABASE_DSN` que apunta a `gestion_aridos`. Agrega estas variables y vuelve a implementar la aplicación. Configura `APP_BASE_URL` con el dominio HTTPS que abre el QR. La clave de aplicación Gmail se guarda en el entorno del servicio.

```dotenv
ARIDOS_MODO_PRUEBAS=0
ARIDOS_COMPRA_DIRECTA=1
ARIDOS_PAGO_SIMULADO=1
GMAIL_USER=remitente@gmail.com
GMAIL_PASSWORD=CLAVE_DE_APLICACION_GMAIL
ARIDOS_CORREOS_COPIA=destino1@example.com,destino2@example.com
```

3. Inicia sesión como cliente y pulsa **Ir al pago de prueba**. El correo con PDF y QR se dirige al cliente autenticado con las copias configuradas. Después pueden validar el retiro en el MOP y completar una o varias entregas en la planta. Al volver a `ARIDOS_PAGO_SIMULADO=0` se cierra la tarjeta de prueba para compras nuevas y siguen disponibles los retiros ya registrados.

### Ensayo en base separada

1. Desde la carpeta del proyecto ejecuta `powershell -NoProfile -File .\documentacion\preparar_base_pruebas.ps1`. Abre `tmp/base_pruebas_aridos.sql` en DBeaver y ejecútalo como script completo sobre tu conexión MySQL. Crea `gestion_aridos_pruebas` y aplica las migraciones en orden. Puedes volver a ejecutar el script para actualizar esa base.
2. En el servicio de EasyPanel para el ensayo, usa las variables de abajo y conserva una cuenta de administrador y un `APP_AUTH_SECRET` propios del ambiente. El dominio en `APP_BASE_URL` debe abrir para quienes reciban el QR. Gmail recibe los mensajes por SMTP con STARTTLS. Si falta la configuración de correo, los avisos quedan pendientes y la ficha sigue disponible en la aplicación.
3. Con la cuenta administradora, registra la planta, el stock inicial, el chofer y el vehículo de prueba. En **Administración → Precios**, define el precio en pesos por m³. Para recorrer las pantallas con cada perfil, crea una cuenta MOP y una cuenta de operador con la planta de ensayo asignada.
4. En el portal, **Comprar áridos** muestra las tarifas y calcula el total al ingresar las cantidades. Ingresa el RUT ficticio `1-9` y pulsa **Ir al pago de prueba**. Revisa el total y la tarjeta ficticia en la pantalla de pago y confirma. El sistema pone en cola el correo con el PDF y el QR. **Mis compras** muestra el siguiente paso.
5. En el MOP, coteja el RUT, selecciona la planta y la fecha de retiro, y emite e imprime el comprobante. Aplica el timbre seco al papel. La emisión asigna el retiro y reserva el material. El mismo folio se usa para reimprimir.
6. En la planta, abre la ficha, verifica el comprobante y registra el volumen cargado. Si la entrega se anotó durante una caída, ingresa su fecha efectiva y la referencia local. El historial muestra cada entrega, el operador y el volumen que queda pendiente.

```dotenv
APP_ENV=production
APP_BASE_URL=https://dominio-de-ensayo.example
ARIDOS_MODO_PRUEBAS=1
ARIDOS_COMPRA_DIRECTA=1
DATABASE_DSN=usuario_ensayo:clave@tcp(host_mysql:3306)/gestion_aridos_pruebas?parseTime=true&loc=UTC&charset=utf8mb4
ARIDOS_REGISTRO_PUBLICO=1
ARIDOS_REGISTRO_MODO=directo
GMAIL_USER=remitente@gmail.com
GMAIL_PASSWORD=clave_de_aplicacion
ARIDOS_CORREOS_PRUEBA=destino1@example.com,destino2@example.com
```

El modo de pruebas usa su propia base, procesa solo tarjeta ficticia y dirige los correos a los dos destinatarios configurados. Deja vacías las variables `FLOW_*` en ese servicio. En DBeaver, `enviado_en` en `correos_compra_aridos` indica cuándo aceptó el correo el servidor SMTP.

Las pruebas de integración crean datos ficticios. Ejecuta `go test ./...` con `ARIDOS_TEST_DSN` sólo contra un MySQL desechable que tenga aplicados `base_de_datos.sql`, `migracion_flujo_aridos_rapa_nui.sql` y `migracion_registro_publico.sql`.

Copia `.env.example` como `.env` y reemplaza todos los valores que comienzan con `CAMBIAR_`. El archivo `.env` está excluido de Git y nunca debe subirse.

| Variable | Obligatoria | Descripción |
|---|---:|---|
| `DATABASE_DSN` | Sí | Conexión MySQL en formato del controlador Go: `usuario:clave@tcp(host:3306)/gestion_aridos?charset=utf8mb4&parseTime=true&loc=UTC`. |
| `APP_ADMIN_USER` | Sí | Nombre de acceso del administrador. Se valida desde el entorno y se usa para identificar sus operaciones en la auditoría de MySQL. |
| `APP_ADMIN_PASSWORD` | Sí | Clave larga y única del administrador, validada desde el entorno. |
| `APP_AUTH_SECRET` | Sí | Secreto aleatorio para proteger la autenticación; usa como mínimo 32 bytes. |
| `APP_ENV` | No | `development` en local o `production` en Easypanel. En producción habilita las protecciones de cookie correspondientes. |
| `APP_BASE_URL` | No | URL pública de la aplicación, por ejemplo `https://aridos.ejemplo.cl`. |
| `PORT` | No | Puerto HTTP; por defecto `8080`. |
| `CLIENT_DIR` | No | Carpeta del Angular compilado; por defecto `ClientApp`. En Docker es `/app/ClientApp`. |
| `SESSION_DURATION` | No | Duración de la sesión con sintaxis Go, por ejemplo `12h`. |

> La API lee variables de entorno. Un archivo `.env` no se carga automáticamente al ejecutar `go run`; expórtalo en tu terminal o configura esas variables en el IDE. Docker y Easypanel sí permiten cargarlas directamente.

## 3. Desarrollo local

Primero inicia la API con sus variables de entorno. En PowerShell:

```powershell
$env:APP_ENV = 'development'
$env:DATABASE_DSN = 'usuario_aridos:clave@tcp(localhost:3306)/gestion_aridos?charset=utf8mb4&parseTime=true&loc=UTC'
$env:APP_ADMIN_USER = 'admin'
$env:APP_ADMIN_PASSWORD = 'una-clave-local-larga'
$env:APP_AUTH_SECRET = 'un-secreto-local-de-al-menos-32-bytes'
$env:PORT = '8080'
go run ./cmd/api
```

En otra terminal inicia Angular:

```powershell
Set-Location web
npm ci
npm start
```

Abre `http://localhost:4200`. El servidor de desarrollo redirige `/api` a `http://localhost:8080` mediante `web/proxy.conf.json`.

## 4. Pruebas y compilación local

```powershell
go test ./...

Set-Location web
npm ci
npm run typecheck
npm run build
Set-Location ..

go build -trimpath -o aridos-api.exe ./cmd/api
```

`npm run build` recrea `ClientApp`. Esa carpeta se conserva en el repositorio para que el binario Go también pueda ejecutarse fuera de Docker; el Dockerfile siempre vuelve a compilarla desde `web`.

El listado de Solicitudes utiliza `primeng/scroller` de PrimeNG 21.1.10 (MIT). Esta edición declara Angular 21 como dependencia compatible. Los `overrides` de `web/package.json` se limitan a esa versión de PrimeNG y permiten resolverla con Angular 22.3, versión usada por la aplicación.

Para ejecutar el binario local, define las variables anteriores y luego usa:

```powershell
./aridos-api.exe
```

La comprobación de salud está disponible en `GET /api/health`.

## 5. Docker

Construye y ejecuta la imagen desde la raíz del repositorio:

```bash
docker build -t gestion-aridos:local .
docker run --rm --name gestion-aridos -p 8080:8080 --env-file .env gestion-aridos:local
```

Abre `http://localhost:8080` y comprueba `http://localhost:8080/api/health`.

El Dockerfile usa varias etapas: instala dependencias y compila Angular, compila un binario Go estático y copia únicamente el binario y `ClientApp` a una imagen Alpine. El proceso final se ejecuta con el usuario sin privilegios `aridos` y escucha en el puerto `8080`.

Si MySQL se ejecuta en tu equipo y la aplicación está dentro de Docker, `localhost` apunta al contenedor. En Windows o macOS usa `host.docker.internal` como host en `DATABASE_DSN`; en una red Docker usa el nombre del servicio MySQL.

## 6. Despliegue en Easypanel / Hostinger

Configura el servicio así:

| Opción | Valor |
|---|---|
| Repositorio | `mcaro77777/aridos` |
| Rama | `main` |
| Ruta de compilación | `/` |
| Método | Dockerfile del repositorio |
| Puerto interno | `8080` |
| Ruta de salud | `/api/health` |

En la sección de entorno agrega `DATABASE_DSN`, `APP_ADMIN_USER`, `APP_ADMIN_PASSWORD`, `APP_AUTH_SECRET`, `APP_ENV=production`, `APP_BASE_URL=https://tu-dominio` y, si se desea cambiar, `SESSION_DURATION`. `PORT=8080` y `CLIENT_DIR=/app/ClientApp` ya están definidos de forma segura en la imagen.

Para `DATABASE_DSN`, usa el nombre interno del servicio MySQL de Easypanel, no la IP pública ni `localhost`. La aplicación y MySQL deben compartir la misma red. No es necesario publicar el puerto `3306` a Internet.

Después de asociar el dominio y HTTPS, vuelve a desplegar si cambiaste `APP_BASE_URL`. Verifica primero `/api/health` y luego inicia sesión en la aplicación.

## Seguridad de despliegue

- Genera `APP_AUTH_SECRET` con un generador criptográfico y no lo reutilices en otros sistemas. Por ejemplo: `openssl rand -base64 48`.
- Usa claves distintas para MySQL y el administrador de la aplicación.
- Guarda secretos únicamente en las variables protegidas de Easypanel; no los escribas en el Dockerfile, en Git ni en capturas.
- Mantén MySQL accesible solo por la red interna y habilita copias de seguridad periódicas.
- Define credenciales administrativas definitivas antes de entregar acceso y usa siempre HTTPS en producción.
- El Excel original, proyectos de referencia, dependencias y archivos `.env` están excluidos tanto del repositorio como del contexto de Docker.
