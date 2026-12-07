-- MySQL 8. Ejecutar en gestion_aridos después de migracion_encuesta_tramite_aridos.sql.
-- Agrega los datos que el dashboard del MOP no puede sacar del trámite: costos, repuestos y presupuesto.
-- El script se puede ejecutar nuevamente sobre las mismas tablas.

-- Una fila por mes. Los montos son en pesos y cubren toda la operación de áridos.
CREATE TABLE IF NOT EXISTS costos_operacion_aridos (
    periodo DATE NOT NULL PRIMARY KEY COMMENT 'Primer día del mes',
    combustible_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    mantencion_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    remuneraciones_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    repuestos_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    otros_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    observacion VARCHAR(255),
    actualizado_por BIGINT UNSIGNED NOT NULL,
    actualizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    FOREIGN KEY (actualizado_por) REFERENCES usuarios(id),
    CHECK (DAY(periodo) = 1)
);

-- Repuestos de los que depende la planta. Se actualiza cuando entra o sale uno.
CREATE TABLE IF NOT EXISTS repuestos_criticos_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    nombre VARCHAR(120) NOT NULL,
    origen ENUM('continente','isla') NOT NULL DEFAULT 'continente',
    via ENUM('barco','avion','local') NOT NULL DEFAULT 'barco',
    cantidad DECIMAL(10,2) NOT NULL DEFAULT 0,
    consumo_mensual DECIMAL(10,2) NOT NULL DEFAULT 0 COMMENT 'Unidades que se usan en un mes normal',
    dias_reposicion SMALLINT UNSIGNED NOT NULL DEFAULT 0 COMMENT 'Días desde que se pide hasta que llega a la isla',
    costo_unitario_clp BIGINT UNSIGNED,
    activo BOOLEAN NOT NULL DEFAULT TRUE,
    actualizado_por BIGINT UNSIGNED NOT NULL,
    actualizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    INDEX ix_repuestos_activos (activo, nombre),
    FOREIGN KEY (actualizado_por) REFERENCES usuarios(id),
    CHECK (cantidad >= 0 AND consumo_mensual >= 0 AND activo IN (0,1))
);

-- Presupuesto institucional por año e ítem, con el gasto acumulado a la fecha.
CREATE TABLE IF NOT EXISTS presupuesto_aridos (
    id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
    anio SMALLINT UNSIGNED NOT NULL,
    item VARCHAR(120) NOT NULL,
    asignado_clp BIGINT UNSIGNED NOT NULL,
    ejecutado_clp BIGINT UNSIGNED NOT NULL DEFAULT 0,
    actualizado_por BIGINT UNSIGNED NOT NULL,
    actualizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    UNIQUE KEY uq_presupuesto_item (anio, item),
    FOREIGN KEY (actualizado_por) REFERENCES usuarios(id),
    CHECK (anio BETWEEN 2000 AND 2100)
);

-- Una sola fila con las reglas provisorias del dashboard y el enlace del televisor.
-- Solo se guarda el resumen SHA-256 del enlace, nunca el enlace mismo.
CREATE TABLE IF NOT EXISTS configuracion_dashboard_aridos (
    id TINYINT UNSIGNED NOT NULL PRIMARY KEY DEFAULT 1,
    rut_organizacion_desde INT UNSIGNED NOT NULL DEFAULT 50000000,
    mes_inicio TINYINT UNSIGNED NOT NULL DEFAULT 1,
    segundos_rotacion SMALLINT UNSIGNED NOT NULL DEFAULT 20,
    token_pantalla BINARY(32),
    token_creado_en DATETIME(3),
    actualizado_por BIGINT UNSIGNED,
    actualizado_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    FOREIGN KEY (actualizado_por) REFERENCES usuarios(id),
    CHECK (id = 1),
    CHECK (mes_inicio BETWEEN 1 AND 12),
    CHECK (segundos_rotacion BETWEEN 10 AND 300)
);

INSERT INTO configuracion_dashboard_aridos(id) VALUES (1)
ON DUPLICATE KEY UPDATE id = configuracion_dashboard_aridos.id;
