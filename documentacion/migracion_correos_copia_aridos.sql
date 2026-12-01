-- MySQL 8.0.16 o superior. Ejecuta en la base gestion_aridos.
-- La configuración inicial vacía usa ARIDOS_CORREOS_COPIA hasta el primer guardado.

CREATE TABLE IF NOT EXISTS configuracion_correo_compra_aridos (
    id TINYINT UNSIGNED PRIMARY KEY,
    correos JSON NULL,
    CHECK (id = 1),
    CHECK (correos IS NULL OR JSON_TYPE(correos) = 'ARRAY')
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT INTO configuracion_correo_compra_aridos (id) VALUES (1)
ON DUPLICATE KEY UPDATE id = 1;
