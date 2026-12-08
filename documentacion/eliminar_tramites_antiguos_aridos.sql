-- Elimina los trámites antiguos (giro municipal + Caja, modalidad giro_caja), que ya no se usan.
-- Ejecutar como script completo con la base de la instalación seleccionada. Haz un respaldo antes.
--
-- Qué hace:
--   1. Arma la lista de trámites antiguos SIN material entregado (sin viajes ni entregas).
--      Los que ya entregaron material NO se borran: su salida de stock es real. Se muestran al final.
--   2. Devuelve al disponible los m³ que esos trámites tenían reservados.
--   3. Borra el trámite y todo lo que cuelga de él: orden, pago, retiro, reservas, comprobante,
--      avisos, encuestas, correos, documentos, cotización y pedido.
--   La auditoría se conserva como historial.
--
-- Primero ejecuta solo la parte "1. Revisión" para ver qué se borrará.

-- 1. Revisión --------------------------------------------------------------------------------
DROP TABLE IF EXISTS tmp_borrar_antiguos;
CREATE TABLE tmp_borrar_antiguos (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    retiro_id BIGINT UNSIGNED NULL,
    cotizacion_id BIGINT UNSIGNED NOT NULL,
    pedido_id BIGINT UNSIGNED NULL,
    pago_id BIGINT UNSIGNED NULL
);

INSERT INTO tmp_borrar_antiguos(orden_id,retiro_id,cotizacion_id,pedido_id,pago_id)
SELECT o.id, re.id, o.cotizacion_id, c.pedido_id, t.pago_id
FROM tramites_municipales_aridos t
JOIN ordenes_pago_aridos o ON o.id=t.orden_id
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
LEFT JOIN retiros_aridos re ON re.orden_id=o.id
WHERE t.modalidad='giro_caja'
  AND o.solicitud_id IS NULL
  AND NOT EXISTS (SELECT 1 FROM viajes_aridos v WHERE v.retiro_id=re.id)
  AND NOT EXISTS (SELECT 1 FROM reservas_aridos r WHERE r.retiro_id=re.id AND r.entregado_m3>0)
  AND NOT EXISTS (SELECT 1 FROM abonos_aridos_pagos a WHERE a.pago_id=t.pago_id)
  AND NOT EXISTS (SELECT 1 FROM devoluciones_aridos d WHERE d.pago_id=t.pago_id);

-- Trámites que se borrarán
SELECT o.folio, t.rut, CONCAT(t.nombre,' ',t.apellido) AS cliente, t.giro, o.monto_clp, t.creado_en
FROM tmp_borrar_antiguos b JOIN ordenes_pago_aridos o ON o.id=b.orden_id
JOIN tramites_municipales_aridos t ON t.orden_id=o.id ORDER BY o.id;

-- Trámites antiguos que NO se borran porque ya entregaron material
SELECT o.folio, t.rut, CONCAT(t.nombre,' ',t.apellido) AS cliente, t.giro
FROM tramites_municipales_aridos t JOIN ordenes_pago_aridos o ON o.id=t.orden_id
WHERE t.modalidad='giro_caja' AND o.id NOT IN (SELECT orden_id FROM tmp_borrar_antiguos);

-- 2. Borrado ---------------------------------------------------------------------------------
START TRANSACTION;

-- Devuelve al disponible lo que seguía reservado.
UPDATE inventario_aridos i
JOIN (SELECT r.planta_id, r.material_id, SUM(r.cantidad_m3-r.entregado_m3-r.liberado_m3) AS pendiente
      FROM reservas_aridos r JOIN tmp_borrar_antiguos b ON b.retiro_id=r.retiro_id
      GROUP BY r.planta_id, r.material_id) x ON x.planta_id=i.planta_id AND x.material_id=i.material_id
SET i.reservado_m3=i.reservado_m3-x.pendiente;

DELETE m FROM movimientos_inventario_aridos m JOIN tmp_borrar_antiguos b ON b.retiro_id=m.retiro_id
WHERE m.tipo IN ('reserva','liberacion');

DELETE x FROM correos_compra_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM control_retiros_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM avisos_tramite_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM encuestas_tramite_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM documentos_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM documentos_aridos x JOIN tmp_borrar_antiguos b ON b.pago_id=x.pago_id;
DELETE x FROM documentos_aridos x JOIN tmp_borrar_antiguos b ON b.cotizacion_id=x.cotizacion_id;
DELETE x FROM tramites_municipales_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM pagos_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM reservas_aridos x JOIN tmp_borrar_antiguos b ON b.retiro_id=x.retiro_id;
DELETE x FROM retiros_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.orden_id;
DELETE x FROM ordenes_pago_aridos x JOIN tmp_borrar_antiguos b ON b.orden_id=x.id;
DELETE x FROM cotizaciones_aridos_materiales x JOIN tmp_borrar_antiguos b ON b.cotizacion_id=x.cotizacion_id;
DELETE x FROM cotizaciones_aridos x JOIN tmp_borrar_antiguos b ON b.cotizacion_id=x.id;
-- El pedido se borra solo si ya no tiene otra cotización.
DELETE x FROM pedidos_aridos_materiales x JOIN tmp_borrar_antiguos b ON b.pedido_id=x.pedido_id
WHERE NOT EXISTS (SELECT 1 FROM cotizaciones_aridos c WHERE c.pedido_id=x.pedido_id);
DELETE x FROM pedidos_aridos x JOIN tmp_borrar_antiguos b ON b.pedido_id=x.id
WHERE NOT EXISTS (SELECT 1 FROM cotizaciones_aridos c WHERE c.pedido_id=x.id);

COMMIT;

SELECT COUNT(*) AS tramites_antiguos_que_quedan FROM tramites_municipales_aridos WHERE modalidad='giro_caja';
DROP TABLE tmp_borrar_antiguos;
