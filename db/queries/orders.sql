-- name: CreateOrder :one
INSERT INTO orders (shipper_id) VALUES (@shipper_id) RETURNING *;

-- name: ListOrders :many
-- Orders with a delivery on @date, each with all its deliveries, one row per delivery.
SELECT sqlc.embed(orders), sqlc.embed(deliveries)
FROM orders JOIN deliveries ON deliveries.order_id = orders.id
WHERE orders.id IN (SELECT d.order_id FROM deliveries d WHERE d.date = @date)
ORDER BY orders.id, deliveries.id;
