-- name: ClaimOutbox :many
-- Locks up to @size of the oldest events the ledger writer has not processed, skipping those
-- another writer holds.
SELECT * FROM outbox
WHERE processed_at IS NULL
ORDER BY id
LIMIT @size
FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxProcessed :exec
UPDATE outbox SET processed_at = now(), error = sqlc.narg(error) WHERE id = @id;

-- name: GetDeliveryForLedger :one
SELECT deliveries.id, orders.shipper_id, deliveries.pickup_name, deliveries.dropoff_name, deliveries.fare_yen
FROM deliveries JOIN orders ON orders.id = deliveries.order_id
WHERE deliveries.id = @id;

-- name: InsertJournalEntry :one
-- Returns no row, and inserts nothing, when the event has an entry already.
INSERT INTO ledger.journal_entries (source_event_id, delivery_id, booked_on, description)
VALUES (@source_event_id, @delivery_id, @booked_on, @description)
ON CONFLICT (source_event_id) DO NOTHING
RETURNING id;

-- name: InsertJournalLine :exec
INSERT INTO ledger.journal_lines (journal_entry_id, account, side, amount_yen, shipper_id)
VALUES (@journal_entry_id, @account, @side, @amount_yen, @shipper_id);

-- name: ListJournalEntries :many
-- Entries booked from @date_from to @date_to, both included, with their lines, one row per line.
SELECT sqlc.embed(e), sqlc.embed(l)
FROM ledger.journal_entries e JOIN ledger.journal_lines l ON l.journal_entry_id = e.id
WHERE e.booked_on BETWEEN @date_from AND @date_to
ORDER BY e.booked_on, e.id, l.id;
