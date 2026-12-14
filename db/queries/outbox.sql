-- name: InsertOutbox :exec
INSERT INTO outbox (type, payload) VALUES (@type, @payload);
