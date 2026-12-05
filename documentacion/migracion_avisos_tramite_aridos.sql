-- MySQL 8. Ejecutar después de migracion_tramites_municipales_aridos.sql.
-- Cola de avisos por correo al vecino en cada paso del trámite municipal.
-- Si la tabla no existe, el sistema sigue funcionando y simplemente no envía estos avisos.
CREATE TABLE IF NOT EXISTS avisos_tramite_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    orden_id BIGINT UNSIGNED NOT NULL,
    tipo VARCHAR(20) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
    referencia VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
    creado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    siguiente_intento_en DATETIME(3) NOT NULL,
    intentos INT UNSIGNED NOT NULL DEFAULT 0,
    enviado_en DATETIME(3),
    ultimo_error VARCHAR(255),
    UNIQUE KEY ux_aviso_tramite (orden_id,tipo,referencia),
    INDEX ix_aviso_pendiente (enviado_en,siguiente_intento_en),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    CHECK (tipo IN ('registrado','girado','autorizado','entrega','anulado'))
);
