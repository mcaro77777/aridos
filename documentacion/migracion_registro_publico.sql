-- Registro público con confirmación de correo. Aplicar después de la
-- migración del flujo de ventas. Puede ejecutarse más de una vez.
USE gestion_aridos;

CREATE TABLE IF NOT EXISTS registros_clientes_pendientes (
    correo VARCHAR(254) NOT NULL PRIMARY KEY,
    nombre VARCHAR(255) NOT NULL,
    token_hash BINARY(32) NOT NULL UNIQUE,
    solicitado_en DATETIME(3) NOT NULL,
    expira_en DATETIME(3) NOT NULL,
    INDEX ix_registros_clientes_expiracion (expira_en)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
