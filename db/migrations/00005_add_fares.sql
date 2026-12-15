-- +goose Up
-- The agreed fare in yen, tax excluded. 0 means not set yet: the API takes only a positive fare.
ALTER TABLE deliveries ADD COLUMN fare_yen bigint NOT NULL DEFAULT 0 CHECK (fare_yen >= 0);
ALTER TABLE recurring_deliveries ADD COLUMN fare_yen bigint NOT NULL DEFAULT 0 CHECK (fare_yen >= 0);

-- +goose Down
ALTER TABLE recurring_deliveries DROP COLUMN fare_yen;
ALTER TABLE deliveries DROP COLUMN fare_yen;
