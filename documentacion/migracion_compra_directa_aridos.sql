-- MySQL 8.0.16 o superior. Selecciona la base de la instalación en DBeaver
-- y ejecuta como script completo después de la migración del flujo de áridos.
-- En una instalación de pruebas, aplica también migracion_retiro_qr_aridos.sql.

SET @aridos_ampliar_canal_pago = (
    SELECT IF(LOCATE('''simulado''', COLUMN_TYPE)>0,
        'SELECT 1',
        CONCAT('ALTER TABLE pagos_aridos MODIFY COLUMN canal ',
            LEFT(COLUMN_TYPE, CHAR_LENGTH(COLUMN_TYPE)-1), ',''simulado'') NOT NULL'))
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='pagos_aridos' AND COLUMN_NAME='canal'
);
PREPARE aridos_migrar_canal FROM @aridos_ampliar_canal_pago;
EXECUTE aridos_migrar_canal;
DEALLOCATE PREPARE aridos_migrar_canal;

SET @aridos_permitir_tarjeta_simulada = IF(
    EXISTS(SELECT 1 FROM information_schema.COLUMNS
        WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='usuarios' AND COLUMN_NAME='pago_simulado_habilitado'),
    'SELECT 1',
    'ALTER TABLE usuarios ADD COLUMN pago_simulado_habilitado BOOLEAN NOT NULL DEFAULT FALSE'
);
PREPARE aridos_migrar_permiso_tarjeta FROM @aridos_permitir_tarjeta_simulada;
EXECUTE aridos_migrar_permiso_tarjeta;
DEALLOCATE PREPARE aridos_migrar_permiso_tarjeta;

CREATE TABLE IF NOT EXISTS control_retiros_aridos (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    token CHAR(43) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
    rut VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    simulado BOOLEAN NOT NULL,
    planta_id BIGINT UNSIGNED,
    retiro_id BIGINT UNSIGNED UNIQUE,
    comprobante_folio VARCHAR(32) UNIQUE,
    emitido_por BIGINT UNSIGNED,
    emitido_en DATETIME(3),
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    INDEX ix_control_retiro_planta (planta_id, emitido_en),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    FOREIGN KEY (planta_id) REFERENCES plantas(id),
    FOREIGN KEY (retiro_id) REFERENCES retiros_aridos(id),
    FOREIGN KEY (emitido_por) REFERENCES usuarios(id),
    CHECK (
        (planta_id IS NULL AND retiro_id IS NULL AND comprobante_folio IS NULL
            AND emitido_por IS NULL AND emitido_en IS NULL)
        OR (planta_id IS NOT NULL AND retiro_id IS NOT NULL AND comprobante_folio IS NOT NULL
            AND emitido_por IS NOT NULL AND emitido_en IS NOT NULL)
    )
);

CREATE TABLE IF NOT EXISTS entregas_retiro_qr_aridos (
    retiro_id BIGINT UNSIGNED NOT NULL,
    operacion CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    planta_id BIGINT UNSIGNED NOT NULL,
    viaje_id BIGINT UNSIGNED NOT NULL UNIQUE,
    referencia_contingencia VARCHAR(80),
    huella BINARY(32) NOT NULL,
    PRIMARY KEY (retiro_id, operacion),
    UNIQUE KEY uq_entrega_qr_contingencia (planta_id, referencia_contingencia),
    FOREIGN KEY (viaje_id, planta_id, retiro_id) REFERENCES viajes_aridos(id, planta_id, retiro_id)
);

CREATE TABLE IF NOT EXISTS correos_compra_aridos (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    intentos INT UNSIGNED NOT NULL DEFAULT 0,
    siguiente_intento_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    enviado_en DATETIME(3),
    ultimo_error VARCHAR(100),
    INDEX ix_correos_pendientes (enviado_en, siguiente_intento_en, orden_id),
    FOREIGN KEY (orden_id) REFERENCES control_retiros_aridos(orden_id)
);

CREATE TABLE IF NOT EXISTS compras_directas_aridos (
    usuario_id BIGINT UNSIGNED NOT NULL,
    operacion CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    huella BINARY(32) NOT NULL,
    orden_id BIGINT UNSIGNED UNIQUE,
    rut VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin,
    PRIMARY KEY (usuario_id, operacion),
    FOREIGN KEY (usuario_id) REFERENCES usuarios(id),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id)
);

SET @aridos_actualizar_rut = IF(
    EXISTS(SELECT 1 FROM information_schema.COLUMNS
        WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='compras_directas_aridos' AND COLUMN_NAME='rut'),
    'SELECT 1',
    'ALTER TABLE compras_directas_aridos ADD COLUMN rut VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin'
);
PREPARE aridos_migrar_rut FROM @aridos_actualizar_rut;
EXECUTE aridos_migrar_rut;
DEALLOCATE PREPARE aridos_migrar_rut;
