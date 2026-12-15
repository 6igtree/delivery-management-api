// Command seed fills the local dev database with one fictional busy day and a few recurring
// orders, through the same handlers the API serves. Running it again for the same date replaces
// that day and keeps the recurring orders, unless the ledger has booked deliveries on that day.
package main

import (
	"cmp"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"cloud.google.com/go/civil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/master"
	"github.com/6igtree/delivery-management-api/order"
)

const devDatabase = "delivery"

func main() {
	today := civil.DateOf(time.Now().In(time.FixedZone("JST", 9*60*60)))
	date := flag.String("date", today.String(), "the day to fill, YYYY-MM-DD")
	reset := flag.Bool("reset", false, "empty every table first")
	flag.Parse()
	day, err := civil.ParseDate(*date)
	if err != nil {
		log.Fatalf("-date: %v", err)
	}

	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery"))
	if err != nil {
		log.Fatal(err)
	}
	if host := cfg.ConnConfig.Host; !slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, host) || cfg.ConnConfig.Database != devDatabase {
		log.Fatalf("refusing to write to database %q on %s: seed only writes to the local dev database %q", cfg.ConnConfig.Database, host, devDatabase)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if *reset {
		if err := emptyTables(ctx, pool); err != nil {
			log.Fatal(err)
		}
	}
	m, err := ensureMasters(ctx, &master.Handler{Queries: db.New(pool)})
	if err != nil {
		log.Fatal(err)
	}
	if err := clearDay(ctx, pool, *date); err != nil {
		log.Fatal(err)
	}
	p := newPlan()
	h := &order.Handler{Pool: pool}
	if err := seedDay(ctx, h, m, *date, p); err != nil {
		log.Fatal(err)
	}
	n, err := ensureRecurringOrders(ctx, h, m, day)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("seeded %s: %d orders, %d deliveries, %d trips, %d new recurring orders", *date, len(p.orders), len(p.deliveries), len(p.trips), n)
}

// emptyTables empties every table but goose's, the ledger's included.
func emptyTables(ctx context.Context, pool *pgxpool.Pool) error {
	var tables string
	err := pool.QueryRow(ctx, `
		SELECT string_agg(format('%I.%I', schemaname, tablename), ', ')
		FROM pg_tables
		WHERE schemaname IN ('public', 'ledger') AND tablename <> 'goose_db_version'`).Scan(&tables)
	if err != nil {
		return err
	}
	_, err = pool.Exec(ctx, "TRUNCATE "+tables)
	return err
}

// clearDay deletes the deliveries and trips on date, the orders left without deliveries, and
// the outbox events of those deliveries. It deletes nothing when the ledger has booked one of those
// deliveries, because the ledger keeps its entries.
func clearDay(ctx context.Context, pool *pgxpool.Pool, date string) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM outbox WHERE payload->>'delivery_id' IN (SELECT id::text FROM deliveries WHERE date = $1)`, date); err != nil {
			return err
		}
		// The ledger writer can no longer book the deleted events, so the count is final.
		var booked int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ledger.journal_entries WHERE delivery_id IN (SELECT id FROM deliveries WHERE date = $1)`, date).Scan(&booked); err != nil {
			return err
		}
		if booked > 0 {
			return fmt.Errorf("the ledger has %d entries for deliveries on %s and keeps them; run seed with -reset to empty every table", booked, date)
		}
		for _, q := range []string{
			`CREATE TEMP TABLE day_orders ON COMMIT DROP AS SELECT DISTINCT order_id FROM deliveries WHERE date = $1`,
			`DELETE FROM deliveries WHERE date = $1`,
			`DELETE FROM trips WHERE date = $1`,
		} {
			if _, err := tx.Exec(ctx, q, date); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `
			DELETE FROM orders
			WHERE id IN (SELECT order_id FROM day_orders)
				AND NOT EXISTS (SELECT FROM deliveries WHERE order_id = orders.id)`)
		return err
	})
}

// masterIDs holds the ids of the master rows, indexed like the master data in plan.go.
type masterIDs struct {
	shippers, vehicleTypes, vehicles, drivers []string
}

// ensureMasters creates the master rows that do not exist yet and reuses the others by name.
func ensureMasters(ctx context.Context, h *master.Handler) (masterIDs, error) {
	var m masterIDs
	ss, err := h.ListShippers(ctx, &adminv1.ListShippersRequest{})
	if err != nil {
		return m, err
	}
	for _, name := range shippers {
		id, err := ensure(ss.GetShippers(), name, func() (*adminv1.Shipper, error) {
			res, err := h.CreateShipper(ctx, &adminv1.CreateShipperRequest{Name: name})
			return res.GetShipper(), err
		})
		if err != nil {
			return m, err
		}
		m.shippers = append(m.shippers, id)
	}

	ds, err := h.ListDrivers(ctx, &adminv1.ListDriversRequest{})
	if err != nil {
		return m, err
	}
	for _, name := range drivers {
		id, err := ensure(ds.GetDrivers(), name, func() (*adminv1.Driver, error) {
			res, err := h.CreateDriver(ctx, &adminv1.CreateDriverRequest{Name: name})
			return res.GetDriver(), err
		})
		if err != nil {
			return m, err
		}
		m.drivers = append(m.drivers, id)
	}

	vts, err := h.ListVehicleTypes(ctx, &adminv1.ListVehicleTypesRequest{})
	if err != nil {
		return m, err
	}
	for _, vt := range vehicleTypes {
		id, err := ensure(vts.GetVehicleTypes(), vt.name, func() (*adminv1.VehicleType, error) {
			res, err := h.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: vt.name, CapacityKg: vt.capacityKg})
			return res.GetVehicleType(), err
		})
		if err != nil {
			return m, err
		}
		m.vehicleTypes = append(m.vehicleTypes, id)
	}

	vs, err := h.ListVehicles(ctx, &adminv1.ListVehiclesRequest{})
	if err != nil {
		return m, err
	}
	for _, v := range vehicles {
		id, err := ensure(vs.GetVehicles(), v.name, func() (*adminv1.Vehicle, error) {
			res, err := h.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: v.name, VehicleTypeId: m.vehicleTypes[v.vehicleType]})
			return res.GetVehicle(), err
		})
		if err != nil {
			return m, err
		}
		m.vehicles = append(m.vehicles, id)
	}
	return m, nil
}

type named interface {
	GetId() string
	GetName() string
}

// ensure returns the id of the row in existing named name, or of the row create makes.
func ensure[T named](existing []T, name string, create func() (T, error)) (string, error) {
	if i := slices.IndexFunc(existing, func(r T) bool { return r.GetName() == name }); i >= 0 {
		return existing[i].GetId(), nil
	}
	created, err := create()
	if err != nil {
		return "", fmt.Errorf("create %s: %w", name, err)
	}
	return created.GetId(), nil
}

// eventsTo lists the events that take an assigned delivery to each status.
var eventsTo = map[adminv1.DeliveryStatus][]adminv1.DeliveryEvent{
	adminv1.DeliveryStatus_DELIVERY_STATUS_IN_TRANSIT: {adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD},
	adminv1.DeliveryStatus_DELIVERY_STATUS_COMPLETED:  {adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD, adminv1.DeliveryEvent_DELIVERY_EVENT_COMPLETE},
	adminv1.DeliveryStatus_DELIVERY_STATUS_ABSENT:     {adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD, adminv1.DeliveryEvent_DELIVERY_EVENT_ABSENT},
}

// seedDay creates p's orders, puts their deliveries on p's trips, and moves each delivery to its
// status with the events drivers send.
func seedDay(ctx context.Context, h *order.Handler, m masterIDs, date string, p plan) error {
	ids := make([]string, len(p.deliveries)) // delivery ids, indexed like p.deliveries
	for _, o := range p.orders {
		req := &adminv1.CreateOrderRequest{ShipperId: m.shippers[p.deliveries[o[0]].shipper]}
		for _, i := range o {
			req.Deliveries = append(req.Deliveries, p.deliveries[i].input(date, m))
		}
		res, err := h.CreateOrder(ctx, req)
		if err != nil {
			return fmt.Errorf("create order: %w", err)
		}
		for k, d := range res.GetOrder().GetDeliveries() {
			ids[o[k]] = d.GetId()
		}
	}

	for _, t := range p.trips {
		res, err := h.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: date, VehicleId: m.vehicles[t.vehicle], DriverId: m.drivers[t.driver]})
		if err != nil {
			return fmt.Errorf("create trip: %w", err)
		}
		req := &adminv1.SetTripDeliveriesRequest{TripId: res.GetTrip().GetId()}
		for _, s := range t.stops {
			req.Stops = append(req.Stops, &adminv1.TripStop{DeliveryId: ids[s.delivery], PlannedStart: s.start.String(), PlannedEnd: s.end.String()})
		}
		if _, err := h.SetTripDeliveries(ctx, req); err != nil {
			return fmt.Errorf("set trip deliveries: %w", err)
		}
	}

	for i, d := range p.deliveries {
		for _, ev := range eventsTo[d.status] {
			if _, err := h.ApplyDeliveryEvent(ctx, &adminv1.ApplyDeliveryEventRequest{Id: ids[i], Event: ev}); err != nil {
				return fmt.Errorf("apply %s: %w", ev, err)
			}
		}
	}
	return nil
}

// ensureRecurringOrders creates the recurring orders in plan.go that do not exist yet, starting on
// date, and returns how many it created.
func ensureRecurringOrders(ctx context.Context, h *order.Handler, m masterIDs, date civil.Date) (int, error) {
	existing, err := h.ListRecurringOrders(ctx, &adminv1.ListRecurringOrdersRequest{})
	if err != nil {
		return 0, err
	}
	created := 0
	for _, r := range recurringOrders {
		req := &adminv1.CreateRecurringOrderRequest{
			ShipperId: m.shippers[r.deliveries[0].shipper],
			Weekdays:  r.weekdays,
			ValidFrom: date.String(),
		}
		if r.days > 0 {
			req.ValidUntil = date.AddDays(r.days - 1).String()
		}
		for _, d := range r.deliveries {
			req.Deliveries = append(req.Deliveries, d.recurringInput(m))
		}
		if slices.ContainsFunc(existing.GetRecurringOrders(), func(e *adminv1.RecurringOrder) bool { return sameRecurring(e, req) }) {
			continue
		}
		if _, err := h.CreateRecurringOrder(ctx, req); err != nil {
			return created, fmt.Errorf("create recurring order: %w", err)
		}
		created++
	}
	return created, nil
}

// sameRecurring reports whether r has req's shipper, weekdays and deliveries.
func sameRecurring(r *adminv1.RecurringOrder, req *adminv1.CreateRecurringOrderRequest) bool {
	return r.GetShipperId() == req.GetShipperId() &&
		slices.Equal(r.GetWeekdays(), req.GetWeekdays()) &&
		slices.EqualFunc(r.GetDeliveries(), req.GetDeliveries(), func(a, b *adminv1.RecurringDelivery) bool { return proto.Equal(a, b) })
}

func (d delivery) input(date string, m masterIDs) *adminv1.DeliveryInput {
	in := &adminv1.DeliveryInput{
		Pickup:        &adminv1.Place{Name: d.pickup.name, Address: d.pickup.address},
		Dropoff:       &adminv1.Place{Name: d.dropoff.name, Address: d.dropoff.address},
		Date:          date,
		Cargo:         &adminv1.Cargo{Item: d.item, Quantity: d.quantity, WeightKg: d.weightKg},
		VehicleTypeId: m.vehicleTypes[d.vehicleType],
		Memo:          d.memo,
		FareYen:       d.fareYen(),
	}
	if d.window != nil {
		in.TimeFrom, in.TimeTo = d.window.from.String(), d.window.to.String()
	}
	return in
}

func (d delivery) recurringInput(m masterIDs) *adminv1.RecurringDelivery {
	in := d.input("", m)
	return &adminv1.RecurringDelivery{
		Pickup: in.Pickup, Dropoff: in.Dropoff, TimeFrom: in.TimeFrom, TimeTo: in.TimeTo,
		Cargo: in.Cargo, VehicleTypeId: in.VehicleTypeId, Memo: in.Memo, FareYen: in.FareYen,
	}
}
