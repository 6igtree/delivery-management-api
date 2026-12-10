-- name: CreateVehicle :one
INSERT INTO vehicles (name, vehicle_type_id) VALUES (@name, @vehicle_type_id) RETURNING *;

-- name: ListVehicles :many
SELECT * FROM vehicles ORDER BY id;

-- name: UpdateVehicle :one
UPDATE vehicles
SET name = @name, vehicle_type_id = @vehicle_type_id, updated_at = now()
WHERE id = @id
RETURNING *;
