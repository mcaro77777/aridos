-- MySQL 8.0.16 o superior. Ejecutar con la base de la instalación seleccionada.
-- Aplica después de la migración de compra directa. Las fechas históricas quedan vacías.

SET @aridos_fecha_retiro = IF(
    EXISTS(SELECT 1 FROM information_schema.COLUMNS
        WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='control_retiros_aridos' AND COLUMN_NAME='fecha_retiro'),
    'SELECT 1',
    'ALTER TABLE control_retiros_aridos ADD COLUMN fecha_retiro DATE NULL'
);
PREPARE aridos_migrar_fecha_retiro FROM @aridos_fecha_retiro;
EXECUTE aridos_migrar_fecha_retiro;
DEALLOCATE PREPARE aridos_migrar_fecha_retiro;
