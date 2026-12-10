-- name: CreateTrip :one
INSERT INTO trips (date, vehicle_id, driver_id) VALUES (@date, @vehicle_id, @driver_id) RETURNING *;

-- name: ListTrips :many
SELECT sqlc.embed(trips),
    array(SELECT d.id FROM deliveries d WHERE d.trip_id = trips.id ORDER BY d.trip_position)::uuid[] AS delivery_ids
FROM trips
WHERE trips.date = @date
ORDER BY trips.id;

-- name: LockTrip :one
-- Locking the trip makes calls that change its deliveries run one at a time.
SELECT sqlc.embed(trips), vehicles.vehicle_type_id
FROM trips JOIN vehicles ON vehicles.id = trips.vehicle_id
WHERE trips.id = @id
FOR UPDATE OF trips;
