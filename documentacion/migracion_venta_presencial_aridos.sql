-- Ejecutar en gestion_aridos después de migracion_compra_directa_aridos.sql.
-- El script se puede ejecutar nuevamente sobre las mismas tablas.

CREATE TABLE IF NOT EXISTS clientes_presenciales_aridos (
    rut VARCHAR(12) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
    solicitante_id BIGINT UNSIGNED UNIQUE,
    CONSTRAINT fk_cliente_presencial_solicitante
        FOREIGN KEY (solicitante_id) REFERENCES solicitantes(id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE IF NOT EXISTS ventas_presenciales_aridos (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    nombre VARCHAR(120) NOT NULL,
    apellido VARCHAR(120) NOT NULL,
    celular VARCHAR(30) NOT NULL,
    correo VARCHAR(254) NOT NULL,
    medio ENUM('tarjeta','transferencia') NOT NULL,
    CONSTRAINT fk_venta_presencial_compra
        FOREIGN KEY (orden_id) REFERENCES compras_directas_aridos(orden_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
