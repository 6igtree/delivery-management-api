-- name: CreateShipper :one
INSERT INTO shippers (name) VALUES (@name) RETURNING *;

-- name: ListShippers :many
SELECT * FROM shippers ORDER BY id;

-- name: UpdateShipper :one
UPDATE shippers SET name = @name, updated_at = now() WHERE id = @id RETURNING *;
