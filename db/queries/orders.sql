-- name: CreateOrder :one
-- Returns no row, and inserts nothing, when the recurring order already has an order on the date.
INSERT INTO orders (shipper_id, recurring_order_id, recurring_date)
VALUES (@shipper_id, @recurring_order_id, @recurring_date)
ON CONFLICT (recurring_order_id, recurring_date) DO NOTHING
RETURNING *;

-- name: ListOrders :many
-- Orders with a delivery on @date, each with all its deliveries, one row per delivery.
SELECT sqlc.embed(orders), sqlc.embed(deliveries)
FROM orders JOIN deliveries ON deliveries.order_id = orders.id
WHERE orders.id IN (SELECT d.order_id FROM deliveries d WHERE d.date = @date)
ORDER BY orders.id, deliveries.id;
