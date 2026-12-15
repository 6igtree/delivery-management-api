-- +goose Up
-- The ledger writer in cmd/worker books each outbox event once. It sets processed_at when it has
-- handled an event, whether it booked an entry or had nothing to book, and also when the event
-- failed, with the reason in error. Clearing both makes the writer try the event again.
ALTER TABLE outbox
    ADD COLUMN processed_at timestamptz,
    ADD COLUMN error text,
    ADD CHECK (error IS NULL OR processed_at IS NOT NULL);

CREATE INDEX ON outbox (id) WHERE processed_at IS NULL;

-- The sub-ledger. Only the ledger writer writes to this schema; the app reads it through
-- LedgerService.
CREATE SCHEMA ledger;

CREATE TYPE ledger.account AS ENUM ('accounts_receivable', 'sales');
CREATE TYPE ledger.side AS ENUM ('debit', 'credit');

-- An entry records the outbox event it was made from, at most one entry per event.
CREATE TABLE ledger.journal_entries (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    source_event_id uuid NOT NULL UNIQUE,
    delivery_id uuid NOT NULL,
    booked_on date NOT NULL,
    description text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ON ledger.journal_entries (booked_on);

CREATE TABLE ledger.journal_lines (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    journal_entry_id uuid NOT NULL REFERENCES ledger.journal_entries,
    account ledger.account NOT NULL,
    side ledger.side NOT NULL,
    amount_yen bigint NOT NULL CHECK (amount_yen > 0),
    shipper_id uuid NOT NULL
);

CREATE INDEX ON ledger.journal_lines (journal_entry_id);

-- Entries are append-only: a correction is a new entry that reverses the old one. These triggers
-- refuse every UPDATE and DELETE, whoever sends it. TRUNCATE stays allowed so that seed -reset can
-- empty the dev database.
-- +goose StatementBegin
CREATE FUNCTION ledger.refuse_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger.% is append-only', TG_TABLE_NAME;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON ledger.journal_entries
    FOR EACH STATEMENT EXECUTE FUNCTION ledger.refuse_change();
CREATE TRIGGER append_only BEFORE UPDATE OR DELETE ON ledger.journal_lines
    FOR EACH STATEMENT EXECUTE FUNCTION ledger.refuse_change();

-- +goose Down
DROP SCHEMA ledger CASCADE;
ALTER TABLE outbox DROP COLUMN error, DROP COLUMN processed_at;
