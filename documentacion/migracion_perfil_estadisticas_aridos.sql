-- MySQL 8. Ejecutar en gestion_aridos después de migracion_retiro_camion_aridos.sql.
-- Crea el perfil Estadísticas, que solo mira el dashboard, y pone a los perfiles los nombres nuevos de los módulos:
-- Chancadora pasa a Entregas y MOP pasa a Ventas. Los códigos no cambian, así que los usuarios conservan sus perfiles.
-- El script se puede ejecutar nuevamente.

INSERT INTO roles(codigo, nombre)
VALUES ('estadisticas', 'Estadísticas (solo ver el dashboard)')
ON DUPLICATE KEY UPDATE nombre = VALUES(nombre);

UPDATE roles SET nombre = 'Entregas (operador de chancadora)' WHERE codigo = 'operador_chancadora';
UPDATE roles SET nombre = 'Ventas (MOP)' WHERE codigo = 'mop';

-- Control: deben aparecer los siete perfiles, con estadisticas entre ellos.
SELECT codigo, nombre FROM roles ORDER BY codigo;
