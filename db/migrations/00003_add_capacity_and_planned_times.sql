-- +goose Up
-- 0 means not set yet. The API takes only a positive capacity.
ALTER TABLE vehicle_types ADD COLUMN capacity_kg integer NOT NULL DEFAULT 0 CHECK (capacity_kg >= 0);

ALTER TABLE deliveries ADD COLUMN planned_start time, ADD COLUMN planned_end time;

-- Deliveries already on a trip get the times SetTripDeliveries gives stops sent without times:
-- each stop starts at the later of its time_from and the previous stop's end (08:00 for the
-- first stop) and lasts 60 minutes.
WITH RECURSIVE numbered AS (
    SELECT id, trip_id, time_from, row_number() OVER (PARTITION BY trip_id ORDER BY trip_position) AS n
    FROM deliveries
    WHERE trip_id IS NOT NULL
), planned AS (
    SELECT id, trip_id, n, greatest(time '08:00', time_from) AS start
    FROM numbered
    WHERE n = 1
    UNION ALL
    SELECT numbered.id, numbered.trip_id, numbered.n, greatest(planned.start + interval '60 minutes', numbered.time_from)
    FROM planned JOIN numbered ON numbered.trip_id = planned.trip_id AND numbered.n = planned.n + 1
)
UPDATE deliveries
SET planned_start = planned.start, planned_end = planned.start + interval '60 minutes'
FROM planned
WHERE deliveries.id = planned.id;

ALTER TABLE deliveries
    ADD CHECK (planned_start < planned_end),
    ADD CHECK ((planned_start IS NOT NULL) = (trip_id IS NOT NULL)),
    ADD CHECK ((planned_end IS NOT NULL) = (trip_id IS NOT NULL));

-- +goose Down
ALTER TABLE deliveries DROP COLUMN planned_end, DROP COLUMN planned_start;
ALTER TABLE vehicle_types DROP COLUMN capacity_kg;
