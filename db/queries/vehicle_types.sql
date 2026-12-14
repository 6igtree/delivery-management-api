-- name: CreateVehicleType :one
INSERT INTO vehicle_types (name, capacity_kg) VALUES (@name, @capacity_kg) RETURNING *;

-- name: ListVehicleTypes :many
SELECT * FROM vehicle_types ORDER BY id;

-- name: UpdateVehicleType :one
UPDATE vehicle_types
SET name = @name, capacity_kg = @capacity_kg, updated_at = now()
WHERE id = @id
RETURNING *;
