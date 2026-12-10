-- name: CreateDriver :one
INSERT INTO drivers (name) VALUES (@name) RETURNING *;

-- name: ListDrivers :many
SELECT * FROM drivers ORDER BY id;

-- name: UpdateDriver :one
UPDATE drivers SET name = @name, updated_at = now() WHERE id = @id RETURNING *;
