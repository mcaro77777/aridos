-- Limpia las ventas antiguas, anteriores al flujo memo + CIM:
--   * trámites con giro municipal y Caja (modalidad giro_caja), y
--   * compras directas y ventas presenciales (folios AR-...).
-- Ejecutar como script completo con la base de la instalación seleccionada. Haz un respaldo antes.
--
-- Qué hace:
--   1. Revisión: muestra qué se borrará y qué se cerrará. Ejecuta solo esta parte primero.
--   2. Borra las ventas antiguas SIN material entregado, con todo lo que cuelga de ellas
--      (orden, pagos, retiro, reservas, comprobante, avisos, correos, documentos, cotización y pedido),
--      y devuelve al disponible los m³ que tenían reservados.
--   3. Las que ya entregaron una parte, o tienen pagos conciliados o devoluciones, NO se borran:
--      se cierran y lo que faltaba por entregar vuelve al disponible (queda en el historial de stock).
--   La auditoría se conserva.

-- 1. Revisión --------------------------------------------------------------------------------
DROP TABLE IF EXISTS tmp_ventas_antiguas;
CREATE TABLE tmp_ventas_antiguas (
    orden_id BIGINT UNSIGNED PRIMARY KEY,
    retiro_id BIGINT UNSIGNED NULL,
    cotizacion_id BIGINT UNSIGNED NOT NULL,
    pedido_id BIGINT UNSIGNED NULL,
    solo_cerrar TINYINT NOT NULL
);

INSERT INTO tmp_ventas_antiguas(orden_id,retiro_id,cotizacion_id,pedido_id,solo_cerrar)
SELECT o.id, re.id, o.cotizacion_id, c.pedido_id,
       o.solicitud_id IS NOT NULL
       OR EXISTS (SELECT 1 FROM viajes_aridos v WHERE v.retiro_id=re.id)
       OR EXISTS (SELECT 1 FROM reservas_aridos r WHERE r.retiro_id=re.id AND r.entregado_m3>0)
       OR EXISTS (SELECT 1 FROM pagos_aridos pg JOIN abonos_aridos_pagos a ON a.pago_id=pg.id WHERE pg.orden_id=o.id)
       OR EXISTS (SELECT 1 FROM pagos_aridos pg JOIN devoluciones_aridos d ON d.pago_id=pg.id WHERE pg.orden_id=o.id)
FROM ordenes_pago_aridos o
JOIN cotizaciones_aridos c ON c.id=o.cotizacion_id
LEFT JOIN retiros_aridos re ON re.orden_id=o.id
WHERE NOT EXISTS (SELECT 1 FROM tramites_municipales_aridos t WHERE t.orden_id=o.id AND t.modalidad='memo_cim');

-- Se BORRAN (sin material entregado ni pagos conciliados)
SELECT o.folio, o.monto_clp, o.emitida_en FROM tmp_ventas_antiguas b JOIN ordenes_pago_aridos o ON o.id=b.orden_id
WHERE b.solo_cerrar=0 ORDER BY o.id;

-- Se CIERRAN (entregaron una parte o tienen pagos conciliados): lo que faltaba vuelve al disponible
SELECT o.folio, SUM(r.cantidad_m3-r.entregado_m3-r.liberado_m3) AS m3_que_vuelven_al_disponible
FROM tmp_ventas_antiguas b JOIN ordenes_pago_aridos o ON o.id=b.orden_id
JOIN reservas_aridos r ON r.retiro_id=b.retiro_id
WHERE b.solo_cerrar=1 GROUP BY o.folio HAVING SUM(r.cantidad_m3-r.entregado_m3-r.liberado_m3)>0;

-- 2 y 3. Limpieza ----------------------------------------------------------------------------
START TRANSACTION;

-- Devuelve al disponible lo que seguía reservado (borradas y cerradas).
UPDATE inventario_aridos i
JOIN (SELECT r.planta_id, r.material_id, SUM(r.cantidad_m3-r.entregado_m3-r.liberado_m3) AS pendiente
      FROM reservas_aridos r JOIN tmp_ventas_antiguas b ON b.retiro_id=r.retiro_id
      GROUP BY r.planta_id, r.material_id) x ON x.planta_id=i.planta_id AND x.material_id=i.material_id
SET i.reservado_m3=i.reservado_m3-x.pendiente;

-- Cerradas: deja la liberación en el historial de stock y cierra el retiro.
INSERT INTO movimientos_inventario_aridos(operacion,planta_id,material_id,retiro_id,tipo,cambio_fisico_m3,cambio_reservado_m3,
    motivo,fecha_operativa,registrado_por)
SELECT CONCAT('LIMPIEZA-', UUID()), r.planta_id, r.material_id, r.retiro_id, 'liberacion', 0,
       -(r.cantidad_m3-r.entregado_m3-r.liberado_m3), 'Venta antigua cerrada al pasar al flujo memo + CIM', UTC_DATE(), o.emitida_por
FROM reservas_aridos r JOIN tmp_ventas_antiguas b ON b.retiro_id=r.retiro_id JOIN ordenes_pago_aridos o ON o.id=b.orden_id
WHERE b.solo_cerrar=1 AND r.cantidad_m3-r.entregado_m3-r.liberado_m3>0;
UPDATE reservas_aridos r JOIN tmp_ventas_antiguas b ON b.retiro_id=r.retiro_id
SET r.liberado_m3=r.cantidad_m3-r.entregado_m3
WHERE b.solo_cerrar=1 AND r.cantidad_m3-r.entregado_m3-r.liberado_m3>0;
UPDATE retiros_aridos re JOIN tmp_ventas_antiguas b ON b.retiro_id=re.id
SET re.estado='cerrado' WHERE b.solo_cerrar=1 AND re.estado='autorizado';

-- Borradas: desde aquí solo las ventas sin entregas.
DELETE FROM tmp_ventas_antiguas WHERE solo_cerrar=1;

DELETE m FROM movimientos_inventario_aridos m JOIN tmp_ventas_antiguas b ON b.retiro_id=m.retiro_id
WHERE m.tipo IN ('reserva','liberacion');
DELETE x FROM correos_compra_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM control_retiros_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM avisos_tramite_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM encuestas_tramite_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM documentos_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM documentos_aridos x JOIN pagos_aridos pg ON pg.id=x.pago_id JOIN tmp_ventas_antiguas b ON b.orden_id=pg.orden_id;
DELETE x FROM documentos_aridos x JOIN tmp_ventas_antiguas b ON b.cotizacion_id=x.cotizacion_id;
DELETE x FROM tramites_municipales_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM ventas_presenciales_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM compras_directas_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM pagos_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM reservas_aridos x JOIN tmp_ventas_antiguas b ON b.retiro_id=x.retiro_id;
DELETE x FROM retiros_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.orden_id;
DELETE x FROM ordenes_pago_aridos x JOIN tmp_ventas_antiguas b ON b.orden_id=x.id;
DELETE x FROM cotizaciones_aridos_materiales x JOIN tmp_ventas_antiguas b ON b.cotizacion_id=x.cotizacion_id;
DELETE x FROM cotizaciones_aridos x JOIN tmp_ventas_antiguas b ON b.cotizacion_id=x.id;
-- El pedido se borra solo si ya no tiene otra cotización.
DELETE x FROM pedidos_aridos_materiales x JOIN tmp_ventas_antiguas b ON b.pedido_id=x.pedido_id
WHERE NOT EXISTS (SELECT 1 FROM cotizaciones_aridos c WHERE c.pedido_id=x.pedido_id);
DELETE x FROM pedidos_aridos x JOIN tmp_ventas_antiguas b ON b.pedido_id=x.id
WHERE NOT EXISTS (SELECT 1 FROM cotizaciones_aridos c WHERE c.pedido_id=x.id);

COMMIT;

SELECT COUNT(*) AS ventas_antiguas_por_entregar
FROM reservas_aridos r JOIN retiros_aridos re ON re.id=r.retiro_id
WHERE r.cantidad_m3-r.entregado_m3-r.liberado_m3>0
  AND NOT EXISTS (SELECT 1 FROM tramites_municipales_aridos t WHERE t.orden_id=re.orden_id AND t.modalidad='memo_cim');
DROP TABLE tmp_ventas_antiguas;
