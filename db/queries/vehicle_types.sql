-- name: CreateVehicleType :one
INSERT INTO vehicle_types (name) VALUES (@name) RETURNING *;

-- name: ListVehicleTypes :many
SELECT * FROM vehicle_types ORDER BY id;

-- name: UpdateVehicleType :one
UPDATE vehicle_types SET name = @name, updated_at = now() WHERE id = @id RETURNING *;
