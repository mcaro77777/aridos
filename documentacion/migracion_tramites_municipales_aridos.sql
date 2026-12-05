-- MySQL 8. Ejecutar después de las migraciones de flujo, venta presencial y retiro con fecha.
-- Conserva las ventas y los retiros anteriores. Los trámites nuevos utilizan el mismo inventario.
SET @aridos_estado_visacion = (
    SELECT IF(LOCATE('''pendiente_visacion''', COLUMN_TYPE) > 0, 'SELECT 1',
        CONCAT('ALTER TABLE retiros_aridos MODIFY COLUMN estado ',
            LEFT(COLUMN_TYPE, CHAR_LENGTH(COLUMN_TYPE)-1), ',''pendiente_visacion'') NOT NULL DEFAULT ''autorizado'''))
    FROM information_schema.COLUMNS
    WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='retiros_aridos' AND COLUMN_NAME='estado'
);
PREPARE aridos_ampliar_retiro FROM @aridos_estado_visacion;
EXECUTE aridos_ampliar_retiro;
DEALLOCATE PREPARE aridos_ampliar_retiro;

-- Identifica los documentos de Caja en el libro de pagos. No es una cuenta bancaria.
INSERT INTO cuentas_recaudadoras(codigo,titular,banco,tipo_cuenta,numero_cuenta,activa,admite_flow)
VALUES('CAJA_TRAMITES_ARIDOS','Tesorería municipal','','Caja presencial','',0,0)
ON DUPLICATE KEY UPDATE codigo=cuentas_recaudadoras.codigo;

CREATE TABLE IF NOT EXISTS tramites_municipales_aridos (
    creado_por BIGINT UNSIGNED NOT NULL,
    operacion CHAR(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    huella BINARY(32) NOT NULL,
    orden_id BIGINT UNSIGNED UNIQUE,
    planta_id BIGINT UNSIGNED NOT NULL,
    rut VARCHAR(16) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    nombre VARCHAR(120) NOT NULL,
    apellido VARCHAR(120) NOT NULL,
    celular VARCHAR(15) NOT NULL DEFAULT '',
    correo VARCHAR(254) NOT NULL DEFAULT '',
    giro VARCHAR(100) UNIQUE,
    girado_por BIGINT UNSIGNED,
    girado_en DATETIME(3),
    pago_id BIGINT UNSIGNED UNIQUE,
    anulado_por BIGINT UNSIGNED,
    anulado_en DATETIME(3),
    motivo_anulacion VARCHAR(255),
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (creado_por,operacion),
    INDEX ix_tramite_planta (planta_id,creado_en),
    FOREIGN KEY (creado_por) REFERENCES usuarios(id),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    FOREIGN KEY (planta_id) REFERENCES plantas(id),
    FOREIGN KEY (girado_por) REFERENCES usuarios(id),
    FOREIGN KEY (pago_id) REFERENCES pagos_aridos(id),
    FOREIGN KEY (anulado_por) REFERENCES usuarios(id),
    CHECK ((giro IS NULL AND girado_por IS NULL AND girado_en IS NULL) OR
           (giro IS NOT NULL AND girado_por IS NOT NULL AND girado_en IS NOT NULL)),
    CHECK (pago_id IS NULL OR (giro IS NOT NULL AND anulado_en IS NULL)),
    CHECK ((anulado_en IS NULL AND anulado_por IS NULL AND motivo_anulacion IS NULL) OR
           (anulado_en IS NOT NULL AND anulado_por IS NOT NULL AND motivo_anulacion IS NOT NULL))
);
