-- name: CreateDelivery :one
INSERT INTO deliveries (
    order_id, pickup_name, pickup_address, dropoff_name, dropoff_address, date, time_from, time_to,
    cargo_item, cargo_quantity, cargo_weight_kg, vehicle_type_id, memo, fare_yen
) VALUES (
    @order_id, @pickup_name, @pickup_address, @dropoff_name, @dropoff_address, @date, @time_from, @time_to,
    @cargo_item, @cargo_quantity, @cargo_weight_kg, @vehicle_type_id, @memo, @fare_yen
)
RETURNING *;

-- name: UpdateDelivery :one
UPDATE deliveries
SET pickup_name = @pickup_name, pickup_address = @pickup_address,
    dropoff_name = @dropoff_name, dropoff_address = @dropoff_address,
    date = @date, time_from = @time_from, time_to = @time_to,
    cargo_item = @cargo_item, cargo_quantity = @cargo_quantity, cargo_weight_kg = @cargo_weight_kg,
    vehicle_type_id = @vehicle_type_id, memo = @memo, fare_yen = @fare_yen, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: LockDelivery :one
SELECT * FROM deliveries WHERE id = @id FOR UPDATE;

-- name: LockTripDeliveries :many
-- Locks the deliveries in the trip and those in @ids. Locking in id order keeps
-- concurrent calls from deadlocking.
SELECT * FROM deliveries
WHERE trip_id = @trip_id::uuid OR id = ANY(@ids::uuid[])
ORDER BY id
FOR UPDATE;

-- name: SetDeliveryState :one
UPDATE deliveries
SET status = @status, trip_id = @trip_id, trip_position = @trip_position,
    planned_start = @planned_start, planned_end = @planned_end, updated_at = now()
WHERE id = @id
RETURNING *;
