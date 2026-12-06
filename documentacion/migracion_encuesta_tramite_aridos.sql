-- MySQL 8. Ejecutar después de migracion_avisos_tramite_aridos.sql.
-- 1) Permite los recordatorios en la cola de avisos: quita la regla que solo aceptaba
--    los primeros tipos de aviso (existía en la primera versión de esa migración).
SET @aridos_regla_avisos = (
    SELECT tc.CONSTRAINT_NAME FROM information_schema.TABLE_CONSTRAINTS tc
    JOIN information_schema.CHECK_CONSTRAINTS cc ON cc.CONSTRAINT_SCHEMA=tc.CONSTRAINT_SCHEMA AND cc.CONSTRAINT_NAME=tc.CONSTRAINT_NAME
    WHERE tc.TABLE_SCHEMA=DATABASE() AND tc.TABLE_NAME='avisos_tramite_aridos' AND tc.CONSTRAINT_TYPE='CHECK'
      AND cc.CHECK_CLAUSE LIKE '%tipo%'
    LIMIT 1
);
SET @aridos_quitar_regla = IF(@aridos_regla_avisos IS NULL, 'SELECT 1',
    CONCAT('ALTER TABLE avisos_tramite_aridos DROP CHECK `', @aridos_regla_avisos, '`'));
PREPARE aridos_quitar_regla_avisos FROM @aridos_quitar_regla;
EXECUTE aridos_quitar_regla_avisos;
DEALLOCATE PREPARE aridos_quitar_regla_avisos;

-- 2) Respuesta de una carita al terminar el trámite: 1 = 🙁, 2 = 😐, 3 = 😀.
-- Si la tabla no existe, la página del vecino simplemente no muestra la pregunta.
CREATE TABLE IF NOT EXISTS encuestas_tramite_aridos (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    nota TINYINT UNSIGNED NOT NULL,
    respondido_en DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    FOREIGN KEY (orden_id) REFERENCES ordenes_pago_aridos(id),
    CHECK (nota BETWEEN 1 AND 3)
);
