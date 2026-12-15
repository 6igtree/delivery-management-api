-- +goose Up
-- weekdays holds ISO day numbers, as admin.v1.Weekday does: 1 is Monday and 7 is Sunday.
CREATE TABLE recurring_orders (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    shipper_id uuid NOT NULL REFERENCES shippers,
    weekdays integer[] NOT NULL CHECK (cardinality(weekdays) > 0 AND weekdays <@ '{1,2,3,4,5,6,7}'),
    valid_from date NOT NULL,
    valid_until date CHECK (valid_until >= valid_from),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- The deliveries each order made from a recurring order gets, without their date.
CREATE TABLE recurring_deliveries (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    recurring_order_id uuid NOT NULL REFERENCES recurring_orders,
    pickup_name text NOT NULL CHECK (pickup_name <> '' AND pickup_name = btrim(pickup_name)),
    pickup_address text NOT NULL CHECK (pickup_address <> '' AND pickup_address = btrim(pickup_address)),
    dropoff_name text NOT NULL CHECK (dropoff_name <> '' AND dropoff_name = btrim(dropoff_name)),
    dropoff_address text NOT NULL CHECK (dropoff_address <> '' AND dropoff_address = btrim(dropoff_address)),
    time_from time,
    time_to time,
    cargo_item text NOT NULL CHECK (cargo_item <> '' AND cargo_item = btrim(cargo_item)),
    cargo_quantity integer NOT NULL CHECK (cargo_quantity > 0),
    cargo_weight_kg integer NOT NULL CHECK (cargo_weight_kg >= 0),
    vehicle_type_id uuid NOT NULL REFERENCES vehicle_types,
    memo text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (time_from < time_to)
);

CREATE INDEX ON recurring_deliveries (recurring_order_id);

-- An order made from a recurring order records the date it was made for. The recurring order
-- makes at most one order per date.
ALTER TABLE orders
    ADD COLUMN recurring_order_id uuid REFERENCES recurring_orders,
    ADD COLUMN recurring_date date,
    ADD CHECK ((recurring_order_id IS NULL) = (recurring_date IS NULL)),
    ADD UNIQUE (recurring_order_id, recurring_date);

-- +goose Down
ALTER TABLE orders DROP COLUMN recurring_date, DROP COLUMN recurring_order_id;
DROP TABLE recurring_deliveries;
DROP TABLE recurring_orders;
