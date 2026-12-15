package ledger

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/6igtree/delivery-management-api/db"
	"github.com/6igtree/delivery-management-api/db/dbtest"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/order"
)

func TestWriterBooksCompletedDeliveries(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	q := db.New(f.pool)
	run := rand.Text()
	v, err := q.CreateVehicle(ctx, db.CreateVehicleParams{Name: "vehicle " + run, VehicleTypeID: f.typeID})
	must(t, err)
	dr, err := q.CreateDriver(ctx, "driver "+run)
	must(t, err)

	h := &order.Handler{Pool: f.pool}
	const day = "2030-05-01"
	in := func(fare int64) *adminv1.DeliveryInput {
		return &adminv1.DeliveryInput{
			Pickup: &adminv1.Place{Name: "倉庫", Address: "1-1 Minami"}, Dropoff: &adminv1.Place{Name: "店", Address: "2-2 Kita"},
			Date: day, Cargo: &adminv1.Cargo{Item: "boxes", Quantity: 1}, VehicleTypeId: f.typeID.String(), FareYen: fare,
		}
	}
	created, err := h.CreateOrder(ctx, &adminv1.CreateOrderRequest{
		ShipperId: f.shipperID.String(), Deliveries: []*adminv1.DeliveryInput{in(12000), in(8000), in(5000)},
	})
	must(t, err)
	ds := created.GetOrder().GetDeliveries()
	done, missed, canceled := ds[0].GetId(), ds[1].GetId(), ds[2].GetId()
	trip, err := h.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: day, VehicleId: v.ID.String(), DriverId: dr.ID.String()})
	must(t, err)
	_, err = h.SetTripDeliveries(ctx, &adminv1.SetTripDeliveriesRequest{
		TripId: trip.GetTrip().GetId(), Stops: []*adminv1.TripStop{{DeliveryId: done}, {DeliveryId: missed}},
	})
	must(t, err)
	for _, step := range []struct {
		id string
		ev adminv1.DeliveryEvent
	}{
		{done, adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD},
		{done, adminv1.DeliveryEvent_DELIVERY_EVENT_COMPLETE},
		{missed, adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD},
		{missed, adminv1.DeliveryEvent_DELIVERY_EVENT_ABSENT},
		{canceled, adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL},
	} {
		_, err := h.ApplyDeliveryEvent(ctx, &adminv1.ApplyDeliveryEventRequest{Id: step.id, Event: step.ev})
		must(t, err)
	}

	drain(t, f.pool, batchSize)
	var completedAt time.Time
	err = f.pool.QueryRow(ctx, `SELECT created_at FROM outbox WHERE payload->>'delivery_id' = $1 AND payload->>'to' = 'completed'`, done).Scan(&completedAt)
	must(t, err)
	assertEntries(t, f.pool, uuid.MustParse(done), sale(civil.DateOf(completedAt.In(jst)), "倉庫→店", 12000, f.shipperID))
	assertEntries(t, f.pool, uuid.MustParse(missed))
	assertEntries(t, f.pool, uuid.MustParse(canceled))
	for _, id := range []string{done, missed, canceled} {
		rows, err := f.pool.Query(ctx, `SELECT id FROM outbox WHERE payload->>'delivery_id' = $1`, id)
		must(t, err)
		events, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		must(t, err)
		for _, ev := range events {
			assertState(t, f.pool, ev, "processed")
		}
	}
}

func TestWriterBooksEachEventOnce(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	at := time.Date(2030, 5, 2, 3, 0, 0, 0, time.UTC)
	d := f.delivery(t, 12000)
	ev := f.completed(t, d, at)
	want := sale(civil.Date{Year: 2030, Month: 5, Day: 2}, "warehouse→store", 12000, f.shipperID)

	drain(t, f.pool, batchSize)
	drain(t, f.pool, batchSize)
	assertEntries(t, f.pool, d, want)

	// An event processed again, say after its mark was lost, books nothing more.
	_, err := f.pool.Exec(ctx, `UPDATE outbox SET processed_at = NULL WHERE id = $1`, ev)
	must(t, err)
	drain(t, f.pool, batchSize)
	assertEntries(t, f.pool, d, want)
	assertState(t, f.pool, ev, "processed")

	// Writers running side by side book each event once.
	deliveries := make([]uuid.UUID, 30)
	for i := range deliveries {
		deliveries[i] = f.delivery(t, 1000+int64(i))
		f.completed(t, deliveries[i], at)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			for {
				n, err := bookBatch(ctx, f.pool, 4)
				if err != nil {
					t.Error(err)
					return
				}
				if n == 0 {
					return
				}
			}
		})
	}
	wg.Wait()
	for i, d := range deliveries {
		assertEntries(t, f.pool, d, sale(civil.Date{Year: 2030, Month: 5, Day: 2}, "warehouse→store", 1000+int64(i), f.shipperID))
	}
}

func TestWriterBooksOldestFirst(t *testing.T) {
	f := newFixture(t)
	drain(t, f.pool, batchSize) // events other tests left
	ids := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	deliveries := make([]uuid.UUID, len(ids))
	// Insert the newest event first.
	for i := len(ids) - 1; i >= 0; i-- {
		deliveries[i] = f.delivery(t, 12000)
		f.eventWithID(t, ids[i], order.StatusChangedType, completion(deliveries[i]), time.Now())
	}

	drain(t, f.pool, 1)
	var booked []time.Time
	for _, d := range deliveries {
		var at time.Time
		must(t, f.pool.QueryRow(t.Context(), `SELECT created_at FROM ledger.journal_entries WHERE delivery_id = $1`, d).Scan(&at))
		booked = append(booked, at)
	}
	if !slices.IsSortedFunc(booked, time.Time.Compare) {
		t.Errorf("events oldest first were booked at %v, want ascending", booked)
	}
}

func TestWriterSetsAsidePoisonEvents(t *testing.T) {
	f := newFixture(t)
	now := time.Now()
	malformed := f.event(t, order.StatusChangedType, []byte(`{"delivery_id": 7}`), now)
	missing := f.completed(t, uuid.New(), now)
	d := f.delivery(t, 12000)
	good := f.completed(t, d, now)

	drain(t, f.pool, batchSize)
	for range 2 {
		assertState(t, f.pool, malformed, "failed")
		assertState(t, f.pool, missing, "failed")
		assertState(t, f.pool, good, "processed")
		assertEntries(t, f.pool, d, sale(civil.DateOf(now.In(jst)), "warehouse→store", 12000, f.shipperID))
		// Failed events stay set aside.
		drain(t, f.pool, batchSize)
	}
}

func TestWriterSkipsDeliveriesWithoutFares(t *testing.T) {
	f := newFixture(t)
	d := f.delivery(t, 0)
	ev := f.completed(t, d, time.Now())
	drain(t, f.pool, batchSize)
	assertEntries(t, f.pool, d)
	assertState(t, f.pool, ev, "processed")
}

func TestLedgerIsAppendOnly(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	d := f.delivery(t, 12000)
	at := time.Date(2030, 5, 3, 3, 0, 0, 0, time.UTC)
	f.completed(t, d, at)
	drain(t, f.pool, batchSize)

	for _, sql := range []string{
		`UPDATE ledger.journal_entries SET description = 'changed' WHERE delivery_id = $1`,
		`DELETE FROM ledger.journal_lines WHERE journal_entry_id IN (SELECT id FROM ledger.journal_entries WHERE delivery_id = $1)`,
		`DELETE FROM ledger.journal_entries WHERE delivery_id = $1`,
	} {
		if _, err := f.pool.Exec(ctx, sql, d); err == nil {
			t.Errorf("%s: no error, want the ledger to refuse it", sql)
		}
	}
	assertEntries(t, f.pool, d, sale(civil.Date{Year: 2030, Month: 5, Day: 3}, "warehouse→store", 12000, f.shipperID))
}

func TestRunStopsWhenCanceled(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		Run(ctx, f.pool, 10*time.Millisecond)
		close(stopped)
	}()

	d := f.delivery(t, 12000)
	at := time.Date(2030, 5, 4, 3, 0, 0, 0, time.UTC)
	f.completed(t, d, at)
	want := []string{sale(civil.Date{Year: 2030, Month: 5, Day: 4}, "warehouse→store", 12000, f.shipperID)}
	for deadline := time.Now().Add(10 * time.Second); !slices.Equal(entries(t, f.pool, d), want); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("Run has not booked the event: entries %q", entries(t, f.pool, d))
		}
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after its context was canceled")
	}
}

// fixture is a shipper and a vehicle type of one test, on the test database.
type fixture struct {
	pool              *pgxpool.Pool
	shipperID, typeID uuid.UUID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	pool := dbtest.Pool(t)
	q := db.New(pool)
	run := rand.Text()
	s, err := q.CreateShipper(t.Context(), "shipper "+run)
	must(t, err)
	vt, err := q.CreateVehicleType(t.Context(), db.CreateVehicleTypeParams{Name: "type " + run, CapacityKg: 2000})
	must(t, err)
	return fixture{pool: pool, shipperID: s.ID, typeID: vt.ID}
}

// delivery inserts an order with one delivery from warehouse to store at fareYen and returns the
// delivery's id.
func (f fixture) delivery(t *testing.T, fareYen int64) uuid.UUID {
	t.Helper()
	q := db.New(f.pool)
	o, err := q.CreateOrder(t.Context(), db.CreateOrderParams{ShipperID: f.shipperID})
	must(t, err)
	d, err := q.CreateDelivery(t.Context(), db.CreateDeliveryParams{
		OrderID: o.ID, PickupName: "warehouse", PickupAddress: "1-1 Minami", DropoffName: "store", DropoffAddress: "2-2 Kita",
		Date: pgDate(civil.Date{Year: 2030, Month: 5, Day: 1}), CargoItem: "boxes", CargoQuantity: 1, VehicleTypeID: f.typeID, FareYen: fareYen,
	})
	must(t, err)
	return d.ID
}

// completed writes the outbox event of delivery's completion at the time at and returns its id.
func (f fixture) completed(t *testing.T, delivery uuid.UUID, at time.Time) uuid.UUID {
	t.Helper()
	return f.event(t, order.StatusChangedType, completion(delivery), at)
}

func completion(delivery uuid.UUID) []byte {
	payload, err := json.Marshal(order.StatusChanged{DeliveryID: delivery, From: db.DeliveryStatusInTransit, To: db.DeliveryStatusCompleted, Event: "complete"})
	if err != nil {
		panic(err)
	}
	return payload
}

func (f fixture) event(t *testing.T, typ string, payload []byte, at time.Time) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	must(t, f.pool.QueryRow(t.Context(), `INSERT INTO outbox (type, payload, created_at) VALUES ($1, $2, $3) RETURNING id`, typ, payload, at).Scan(&id))
	return id
}

func (f fixture) eventWithID(t *testing.T, id uuid.UUID, typ string, payload []byte, at time.Time) {
	t.Helper()
	_, err := f.pool.Exec(t.Context(), `INSERT INTO outbox (id, type, payload, created_at) VALUES ($1, $2, $3, $4)`, id, typ, payload, at)
	must(t, err)
}

// drain books events in batches of size until none are left.
func drain(t *testing.T, pool *pgxpool.Pool, size int32) {
	t.Helper()
	for {
		n, err := bookBatch(t.Context(), pool, size)
		must(t, err)
		if n == 0 {
			return
		}
	}
}

// sale is how entries lists the entry a completed delivery books.
func sale(on civil.Date, places string, yen int64, shipper uuid.UUID) string {
	return fmt.Sprintf("%s 配送完了 %s: debit accounts_receivable %d %s, credit sales %d %s", on, places, yen, shipper, yen, shipper)
}

// entries lists the entries booked for delivery, oldest first, each as
// "booked_on description: side account amount shipper, …".
func entries(t *testing.T, pool *pgxpool.Pool, delivery uuid.UUID) []string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT e.booked_on::text || ' ' || e.description || ': ' ||
			string_agg(l.side || ' ' || l.account || ' ' || l.amount_yen || ' ' || l.shipper_id, ', ' ORDER BY l.id)
		FROM ledger.journal_entries e JOIN ledger.journal_lines l ON l.journal_entry_id = e.id
		WHERE e.delivery_id = $1
		GROUP BY e.id
		ORDER BY e.id`, delivery)
	must(t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	return got
}

func assertEntries(t *testing.T, pool *pgxpool.Pool, delivery uuid.UUID, want ...string) {
	t.Helper()
	if got := entries(t, pool, delivery); !slices.Equal(got, want) {
		t.Errorf("entries for %s = %q, want %q", delivery, got, want)
	}
}

// assertState checks how the writer left an outbox event: pending, processed, or failed with an
// error.
func assertState(t *testing.T, pool *pgxpool.Pool, event uuid.UUID, want string) {
	t.Helper()
	var state, reason string
	err := pool.QueryRow(t.Context(), `
		SELECT CASE WHEN processed_at IS NULL THEN 'pending' WHEN error IS NULL THEN 'processed' ELSE 'failed' END, coalesce(error, '')
		FROM outbox WHERE id = $1`, event).Scan(&state, &reason)
	must(t, err)
	if state != want || (state == "failed") != (reason != "") {
		t.Errorf("event %s is %s (error %q), want %s", event, state, reason, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
