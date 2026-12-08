-- Camión y conductor que el MOP anota al timbrar el CIM y autorizar el retiro.
-- La chancadora los ve en la ficha del retiro. Ejecutar con la base de la instalación seleccionada,
-- después de la migración del memo y CIM. Se puede ejecutar más de una vez.

SET @aridos_camion = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='patente_retiro'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN patente_retiro VARCHAR(10) NULL AFTER retiro_vence_hasta');
PREPARE aridos_col_patente FROM @aridos_camion;
EXECUTE aridos_col_patente;
DEALLOCATE PREPARE aridos_col_patente;

SET @aridos_camion = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='conductor_retiro'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN conductor_retiro VARCHAR(120) NULL AFTER patente_retiro');
PREPARE aridos_col_conductor FROM @aridos_camion;
EXECUTE aridos_col_conductor;
DEALLOCATE PREPARE aridos_col_conductor;
