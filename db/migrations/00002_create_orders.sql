-- +goose Up
CREATE TABLE orders (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    shipper_id uuid NOT NULL REFERENCES shippers,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE trips (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    date date NOT NULL,
    vehicle_id uuid NOT NULL REFERENCES vehicles,
    driver_id uuid NOT NULL REFERENCES drivers,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ON trips (date);

CREATE TYPE delivery_status AS ENUM ('ordered', 'assigned', 'in_transit', 'completed', 'absent', 'canceled');

CREATE TABLE deliveries (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    order_id uuid NOT NULL REFERENCES orders,
    pickup_name text NOT NULL CHECK (pickup_name <> '' AND pickup_name = btrim(pickup_name)),
    pickup_address text NOT NULL CHECK (pickup_address <> '' AND pickup_address = btrim(pickup_address)),
    dropoff_name text NOT NULL CHECK (dropoff_name <> '' AND dropoff_name = btrim(dropoff_name)),
    dropoff_address text NOT NULL CHECK (dropoff_address <> '' AND dropoff_address = btrim(dropoff_address)),
    date date NOT NULL,
    time_from time,
    time_to time,
    cargo_item text NOT NULL CHECK (cargo_item <> '' AND cargo_item = btrim(cargo_item)),
    cargo_quantity integer NOT NULL CHECK (cargo_quantity > 0),
    cargo_weight_kg integer NOT NULL CHECK (cargo_weight_kg >= 0),
    vehicle_type_id uuid NOT NULL REFERENCES vehicle_types,
    memo text NOT NULL,
    status delivery_status NOT NULL DEFAULT 'ordered',
    trip_id uuid REFERENCES trips,
    trip_position integer,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (time_from < time_to),
    CHECK ((trip_id IS NOT NULL) = (status IN ('assigned', 'in_transit', 'completed', 'absent'))),
    CHECK ((trip_position IS NOT NULL) = (trip_id IS NOT NULL)),
    -- Deferred so that a transaction can reorder a trip one row at a time.
    UNIQUE (trip_id, trip_position) DEFERRABLE INITIALLY DEFERRED
);

CREATE INDEX ON deliveries (order_id);
CREATE INDEX ON deliveries (date);

-- Status changes for later stages to consume, written in the transaction that makes them.
CREATE TABLE outbox (
    id uuid PRIMARY KEY DEFAULT uuidv7(),
    type text NOT NULL,
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE outbox;
DROP TABLE deliveries;
DROP TYPE delivery_status;
DROP TABLE trips;
DROP TABLE orders;
