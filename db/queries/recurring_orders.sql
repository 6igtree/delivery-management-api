-- name: CreateRecurringOrder :one
INSERT INTO recurring_orders (shipper_id, weekdays, valid_from, valid_until)
VALUES (@shipper_id, @weekdays, @valid_from, @valid_until)
RETURNING *;

-- name: UpdateRecurringOrder :one
UPDATE recurring_orders
SET shipper_id = @shipper_id, weekdays = @weekdays, valid_from = @valid_from, valid_until = @valid_until,
    active = @active, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ListRecurringOrders :many
-- Every recurring order with its deliveries, one row per delivery.
SELECT sqlc.embed(recurring_orders), sqlc.embed(recurring_deliveries)
FROM recurring_orders JOIN recurring_deliveries ON recurring_deliveries.recurring_order_id = recurring_orders.id
ORDER BY recurring_orders.id, recurring_deliveries.id;

-- name: ListActiveRecurringOrders :many
SELECT * FROM recurring_orders WHERE active ORDER BY id;

-- name: LockRecurringOrder :one
-- Keeps the recurring order from changing until the transaction ends.
SELECT * FROM recurring_orders WHERE id = @id FOR SHARE;

-- name: CreateRecurringDelivery :one
INSERT INTO recurring_deliveries (
    recurring_order_id, pickup_name, pickup_address, dropoff_name, dropoff_address, time_from, time_to,
    cargo_item, cargo_quantity, cargo_weight_kg, vehicle_type_id, memo, fare_yen
) VALUES (
    @recurring_order_id, @pickup_name, @pickup_address, @dropoff_name, @dropoff_address, @time_from, @time_to,
    @cargo_item, @cargo_quantity, @cargo_weight_kg, @vehicle_type_id, @memo, @fare_yen
)
RETURNING *;

-- name: ListRecurringDeliveries :many
SELECT * FROM recurring_deliveries WHERE recurring_order_id = @recurring_order_id ORDER BY id;

-- name: DeleteRecurringDeliveries :exec
DELETE FROM recurring_deliveries WHERE recurring_order_id = @recurring_order_id;

-- name: ListRecurringOrderDates :many
-- The recurring orders that have an order on one of @dates, with that date.
SELECT recurring_order_id::uuid AS recurring_order_id, recurring_date::date AS recurring_date
FROM orders
WHERE recurring_date = ANY(@dates::date[]);
