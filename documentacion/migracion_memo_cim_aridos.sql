-- MySQL 8.0.16 o superior. Ejecutar como script completo con la base de la instalación seleccionada,
-- después de la migración de trámites municipales y la del dashboard.
-- Flujo Memorándum + CIM: el MOP emite el memo, el cliente paga en el banco,
-- la Municipalidad emite el CIM en su sistema y el MOP lo registra con la fecha de retiro.
-- Los trámites anteriores conservan su recorrido con giro y Caja (modalidad giro_caja).
-- Se puede ejecutar más de una vez.


-- Los trámites que ya existen siguen con giro y Caja. Los nuevos se crean como memo_cim.
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='modalidad'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN modalidad ENUM(''giro_caja'',''memo_cim'') NOT NULL DEFAULT ''giro_caja''');
PREPARE aridos_col_modalidad FROM @aridos_memo_cim;
EXECUTE aridos_col_modalidad;
DEALLOCATE PREPARE aridos_col_modalidad;


-- Número correlativo del Memorándum, por año calendario de Rapa Nui.
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='anio_memo'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN anio_memo SMALLINT UNSIGNED NULL');
PREPARE aridos_col_anio_memo FROM @aridos_memo_cim;
EXECUTE aridos_col_anio_memo;
DEALLOCATE PREPARE aridos_col_anio_memo;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='numero_memo'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN numero_memo INT UNSIGNED NULL');
PREPARE aridos_col_numero_memo FROM @aridos_memo_cim;
EXECUTE aridos_col_numero_memo;
DEALLOCATE PREPARE aridos_col_numero_memo;


-- Último día de vigencia (15 días contando el de emisión) y el instante UTC en que deja de valer.
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='memo_vence_en'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN memo_vence_en DATE NULL');
PREPARE aridos_col_memo_vence_en FROM @aridos_memo_cim;
EXECUTE aridos_col_memo_vence_en;
DEALLOCATE PREPARE aridos_col_memo_vence_en;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='memo_vence_hasta'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN memo_vence_hasta DATETIME(3) NULL');
PREPARE aridos_col_memo_vence_hasta FROM @aridos_memo_cim;
EXECUTE aridos_col_memo_vence_hasta;
DEALLOCATE PREPARE aridos_col_memo_vence_hasta;


-- Folio del CIM emitido por la Municipalidad. El pago queda en pagos_aridos.
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='cim'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN cim VARCHAR(30) CHARACTER SET ascii COLLATE ascii_bin NULL');
PREPARE aridos_col_cim FROM @aridos_memo_cim;
EXECUTE aridos_col_cim;
DEALLOCATE PREPARE aridos_col_cim;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='cim_registrado_por'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN cim_registrado_por BIGINT UNSIGNED NULL');
PREPARE aridos_col_cim_registrado_por FROM @aridos_memo_cim;
EXECUTE aridos_col_cim_registrado_por;
DEALLOCATE PREPARE aridos_col_cim_registrado_por;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='cim_registrado_en'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN cim_registrado_en DATETIME(3) NULL');
PREPARE aridos_col_cim_registrado_en FROM @aridos_memo_cim;
EXECUTE aridos_col_cim_registrado_en;
DEALLOCATE PREPARE aridos_col_cim_registrado_en;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='cim_timbrado'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN cim_timbrado TINYINT(1) NOT NULL DEFAULT 0');
PREPARE aridos_col_cim_timbrado FROM @aridos_memo_cim;
EXECUTE aridos_col_cim_timbrado;
DEALLOCATE PREPARE aridos_col_cim_timbrado;


-- Último día del plazo de retiro (21 días contando el del registro del CIM).
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='retiro_vence_en'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN retiro_vence_en DATE NULL');
PREPARE aridos_col_retiro_vence_en FROM @aridos_memo_cim;
EXECUTE aridos_col_retiro_vence_en;
DEALLOCATE PREPARE aridos_col_retiro_vence_en;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND COLUMN_NAME='retiro_vence_hasta'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD COLUMN retiro_vence_hasta DATETIME(3) NULL');
PREPARE aridos_col_retiro_vence_hasta FROM @aridos_memo_cim;
EXECUTE aridos_col_retiro_vence_hasta;
DEALLOCATE PREPARE aridos_col_retiro_vence_hasta;


-- Índices: un número de memo por año, un CIM por trámite y búsqueda por RUT.
SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND INDEX_NAME='ux_tramite_memo'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD UNIQUE INDEX ux_tramite_memo (anio_memo,numero_memo)');
PREPARE aridos_ux_tramite_memo FROM @aridos_memo_cim;
EXECUTE aridos_ux_tramite_memo;
DEALLOCATE PREPARE aridos_ux_tramite_memo;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND INDEX_NAME='ux_tramite_cim'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD UNIQUE INDEX ux_tramite_cim (cim)');
PREPARE aridos_ux_tramite_cim FROM @aridos_memo_cim;
EXECUTE aridos_ux_tramite_cim;
DEALLOCATE PREPARE aridos_ux_tramite_cim;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND INDEX_NAME='ix_tramite_rut'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD INDEX ix_tramite_rut (rut)');
PREPARE aridos_ix_tramite_rut FROM @aridos_memo_cim;
EXECUTE aridos_ix_tramite_rut;
DEALLOCATE PREPARE aridos_ix_tramite_rut;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND CONSTRAINT_NAME='fk_tramite_cim_usuario'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD CONSTRAINT fk_tramite_cim_usuario FOREIGN KEY (cim_registrado_por) REFERENCES usuarios(id)');
PREPARE aridos_fk_cim FROM @aridos_memo_cim;
EXECUTE aridos_fk_cim;
DEALLOCATE PREPARE aridos_fk_cim;


-- La restricción original exigía giro antes del pago. En memo_cim el giro no pasa por este sistema.
SET @aridos_check_antiguo = (SELECT cc.CONSTRAINT_NAME FROM information_schema.CHECK_CONSTRAINTS cc
    JOIN information_schema.TABLE_CONSTRAINTS tc ON tc.CONSTRAINT_SCHEMA=cc.CONSTRAINT_SCHEMA AND tc.CONSTRAINT_NAME=cc.CONSTRAINT_NAME
    WHERE cc.CONSTRAINT_SCHEMA=DATABASE() AND tc.TABLE_NAME='tramites_municipales_aridos'
      AND cc.CHECK_CLAUSE LIKE '%pago_id%giro%anulado_en%' AND cc.CHECK_CLAUSE NOT LIKE '%modalidad%' LIMIT 1);
SET @aridos_memo_cim = IF(@aridos_check_antiguo IS NULL, 'SELECT 1',
    CONCAT('ALTER TABLE tramites_municipales_aridos DROP CHECK `', @aridos_check_antiguo, '`'));
PREPARE aridos_check_antiguo FROM @aridos_memo_cim;
EXECUTE aridos_check_antiguo;
DEALLOCATE PREPARE aridos_check_antiguo;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND CONSTRAINT_NAME='ck_tramite_pago_memo_cim'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD CONSTRAINT ck_tramite_pago_memo_cim CHECK (pago_id IS NULL OR (anulado_en IS NULL AND ((modalidad=''giro_caja'' AND giro IS NOT NULL) OR (modalidad=''memo_cim'' AND cim IS NOT NULL AND cim_registrado_por IS NOT NULL AND cim_registrado_en IS NOT NULL AND retiro_vence_en IS NOT NULL AND retiro_vence_hasta IS NOT NULL))))');
PREPARE aridos_ck_pago FROM @aridos_memo_cim;
EXECUTE aridos_ck_pago;
DEALLOCATE PREPARE aridos_ck_pago;

SET @aridos_memo_cim = IF(EXISTS(SELECT 1 FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA=DATABASE() AND TABLE_NAME='tramites_municipales_aridos' AND CONSTRAINT_NAME='ck_tramite_memo_numero'), 'SELECT 1', 'ALTER TABLE tramites_municipales_aridos ADD CONSTRAINT ck_tramite_memo_numero CHECK (modalidad=''giro_caja'' OR orden_id IS NULL OR (numero_memo IS NOT NULL AND anio_memo IS NOT NULL AND memo_vence_en IS NOT NULL AND memo_vence_hasta IS NOT NULL))');
PREPARE aridos_ck_memo FROM @aridos_memo_cim;
EXECUTE aridos_ck_memo;
DEALLOCATE PREPARE aridos_ck_memo;


-- Correlativo del Memorándum por año. Para seguir la numeración en papel de este año, ajusta
-- "ultimo" al último número ya emitido a mano. Por ejemplo, si el último memo en papel fue el N° 8:
--   INSERT INTO correlativos_memo_aridos(anio,ultimo) VALUES(2026,8) ON DUPLICATE KEY UPDATE ultimo=8;
CREATE TABLE IF NOT EXISTS correlativos_memo_aridos (
    anio SMALLINT UNSIGNED NOT NULL PRIMARY KEY,
    ultimo INT UNSIGNED NOT NULL DEFAULT 0
);
