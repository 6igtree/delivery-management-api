-- name: CreateTrip :one
INSERT INTO trips (date, vehicle_id, driver_id) VALUES (@date, @vehicle_id, @driver_id) RETURNING *;

-- name: ListTrips :many
-- Trips on @date with their stops, one row per stop in visiting order. A trip without stops has
-- one row whose stop columns are null.
SELECT sqlc.embed(trips), deliveries.id AS delivery_id, deliveries.planned_start, deliveries.planned_end
FROM trips LEFT JOIN deliveries ON deliveries.trip_id = trips.id
WHERE trips.date = @date
ORDER BY trips.id, deliveries.trip_position;

-- name: LockTrip :one
-- Locking the trip makes calls that change its deliveries run one at a time.
SELECT sqlc.embed(trips), vehicles.vehicle_type_id
FROM trips JOIN vehicles ON vehicles.id = trips.vehicle_id
WHERE trips.id = @id
FOR UPDATE OF trips;
