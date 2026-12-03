INSERT INTO products (sku, name, price, stock, is_active) VALUES
    ('IDM-001', 'Indomie Goreng', 3500, 250, TRUE),
    ('BML-002', 'Bimoli Minyak Goreng 2L', 38000, 60, TRUE),
    ('AQA-600', 'Aqua 600ml', 4000, 324, TRUE),
    ('BRS-005', 'Beras Premium 5kg', 78000, 8, TRUE),
    ('GLA-001', 'Gula Pasir 1kg', 17000, 45, TRUE),
    ('KPA-165', 'Kopi Kapal Api Special 165g', 15000, 6, TRUE),
    ('THB-350', 'Teh Botol Sosro 350ml', 5000, 120, TRUE),
    ('LFB-085', 'Sabun Lifebuoy 85g', 4500, 75, TRUE),
    ('MGR-002', 'Sania Minyak Goreng 2L', 36000, 5, TRUE),
    ('SSU-250', 'Susu Ultra 250ml', 6500, 90, TRUE),
    ('MSD-001', 'Mie Sedaap Soto', 3200, 200, FALSE),
    ('KCM-520', 'Kecap Manis Bango 520ml', 22000, 9, TRUE);

INSERT INTO stock_movements (product_id, type, qty, note, created_at)
SELECT id, 'in', stock, 'Initial stock', now() - INTERVAL '7 days'
FROM products;

WITH created AS (
    INSERT INTO sales_orders (customer, status, total, created_at)
    VALUES ('Warung Bu Sri', 'CREATED', 131000, now() - INTERVAL '3 hours')
    RETURNING id
)
INSERT INTO sales_order_items (order_id, sku, qty, unit_price)
SELECT created.id, item.sku, item.qty, item.unit_price
FROM created
CROSS JOIN (VALUES
    ('IDM-001', 10, 3500),
    ('AQA-600', 24, 4000)
) AS item(sku, qty, unit_price);

WITH cancelled AS (
    INSERT INTO sales_orders (customer, status, total, created_at, cancelled_at)
    VALUES ('Toko Pak Budi', 'CANCELLED', 216000, now() - INTERVAL '2 days', now() - INTERVAL '1 day')
    RETURNING id
)
INSERT INTO sales_order_items (order_id, sku, qty, unit_price)
SELECT cancelled.id, item.sku, item.qty, item.unit_price
FROM cancelled
CROSS JOIN (VALUES
    ('BRS-005', 2, 78000),
    ('THB-350', 12, 5000)
) AS item(sku, qty, unit_price);

INSERT INTO stock_movements (product_id, type, qty, note, created_at)
SELECT p.id, movement.type, movement.qty, movement.note, movement.created_at
FROM (VALUES
    ('IDM-001', 'out', 10, 'Order for Warung Bu Sri', now() - INTERVAL '3 hours'),
    ('AQA-600', 'out', 24, 'Order for Warung Bu Sri', now() - INTERVAL '3 hours'),
    ('BRS-005', 'out', 2, 'Order for Toko Pak Budi', now() - INTERVAL '2 days'),
    ('THB-350', 'out', 12, 'Order for Toko Pak Budi', now() - INTERVAL '2 days'),
    ('BRS-005', 'in', 2, 'Order cancelled, stock restored', now() - INTERVAL '1 day'),
    ('THB-350', 'in', 12, 'Order cancelled, stock restored', now() - INTERVAL '1 day')
) AS movement(sku, type, qty, note, created_at)
JOIN products p ON p.sku = movement.sku;

-- Keep seeded stock identical to the movement ledger.
UPDATE products p
SET stock = ledger.stock
FROM (
    SELECT product_id, sum(CASE type WHEN 'in' THEN qty ELSE -qty END) AS stock
    FROM stock_movements
    GROUP BY product_id
) AS ledger
WHERE ledger.product_id = p.id;
