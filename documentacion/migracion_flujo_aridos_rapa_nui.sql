-- Migración del flujo de venta de áridos de Rapa Nui.
-- MySQL 8.0.16+. En DBeaver ejecutar como script completo.
-- Requisito: esquema documentacion/base_de_datos.sql ya instalado.
-- Ejecutar en una copia de ensayo antes de aplicar en producción.
-- Las operaciones DDL de MySQL confirman por separado. Si falla una,
-- corregir la causa y reejecutar esta migración sin borrar las tablas creadas.
-- La API debe aplicar los permisos, transiciones y bloqueos descritos al final.

USE gestion_aridos;
SET NAMES utf8mb4;
SET time_zone = '+00:00';

CREATE TABLE IF NOT EXISTS roles (
    codigo VARCHAR(32) PRIMARY KEY,
    nombre VARCHAR(100) NOT NULL
);

CREATE TABLE IF NOT EXISTS usuarios (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    correo VARCHAR(254) NOT NULL UNIQUE,
    nombre VARCHAR(255) NOT NULL,
    clave_hash VARCHAR(255) NOT NULL COMMENT 'Hash generado por Go',
    activo BOOLEAN NOT NULL DEFAULT TRUE,
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    CHECK (activo IN (0,1))
);

CREATE TABLE IF NOT EXISTS usuarios_roles (
    usuario_id BIGINT UNSIGNED NOT NULL,
    rol_codigo VARCHAR(32) NOT NULL,
    PRIMARY KEY (usuario_id, rol_codigo),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id),
    FOREIGN KEY (rol_codigo) REFERENCES roles(codigo)
);

CREATE TABLE IF NOT EXISTS usuarios_solicitantes (
    usuario_id BIGINT UNSIGNED NOT NULL,
    solicitante_id BIGINT UNSIGNED NOT NULL,
    vinculado_por BIGINT UNSIGNED NOT NULL,
    vinculado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (usuario_id, solicitante_id),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id),
    FOREIGN KEY (solicitante_id) REFERENCES solicitantes(id),
    FOREIGN KEY (vinculado_por) REFERENCES usuarios(id)
);

CREATE TABLE IF NOT EXISTS sesiones_usuarios (
    token_hash BINARY(32) PRIMARY KEY,
    usuario_id BIGINT UNSIGNED NOT NULL,
    expira_en DATETIME(3) NOT NULL,
    revocada_en DATETIME(3),
    INDEX ix_sesiones_expiracion (expira_en),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id)
);

CREATE TABLE IF NOT EXISTS invitaciones_usuarios (
    token_hash BINARY(32) PRIMARY KEY,
    correo VARCHAR(254) NOT NULL,
    rol_codigo VARCHAR(32) NOT NULL,
    solicitante_id BIGINT UNSIGNED,
    invitado_por BIGINT UNSIGNED NOT NULL,
    expira_en DATETIME(3) NOT NULL,
    utilizada_en DATETIME(3),
    FOREIGN KEY (rol_codigo) REFERENCES roles(codigo),
    FOREIGN KEY (solicitante_id) REFERENCES solicitantes(id),
    FOREIGN KEY (invitado_por) REFERENCES usuarios(id)
);

CREATE TABLE IF NOT EXISTS plantas (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    codigo VARCHAR(32) NOT NULL UNIQUE,
    nombre VARCHAR(160) NOT NULL,
    ubicacion VARCHAR(255),
    activa BOOLEAN NOT NULL DEFAULT TRUE,
    CHECK (activa IN (0,1))
);

CREATE TABLE IF NOT EXISTS usuarios_plantas (
    usuario_id BIGINT UNSIGNED NOT NULL,
    planta_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (usuario_id, planta_id),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id),
    FOREIGN KEY (planta_id) REFERENCES plantas(id)
);

-- Pedido previo a la compra. Las solicitudes CIM históricas siguen en solicitudes.
CREATE TABLE IF NOT EXISTS pedidos_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    solicitante_id BIGINT UNSIGNED NOT NULL,
    origen ENUM('portal','ventanilla') NOT NULL,
    estado ENUM('recibido','en_revision','cotizado','cerrado','cancelado')
        NOT NULL DEFAULT 'recibido',
    contacto VARCHAR(254),
    observaciones TEXT,
    creado_por BIGINT UNSIGNED NOT NULL,
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX ix_pedidos_cliente (solicitante_id, creado_en),
    INDEX ix_pedidos_estado (estado, creado_en),
    FOREIGN KEY (solicitante_id) REFERENCES solicitantes(id),
    FOREIGN KEY (creado_por) REFERENCES usuarios(id)
);

CREATE TABLE IF NOT EXISTS pedidos_aridos_materiales (
    pedido_id BIGINT UNSIGNED NOT NULL,
    material_id BIGINT UNSIGNED NOT NULL,
    cantidad_m3 DECIMAL(12,3) NOT NULL,
    PRIMARY KEY (pedido_id, material_id),
    FOREIGN KEY (pedido_id) REFERENCES pedidos_aridos(id),
    FOREIGN KEY (material_id) REFERENCES materiales(id),
    CHECK (cantidad_m3 > 0)
);

CREATE TABLE IF NOT EXISTS cotizaciones_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    pedido_id BIGINT UNSIGNED NOT NULL,
    folio VARCHAR(64) NOT NULL UNIQUE,
    estado ENUM('borrador','emitida','aceptada','rechazada','vencida','anulada')
        NOT NULL DEFAULT 'borrador',
    emitida_en DATETIME(3),
    vence_en DATETIME(3),
    aceptada_en DATETIME(3),
    aceptada_por BIGINT UNSIGNED,
    emitida_por BIGINT UNSIGNED NOT NULL,
    observaciones TEXT,
    INDEX ix_cotizaciones_pedido (pedido_id, estado),
    FOREIGN KEY (pedido_id) REFERENCES pedidos_aridos(id),
    FOREIGN KEY (emitida_por) REFERENCES usuarios(id),
    FOREIGN KEY (aceptada_por) REFERENCES usuarios(id),
    CHECK (vence_en IS NULL OR emitida_en IS NULL OR vence_en >= emitida_en)
);

CREATE TABLE IF NOT EXISTS cotizaciones_aridos_materiales (
    cotizacion_id BIGINT UNSIGNED NOT NULL,
    material_id BIGINT UNSIGNED NOT NULL,
    cantidad_m3 DECIMAL(12,3) NOT NULL,
    precio_unitario_clp BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (cotizacion_id, material_id),
    FOREIGN KEY (cotizacion_id) REFERENCES cotizaciones_aridos(id),
    FOREIGN KEY (material_id) REFERENCES materiales(id),
    CHECK (cantidad_m3 > 0 AND precio_unitario_clp > 0)
);

-- Datos institucionales autorizados. Las credenciales Flow quedan en Go/Easypanel.
CREATE TABLE IF NOT EXISTS cuentas_recaudadoras (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    codigo VARCHAR(32) NOT NULL UNIQUE,
    titular VARCHAR(160) NOT NULL,
    rut_titular VARCHAR(16),
    banco VARCHAR(120) NOT NULL,
    tipo_cuenta VARCHAR(60) NOT NULL,
    numero_cuenta VARCHAR(64) NOT NULL,
    admite_flow BOOLEAN NOT NULL DEFAULT FALSE,
    activa BOOLEAN NOT NULL DEFAULT FALSE,
    CHECK (admite_flow IN (0,1) AND activa IN (0,1))
);

-- Una orden por cotización aceptada. solicitud_id enlaza la compra operativa
-- con los saldos y entregas ya usados por la aplicación actual.
CREATE TABLE IF NOT EXISTS ordenes_pago_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    folio VARCHAR(64) NOT NULL UNIQUE,
    cotizacion_id BIGINT UNSIGNED NOT NULL UNIQUE,
    solicitud_id BIGINT UNSIGNED UNIQUE,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    monto_clp BIGINT UNSIGNED NOT NULL,
    instrucciones_pago TEXT NOT NULL,
    estado ENUM('emitida','vencida','anulada','cerrada') NOT NULL DEFAULT 'emitida',
    emitida_por BIGINT UNSIGNED NOT NULL,
    emitida_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    vence_en DATETIME(3),
    INDEX ix_ordenes_periodo (emitida_en, estado),
    UNIQUE KEY uq_orden_cuenta (id, cuenta_recaudadora_id),
    FOREIGN KEY (cotizacion_id) REFERENCES cotizaciones_aridos(id),
    FOREIGN KEY (solicitud_id) REFERENCES solicitudes(id),
    FOREIGN KEY (cuenta_recaudadora_id) REFERENCES cuentas_recaudadoras(id),
    FOREIGN KEY (emitida_por) REFERENCES usuarios(id),
    CHECK (monto_clp > 0),
    CHECK (vence_en IS NULL OR vence_en >= emitida_en)
);

CREATE TABLE IF NOT EXISTS pagos_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    orden_id BIGINT UNSIGNED NOT NULL,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    canal ENUM('banco','flow','caja_municipal') NOT NULL,
    medio VARCHAR(40) COMMENT 'Deposito, transferencia, Webpay u otro medio verificado',
    estado ENUM('pendiente','en_revision','confirmado','rechazado','anulado')
        NOT NULL DEFAULT 'pendiente',
    monto_clp BIGINT UNSIGNED NOT NULL,
    folio_cobro VARCHAR(100) UNIQUE,
    orden_flow VARCHAR(100) UNIQUE,
    referencia_caja VARCHAR(100),
    pagado_en DATETIME(3),
    confirmado_en DATETIME(3),
    confirmado_por BIGINT UNSIGNED,
    creado_por BIGINT UNSIGNED NOT NULL,
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    observaciones TEXT,
    INDEX ix_pagos_orden (orden_id, estado),
    INDEX ix_pagos_periodo (pagado_en, estado),
    UNIQUE KEY uq_pago_caja (cuenta_recaudadora_id, referencia_caja),
    UNIQUE KEY uq_pago_cuenta (id, cuenta_recaudadora_id),
    FOREIGN KEY (orden_id, cuenta_recaudadora_id)
        REFERENCES ordenes_pago_aridos(id, cuenta_recaudadora_id),
    FOREIGN KEY (confirmado_por) REFERENCES usuarios(id),
    FOREIGN KEY (creado_por) REFERENCES usuarios(id),
    CHECK (monto_clp > 0),
    CHECK (canal <> 'flow' OR folio_cobro IS NOT NULL),
    CHECK (orden_flow IS NULL OR canal = 'flow'),
    CHECK (estado <> 'confirmado' OR (
        confirmado_en IS NOT NULL AND pagado_en IS NOT NULL
        AND (canal = 'flow' OR confirmado_por IS NOT NULL)
        AND (canal <> 'flow' OR orden_flow IS NOT NULL)
        AND (canal <> 'caja_municipal' OR referencia_caja IS NOT NULL)))
);

CREATE TABLE IF NOT EXISTS devoluciones_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    pago_id BIGINT UNSIGNED NOT NULL,
    monto_clp BIGINT UNSIGNED NOT NULL,
    estado ENUM('solicitada','confirmada','rechazada') NOT NULL DEFAULT 'solicitada',
    referencia_externa VARCHAR(100),
    motivo VARCHAR(255) NOT NULL,
    registrada_por BIGINT UNSIGNED NOT NULL,
    creada_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    confirmada_en DATETIME(3),
    UNIQUE KEY uq_devolucion_referencia (pago_id, referencia_externa),
    INDEX ix_devoluciones_periodo (confirmada_en, estado),
    FOREIGN KEY (pago_id) REFERENCES pagos_aridos(id),
    FOREIGN KEY (registrada_por) REFERENCES usuarios(id),
    CHECK (monto_clp > 0),
    CHECK (estado <> 'confirmada' OR confirmada_en IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS documentos_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    cotizacion_id BIGINT UNSIGNED,
    orden_id BIGINT UNSIGNED,
    pago_id BIGINT UNSIGNED,
    tipo ENUM('cotizacion','orden_pago','comprobante','memo','cea','otro') NOT NULL,
    folio_documento VARCHAR(100),
    clave_archivo VARCHAR(255) NOT NULL UNIQUE COMMENT 'Clave en almacenamiento privado',
    nombre_archivo VARCHAR(255) NOT NULL,
    tipo_mime VARCHAR(100) NOT NULL,
    visible_cliente BOOLEAN NOT NULL DEFAULT FALSE,
    creado_por BIGINT UNSIGNED NOT NULL,
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    FOREIGN KEY (cotizacion_id) REFERENCES cotizaciones_aridos(id),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    FOREIGN KEY (pago_id) REFERENCES pagos_aridos(id),
    FOREIGN KEY (creado_por) REFERENCES usuarios(id),
    CHECK ((cotizacion_id IS NOT NULL) + (orden_id IS NOT NULL)
        + (pago_id IS NOT NULL) = 1),
    CHECK (visible_cliente IN (0,1))
);

-- Una fila por planta y material. La API bloquea esta fila para mover stock.
CREATE TABLE IF NOT EXISTS inventario_aridos (
    planta_id BIGINT UNSIGNED NOT NULL,
    material_id BIGINT UNSIGNED NOT NULL,
    fisico_m3 DECIMAL(14,3) NOT NULL DEFAULT 0,
    reservado_m3 DECIMAL(14,3) NOT NULL DEFAULT 0,
    actualizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3)
        ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (planta_id, material_id),
    FOREIGN KEY (planta_id) REFERENCES plantas(id),
    FOREIGN KEY (material_id) REFERENCES materiales(id),
    CHECK (reservado_m3 >= 0 AND fisico_m3 >= reservado_m3)
);

CREATE TABLE IF NOT EXISTS retiros_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    orden_id BIGINT UNSIGNED NOT NULL UNIQUE,
    autorizado_por BIGINT UNSIGNED NOT NULL,
    autorizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    estado ENUM('autorizado','cerrado','revocado') NOT NULL DEFAULT 'autorizado',
    cerrado_en DATETIME(3),
    motivo_revocacion VARCHAR(255),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    FOREIGN KEY (autorizado_por) REFERENCES usuarios(id)
);

CREATE TABLE IF NOT EXISTS reservas_aridos (
    retiro_id BIGINT UNSIGNED NOT NULL,
    planta_id BIGINT UNSIGNED NOT NULL,
    material_id BIGINT UNSIGNED NOT NULL,
    cantidad_m3 DECIMAL(12,3) NOT NULL,
    entregado_m3 DECIMAL(12,3) NOT NULL DEFAULT 0,
    liberado_m3 DECIMAL(12,3) NOT NULL DEFAULT 0,
    PRIMARY KEY (retiro_id, planta_id, material_id),
    FOREIGN KEY (retiro_id) REFERENCES retiros_aridos(id),
    FOREIGN KEY (planta_id, material_id) REFERENCES inventario_aridos(planta_id, material_id),
    CHECK (cantidad_m3 > 0 AND entregado_m3 >= 0 AND liberado_m3 >= 0
        AND entregado_m3 + liberado_m3 <= cantidad_m3)
);

-- Una coordinación por viaje. La entrega efectiva queda en las tablas existentes.
CREATE TABLE IF NOT EXISTS viajes_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    retiro_id BIGINT UNSIGNED NOT NULL,
    planta_id BIGINT UNSIGNED NOT NULL,
    entrega_id BIGINT UNSIGNED UNIQUE,
    programado_para DATETIME(3),
    estado ENUM('por_coordinar','programado','despachado','cancelado')
        NOT NULL DEFAULT 'por_coordinar',
    observaciones TEXT,
    coordinado_por BIGINT UNSIGNED NOT NULL,
    registrado_por BIGINT UNSIGNED,
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_viaje_planta_retiro (id, planta_id, retiro_id),
    INDEX ix_viajes_agenda (planta_id, estado, programado_para),
    FOREIGN KEY (retiro_id) REFERENCES retiros_aridos(id),
    FOREIGN KEY (planta_id) REFERENCES plantas(id),
    FOREIGN KEY (entrega_id) REFERENCES entregas(id),
    FOREIGN KEY (coordinado_por) REFERENCES usuarios(id),
    FOREIGN KEY (registrado_por) REFERENCES usuarios(id),
    CHECK (estado <> 'programado' OR programado_para IS NOT NULL),
    CHECK (estado <> 'despachado' OR (entrega_id IS NOT NULL AND registrado_por IS NOT NULL))
);

-- Historial auditable. Los saldos y los movimientos se actualizan juntos.
CREATE TABLE IF NOT EXISTS movimientos_inventario_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    operacion VARCHAR(100) NOT NULL UNIQUE COMMENT 'Identificador para reintentos de Go',
    planta_id BIGINT UNSIGNED NOT NULL,
    material_id BIGINT UNSIGNED NOT NULL,
    retiro_id BIGINT UNSIGNED,
    viaje_id BIGINT UNSIGNED,
    tipo ENUM('inicial','produccion','ingreso','ajuste','reserva','liberacion','despacho','reversa')
        NOT NULL,
    inicial_unico TINYINT GENERATED ALWAYS AS (CASE WHEN tipo = 'inicial' THEN 1 END) STORED,
    cambio_fisico_m3 DECIMAL(12,3) NOT NULL DEFAULT 0,
    cambio_reservado_m3 DECIMAL(12,3) NOT NULL DEFAULT 0,
    motivo VARCHAR(255) NOT NULL,
    fecha_operativa DATE NOT NULL,
    registrado_por BIGINT UNSIGNED NOT NULL,
    registrado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_inventario_inicio (planta_id, material_id, inicial_unico),
    UNIQUE KEY uq_inventario_despacho (viaje_id, material_id, tipo),
    INDEX ix_inventario_periodo (planta_id, material_id, fecha_operativa),
    FOREIGN KEY (planta_id, material_id) REFERENCES inventario_aridos(planta_id, material_id),
    FOREIGN KEY (retiro_id, planta_id, material_id)
        REFERENCES reservas_aridos(retiro_id, planta_id, material_id),
    FOREIGN KEY (viaje_id, planta_id, retiro_id)
        REFERENCES viajes_aridos(id, planta_id, retiro_id),
    FOREIGN KEY (registrado_por) REFERENCES usuarios(id),
    CHECK (
        (tipo = 'inicial' AND cambio_fisico_m3 >= 0 AND cambio_reservado_m3 = 0)
        OR (tipo IN ('produccion','ingreso') AND cambio_fisico_m3 > 0 AND cambio_reservado_m3 = 0)
        OR (tipo = 'ajuste' AND cambio_fisico_m3 <> 0 AND cambio_reservado_m3 = 0)
        OR (tipo = 'reserva' AND cambio_fisico_m3 = 0 AND cambio_reservado_m3 > 0)
        OR (tipo = 'liberacion' AND cambio_fisico_m3 = 0 AND cambio_reservado_m3 < 0)
        OR (tipo = 'despacho' AND cambio_fisico_m3 < 0 AND cambio_fisico_m3 = cambio_reservado_m3)
        OR (tipo = 'reversa' AND cambio_fisico_m3 > 0 AND cambio_fisico_m3 = cambio_reservado_m3)
    ),
    CHECK (
        (tipo IN ('inicial','produccion','ingreso','ajuste') AND retiro_id IS NULL AND viaje_id IS NULL)
        OR (tipo IN ('reserva','liberacion') AND retiro_id IS NOT NULL AND viaje_id IS NULL)
        OR (tipo IN ('despacho','reversa') AND retiro_id IS NOT NULL AND viaje_id IS NOT NULL)
    )
);

-- Una fila es un movimiento de la cartola. Una liquidación puede agrupar varios pagos.
CREATE TABLE IF NOT EXISTS abonos_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    origen ENUM('banco','flow','caja_municipal') NOT NULL,
    referencia_bancaria VARCHAR(120) NOT NULL,
    folio_liquidacion VARCHAR(120),
    fecha_abono DATE NOT NULL,
    monto_neto_clp BIGINT UNSIGNED NOT NULL,
    estado ENUM('pendiente','con_diferencia','conciliado') NOT NULL DEFAULT 'pendiente',
    conciliado_por BIGINT UNSIGNED,
    conciliado_en DATETIME(3),
    observaciones TEXT,
    UNIQUE KEY uq_movimiento_bancario (cuenta_recaudadora_id, referencia_bancaria),
    UNIQUE KEY uq_abono_cuenta (id, cuenta_recaudadora_id),
    INDEX ix_abonos_periodo (fecha_abono, estado),
    FOREIGN KEY (cuenta_recaudadora_id) REFERENCES cuentas_recaudadoras(id),
    FOREIGN KEY (conciliado_por) REFERENCES usuarios(id),
    CHECK (estado <> 'conciliado' OR (conciliado_por IS NOT NULL AND conciliado_en IS NOT NULL))
);

CREATE TABLE IF NOT EXISTS abonos_aridos_pagos (
    abono_id BIGINT UNSIGNED NOT NULL,
    pago_id BIGINT UNSIGNED NOT NULL UNIQUE,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    bruto_clp BIGINT UNSIGNED NOT NULL,
    comision_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ajuste_clp BIGINT NOT NULL DEFAULT 0,
    motivo_ajuste VARCHAR(255),
    PRIMARY KEY (abono_id, pago_id),
    FOREIGN KEY (abono_id, cuenta_recaudadora_id) REFERENCES abonos_aridos(id, cuenta_recaudadora_id),
    FOREIGN KEY (pago_id, cuenta_recaudadora_id) REFERENCES pagos_aridos(id, cuenta_recaudadora_id),
    CHECK (bruto_clp > 0 AND comision_clp <= bruto_clp),
    CHECK (ajuste_clp = 0 OR motivo_ajuste IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS rendiciones_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    folio VARCHAR(64) NOT NULL UNIQUE,
    periodo_desde DATE NOT NULL,
    periodo_hasta DATE NOT NULL,
    estado ENUM('borrador','emitida','observada','revisada','anulada') NOT NULL DEFAULT 'borrador',
    preparado_por BIGINT UNSIGNED NOT NULL,
    preparado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    emitido_en DATETIME(3),
    revisado_por BIGINT UNSIGNED,
    revisado_en DATETIME(3),
    observaciones TEXT,
    UNIQUE KEY uq_rendicion_cuenta (id, cuenta_recaudadora_id),
    INDEX ix_rendiciones_periodo (periodo_desde, periodo_hasta, estado),
    FOREIGN KEY (cuenta_recaudadora_id) REFERENCES cuentas_recaudadoras(id),
    FOREIGN KEY (preparado_por) REFERENCES usuarios(id),
    FOREIGN KEY (revisado_por) REFERENCES usuarios(id),
    CHECK (periodo_hasta >= periodo_desde)
);

CREATE TABLE IF NOT EXISTS rendiciones_aridos_abonos (
    rendicion_id BIGINT UNSIGNED NOT NULL,
    abono_id BIGINT UNSIGNED NOT NULL UNIQUE,
    cuenta_recaudadora_id BIGINT UNSIGNED NOT NULL,
    PRIMARY KEY (rendicion_id, abono_id),
    FOREIGN KEY (rendicion_id, cuenta_recaudadora_id)
        REFERENCES rendiciones_aridos(id, cuenta_recaudadora_id),
    FOREIGN KEY (abono_id, cuenta_recaudadora_id)
        REFERENCES abonos_aridos(id, cuenta_recaudadora_id)
);

CREATE TABLE IF NOT EXISTS auditoria_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    usuario_id BIGINT UNSIGNED COMMENT 'NULL para acciones verificadas del sistema',
    origen ENUM('usuario','sistema','flow') NOT NULL,
    entidad VARCHAR(48) NOT NULL,
    entidad_id BIGINT UNSIGNED NOT NULL,
    accion VARCHAR(48) NOT NULL,
    detalle JSON COMMENT 'Excluir credenciales, datos de tarjeta y tokens',
    ocurrido_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX ix_auditoria_entidad (entidad, entidad_id, ocurrido_en),
    INDEX ix_auditoria_usuario (usuario_id, ocurrido_en),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id),
    CHECK (origen <> 'usuario' OR usuario_id IS NOT NULL)
);

INSERT INTO roles(codigo, nombre)
VALUES ('cliente','Cliente'),
       ('atencion_municipal','Atención municipal'),
       ('tesoreria','Tesorería municipal'),
       ('operador_chancadora','Operador de chancadora'),
       ('mop','MOP y control de gestión'),
       ('administrador','Administrador del sistema')
ON DUPLICATE KEY UPDATE nombre = roles.nombre;

-- Conservar grava y estabilizado. Validar en catálogo si ripio equivale a grava.
INSERT INTO materiales(codigo, nombre, unidad_medida, activo)
VALUES ('bolon','Bolón','m3',0), ('roca_cantera','Roca cantera','m3',0)
ON DUPLICATE KEY UPDATE codigo = materiales.codigo;

CREATE OR REPLACE SQL SECURITY INVOKER VIEW vista_inventario_aridos AS
SELECT i.planta_id, p.nombre AS planta, i.material_id, m.nombre AS material,
       i.fisico_m3, i.reservado_m3, i.fisico_m3 - i.reservado_m3 AS disponible_m3
FROM inventario_aridos i
JOIN plantas p ON p.id = i.planta_id
JOIN materiales m ON m.id = i.material_id;

CREATE OR REPLACE SQL SECURITY INVOKER VIEW vista_saldo_cobro_aridos AS
SELECT o.id AS orden_id, o.folio, o.solicitud_id, o.monto_clp,
       COALESCE(x.pagado_clp, 0) AS pagado_clp,
       COALESCE(x.devuelto_clp, 0) AS devuelto_clp,
       CAST(o.monto_clp AS DECIMAL(24,0)) - COALESCE(x.pagado_clp, 0)
           + COALESCE(x.devuelto_clp, 0) AS saldo_clp
FROM ordenes_pago_aridos o
LEFT JOIN (
    SELECT p.orden_id, SUM(p.monto_clp) AS pagado_clp,
           SUM(COALESCE(d.devuelto_clp, 0)) AS devuelto_clp
    FROM pagos_aridos p
    LEFT JOIN (
        SELECT pago_id, SUM(monto_clp) AS devuelto_clp
        FROM devoluciones_aridos WHERE estado = 'confirmada' GROUP BY pago_id
    ) d ON d.pago_id = p.id
    WHERE p.estado = 'confirmado'
    GROUP BY p.orden_id
) x ON x.orden_id = o.id;

CREATE OR REPLACE SQL SECURITY INVOKER VIEW vista_conciliacion_aridos AS
SELECT a.id AS abono_id, a.cuenta_recaudadora_id, a.fecha_abono, a.origen,
       a.referencia_bancaria, a.folio_liquidacion, a.estado, a.monto_neto_clp,
       COALESCE(SUM(d.bruto_clp), 0) AS bruto_clp,
       COALESCE(SUM(d.comision_clp), 0) AS comision_clp,
       COALESCE(SUM(d.ajuste_clp), 0) AS ajuste_clp,
       CAST(a.monto_neto_clp AS DECIMAL(24,0))
           - COALESCE(SUM(CAST(d.bruto_clp AS DECIMAL(24,0)) - d.comision_clp + d.ajuste_clp), 0)
           AS diferencia_clp
FROM abonos_aridos a
LEFT JOIN abonos_aridos_pagos d ON d.abono_id = a.id
GROUP BY a.id;

-- Contrato para implementar en Go:
-- 1. Verificar rol, cliente propietario o planta asignada en cada operación.
-- 2. Bloquear la orden al confirmar pagos o autorizar. Validar monto, canal y
--    referencia con la fuente. El pago bancario se aplica tras asociar su abono
--    único. Flow se confirma consultando el proveedor. Diferencias o duplicados
--    se revisan antes de autorizar. No cambiar la orden emitida silenciosamente.
-- 3. Autorizar con pago completo y stock libre. Bloquear filas de inventario
--    en orden estable con SELECT ... FOR UPDATE. Crear reservas y movimientos
--    junto con la actualización de saldos. Una operación se confirma o revierte entera.
-- 4. Al despachar, verificar pago vigente, retiro, planta, solicitud y saldo de
--    cada material. Bloquear las reservas y registrar entrega, viaje, detalle
--    y movimientos en la misma transacción. Una reversa requiere motivo y
--    preserva el historial. Validar también los endpoints legacy al integrar.
-- 5. Conciliar sólo pagos confirmados y validar bruto, comisión, ajuste y neto.
--    Registrar el movimiento real y congelar el detalle de la rendición emitida.
-- 6. El historial anterior queda sin pago verificado hasta disponer de respaldo.
--    No cargar saldos iniciales, cuentas bancarias ni perfiles con datos ficticios.

SELECT COUNT(*) AS perfiles_disponibles FROM roles
WHERE codigo IN ('cliente','atencion_municipal','tesoreria','operador_chancadora','mop','administrador');
