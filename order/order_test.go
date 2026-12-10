package order_test

import (
	"cmp"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/gen/admin/v1/adminv1connect"
	"github.com/6igtree/delivery-management-api/order"
)

const (
	ordered   = adminv1.DeliveryStatus_DELIVERY_STATUS_ORDERED
	assigned  = adminv1.DeliveryStatus_DELIVERY_STATUS_ASSIGNED
	inTransit = adminv1.DeliveryStatus_DELIVERY_STATUS_IN_TRANSIT
	completed = adminv1.DeliveryStatus_DELIVERY_STATUS_COMPLETED
	absent    = adminv1.DeliveryStatus_DELIVERY_STATUS_ABSENT
	canceled  = adminv1.DeliveryStatus_DELIVERY_STATUS_CANCELED
)

func TestOrderService(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	m := e.master(t)

	first := input("2030-01-15", m.typeID)
	first.Pickup = &adminv1.Place{Name: "  warehouse　", Address: " 1-1 Minami "}
	first.TimeFrom, first.TimeTo = "09:00", "12:00"
	first.Memo = " fragile "
	created, err := e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{
		ShipperId:  m.shipperID,
		Deliveries: []*adminv1.DeliveryInput{first, input("2030-01-16", m.typeID)},
	})
	must(t, err)
	o := created.GetOrder()
	if len(o.GetDeliveries()) != 2 {
		t.Fatalf("created %v, want 2 deliveries", o)
	}
	trimmed := input("2030-01-15", m.typeID)
	trimmed.Pickup = &adminv1.Place{Name: "warehouse", Address: "1-1 Minami"}
	trimmed.TimeFrom, trimmed.TimeTo = "09:00", "12:00"
	trimmed.Memo = "fragile"
	d1 := &adminv1.Delivery{Id: o.GetDeliveries()[0].GetId(), OrderId: o.GetId(), Input: trimmed, Status: ordered}
	d2 := &adminv1.Delivery{Id: o.GetDeliveries()[1].GetId(), OrderId: o.GetId(), Input: input("2030-01-16", m.typeID), Status: ordered}
	want := &adminv1.Order{Id: o.GetId(), ShipperId: m.shipperID, Deliveries: []*adminv1.Delivery{d1, d2}}
	assertEqual(t, o, want)

	// An order is listed on every date it has a delivery on, with all its deliveries.
	var notListed *adminv1.Order
	assertEqual(t, e.order(t, "2030-01-15", o.GetId()), want)
	assertEqual(t, e.order(t, "2030-01-16", o.GetId()), want)
	assertEqual(t, e.order(t, "2030-01-17", o.GetId()), notListed)

	moved := input("2030-01-17", m.typeID)
	moved.TimeTo = "15:00"
	moved.Cargo.Quantity = 5
	updated, err := e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: d2.GetId(), Input: moved})
	must(t, err)
	d2.Input = moved
	assertEqual(t, updated.GetDelivery(), d2)
	assertEqual(t, e.order(t, "2030-01-16", o.GetId()), notListed)
	assertEqual(t, e.order(t, "2030-01-17", o.GetId()), want)

	// A failed create leaves nothing behind.
	_, err = e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{
		ShipperId:  m.shipperID,
		Deliveries: []*adminv1.DeliveryInput{input("2030-01-18", m.typeID), input("2030-01-18", uuid.NewString())},
	})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("create with an unknown vehicle type: %v", err)
	}
	listed, err := e.orders.ListOrders(ctx, &adminv1.ListOrdersRequest{Date: "2030-01-18"})
	must(t, err)
	if slices.ContainsFunc(listed.GetOrders(), func(o *adminv1.Order) bool { return o.GetShipperId() == m.shipperID }) {
		t.Errorf("a failed create left an order behind: %v", listed.GetOrders())
	}

	create := func(edit func(*adminv1.DeliveryInput)) error {
		in := input("2030-01-15", m.typeID)
		edit(in)
		return errOf(e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{ShipperId: m.shipperID, Deliveries: []*adminv1.DeliveryInput{in}}))
	}
	assertCodes(t, []codeCase{
		{"create without deliveries", errOf(e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{ShipperId: m.shipperID})), connect.CodeInvalidArgument},
		{"create with a malformed shipper id", errOf(e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{ShipperId: "s-1", Deliveries: []*adminv1.DeliveryInput{input("2030-01-15", m.typeID)}})), connect.CodeInvalidArgument},
		{"create for an unknown shipper", errOf(e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{ShipperId: uuid.NewString(), Deliveries: []*adminv1.DeliveryInput{input("2030-01-15", m.typeID)}})), connect.CodeInvalidArgument},
		{"create with an unknown vehicle type", create(func(in *adminv1.DeliveryInput) { in.VehicleTypeId = uuid.NewString() }), connect.CodeInvalidArgument},
		{"create with a blank pickup name", create(func(in *adminv1.DeliveryInput) { in.Pickup.Name = " 　" }), connect.CodeInvalidArgument},
		{"create with a blank dropoff address", create(func(in *adminv1.DeliveryInput) { in.Dropoff.Address = "" }), connect.CodeInvalidArgument},
		{"create with a blank cargo item", create(func(in *adminv1.DeliveryInput) { in.Cargo.Item = " " }), connect.CodeInvalidArgument},
		{"create with a malformed date", create(func(in *adminv1.DeliveryInput) { in.Date = "2030/01/15" }), connect.CodeInvalidArgument},
		{"create with a malformed time", create(func(in *adminv1.DeliveryInput) { in.TimeFrom = "9:00" }), connect.CodeInvalidArgument},
		{"create with a time window that ends first", create(func(in *adminv1.DeliveryInput) { in.TimeFrom, in.TimeTo = "12:00", "09:00" }), connect.CodeInvalidArgument},
		{"create with an empty time window", create(func(in *adminv1.DeliveryInput) { in.TimeFrom, in.TimeTo = "12:00", "12:00" }), connect.CodeInvalidArgument},
		{"create with no cargo", create(func(in *adminv1.DeliveryInput) { in.Cargo.Quantity = 0 }), connect.CodeInvalidArgument},
		{"create with a negative weight", create(func(in *adminv1.DeliveryInput) { in.Cargo.WeightKg = -1 }), connect.CodeInvalidArgument},
		{"list with a malformed date", errOf(e.orders.ListOrders(ctx, &adminv1.ListOrdersRequest{Date: "tomorrow"})), connect.CodeInvalidArgument},
		{"update with a malformed id", errOf(e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: "d-1", Input: moved})), connect.CodeInvalidArgument},
		{"update with a blank input", errOf(e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: d1.GetId()})), connect.CodeInvalidArgument},
		{"update a missing delivery", errOf(e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: uuid.NewString(), Input: moved})), connect.CodeNotFound},
		{"apply no event", errOf(e.orders.ApplyDeliveryEvent(ctx, &adminv1.ApplyDeliveryEventRequest{Id: d1.GetId()})), connect.CodeInvalidArgument},
		{"apply an event to a missing delivery", errOf(e.event(t, uuid.NewString(), adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL)), connect.CodeNotFound},
		{"load an ordered delivery", errOf(e.event(t, d1.GetId(), adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD)), connect.CodeFailedPrecondition},
	})

	wantCanceled := proto.CloneOf(d1)
	wantCanceled.Status = canceled
	got, err := e.event(t, d1.GetId(), adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL)
	must(t, err)
	assertEqual(t, got.GetDelivery(), wantCanceled)
	assertCodes(t, []codeCase{
		{"update a canceled delivery", errOf(e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: d1.GetId(), Input: moved})), connect.CodeFailedPrecondition},
	})
	assertOutbox(t, e.pool, d1.GetId(), "ordered>canceled:cancel")
	assertOutbox(t, e.pool, d2.GetId())
}

func TestTripService(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	m := e.master(t)
	const day = "2030-02-01"

	// a, b and f fit the trips. c needs another vehicle type and d is on another day.
	created, err := e.orders.CreateOrder(ctx, &adminv1.CreateOrderRequest{
		ShipperId: m.shipperID,
		Deliveries: []*adminv1.DeliveryInput{
			input(day, m.typeID), input(day, m.typeID), input(day, m.otherTypeID), input("2030-02-02", m.typeID), input(day, m.typeID),
		},
	})
	must(t, err)
	orderID := created.GetOrder().GetId()
	ids := make([]string, 5)
	for i, d := range created.GetOrder().GetDeliveries() {
		ids[i] = d.GetId()
	}
	a, b, c, d, f := ids[0], ids[1], ids[2], ids[3], ids[4]

	newTrip := func() *adminv1.Trip {
		res, err := e.trips.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: day, VehicleId: m.vehicleID, DriverId: m.driverID})
		must(t, err)
		tr := res.GetTrip()
		assertEqual(t, tr, &adminv1.Trip{Id: tr.GetId(), Date: day, VehicleId: m.vehicleID, DriverId: m.driverID})
		return tr
	}
	trip1, trip2 := newTrip(), newTrip()
	set := func(trip string, ids ...string) (*adminv1.SetTripDeliveriesResponse, error) {
		return e.trips.SetTripDeliveries(ctx, &adminv1.SetTripDeliveriesRequest{TripId: trip, DeliveryIds: ids})
	}
	assertTrips := func(want1, want2 []string) {
		t.Helper()
		res, err := e.trips.ListTrips(ctx, &adminv1.ListTripsRequest{Date: day})
		must(t, err)
		trip := func(id string, deliveries []string) *adminv1.Trip {
			return &adminv1.Trip{Id: id, Date: day, VehicleId: m.vehicleID, DriverId: m.driverID, DeliveryIds: deliveries}
		}
		assertListed(t, res.GetTrips(), trip(trip1.GetId(), want1), trip(trip2.GetId(), want2))
	}
	assertDelivery := func(id string, status adminv1.DeliveryStatus, trip string) {
		t.Helper()
		for _, got := range e.order(t, day, orderID).GetDeliveries() {
			if got.GetId() == id && (got.GetStatus() != status || got.GetTripId() != trip) {
				t.Errorf("delivery %s is %v in trip %q, want %v in trip %q", id, got.GetStatus(), got.GetTripId(), status, trip)
			}
		}
	}

	res, err := set(trip1.GetId(), a, b)
	must(t, err)
	assertEqual(t, res.GetTrip(), &adminv1.Trip{Id: trip1.GetId(), Date: day, VehicleId: m.vehicleID, DriverId: m.driverID, DeliveryIds: []string{a, b}})
	assertDelivery(a, assigned, trip1.GetId())
	assertDelivery(b, assigned, trip1.GetId())

	// Sending the same list again, or reordering it, changes no status.
	_, err = set(trip1.GetId(), a, b)
	must(t, err)
	_, err = set(trip1.GetId(), b, a)
	must(t, err)
	assertTrips([]string{b, a}, nil)
	assertOutbox(t, e.pool, a, "ordered>assigned:assign")
	assertOutbox(t, e.pool, b, "ordered>assigned:assign")

	assertCodes(t, []codeCase{
		{"set a delivery that needs another vehicle type", errOf(set(trip1.GetId(), b, a, f, c)), connect.CodeFailedPrecondition},
		{"set a delivery on another day", errOf(set(trip1.GetId(), b, a, d)), connect.CodeFailedPrecondition},
		{"set a delivery that is in another trip", errOf(set(trip2.GetId(), a)), connect.CodeFailedPrecondition},
		{"set a delivery twice", errOf(set(trip1.GetId(), a, a)), connect.CodeInvalidArgument},
		{"set a malformed delivery id", errOf(set(trip1.GetId(), "d-1")), connect.CodeInvalidArgument},
		{"set a missing delivery", errOf(set(trip1.GetId(), b, a, uuid.NewString())), connect.CodeNotFound},
		{"set on a malformed trip id", errOf(set("t-1", a)), connect.CodeInvalidArgument},
		{"set on a missing trip", errOf(set(uuid.NewString(), a)), connect.CodeNotFound},
		{"update an assigned delivery", errOf(e.orders.UpdateDelivery(ctx, &adminv1.UpdateDeliveryRequest{Id: a, Input: input(day, m.typeID)})), connect.CodeFailedPrecondition},
		{"create a trip with a malformed date", errOf(e.trips.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: "2030-02-30", VehicleId: m.vehicleID, DriverId: m.driverID})), connect.CodeInvalidArgument},
		{"create a trip with an unknown vehicle", errOf(e.trips.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: day, VehicleId: uuid.NewString(), DriverId: m.driverID})), connect.CodeInvalidArgument},
		{"create a trip with an unknown driver", errOf(e.trips.CreateTrip(ctx, &adminv1.CreateTripRequest{Date: day, VehicleId: m.vehicleID, DriverId: uuid.NewString()})), connect.CodeInvalidArgument},
		{"list trips with a malformed date", errOf(e.trips.ListTrips(ctx, &adminv1.ListTripsRequest{Date: "02/01"})), connect.CodeInvalidArgument},
	})
	// The refused calls changed nothing, not even f, which came before the delivery that failed.
	assertTrips([]string{b, a}, nil)
	assertDelivery(f, ordered, "")
	assertOutbox(t, e.pool, f)

	// A loaded delivery stays in its trip.
	loaded, err := e.event(t, a, adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD)
	must(t, err)
	if got := loaded.GetDelivery(); got.GetStatus() != inTransit || got.GetTripId() != trip1.GetId() {
		t.Errorf("loaded delivery is %v in trip %q", got.GetStatus(), got.GetTripId())
	}
	assertCodes(t, []codeCase{
		{"drop a delivery in transit", errOf(set(trip1.GetId(), b)), connect.CodeFailedPrecondition},
	})

	// Dropping an assigned delivery returns it to ordered.
	res, err = set(trip1.GetId(), a)
	must(t, err)
	assertEqual(t, res.GetTrip(), &adminv1.Trip{Id: trip1.GetId(), Date: day, VehicleId: m.vehicleID, DriverId: m.driverID, DeliveryIds: []string{a}})
	assertDelivery(b, ordered, "")

	_, err = e.event(t, a, adminv1.DeliveryEvent_DELIVERY_EVENT_COMPLETE)
	must(t, err)
	assertDelivery(a, completed, trip1.GetId())
	_, err = set(trip1.GetId(), a)
	must(t, err)
	assertCodes(t, []codeCase{
		{"complete a completed delivery", errOf(e.event(t, a, adminv1.DeliveryEvent_DELIVERY_EVENT_COMPLETE)), connect.CodeFailedPrecondition},
		{"cancel a completed delivery", errOf(e.event(t, a, adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL)), connect.CodeFailedPrecondition},
		{"drop a completed delivery", errOf(set(trip1.GetId())), connect.CodeFailedPrecondition},
	})

	// Canceling an assigned delivery takes it out of its trip.
	_, err = set(trip2.GetId(), b, f)
	must(t, err)
	got, err := e.event(t, b, adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL)
	must(t, err)
	if got.GetDelivery().GetStatus() != canceled || got.GetDelivery().GetTripId() != "" {
		t.Errorf("canceled delivery is %v in trip %q", got.GetDelivery().GetStatus(), got.GetDelivery().GetTripId())
	}
	assertTrips([]string{a}, []string{f})
	assertCodes(t, []codeCase{
		{"set a canceled delivery", errOf(set(trip2.GetId(), f, b)), connect.CodeFailedPrecondition},
	})

	_, err = e.event(t, f, adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD)
	must(t, err)
	_, err = e.event(t, f, adminv1.DeliveryEvent_DELIVERY_EVENT_ABSENT)
	must(t, err)
	assertDelivery(f, absent, trip2.GetId())

	assertOutbox(t, e.pool, a, "ordered>assigned:assign", "assigned>in_transit:load", "in_transit>completed:complete")
	assertOutbox(t, e.pool, b, "ordered>assigned:assign", "assigned>ordered:unassign", "ordered>assigned:assign", "assigned>canceled:cancel")
	assertOutbox(t, e.pool, f, "ordered>assigned:assign", "assigned>in_transit:load", "in_transit>absent:absent")
	assertOutbox(t, e.pool, c)
	assertOutbox(t, e.pool, d)
}

type env struct {
	orders adminv1connect.OrderServiceClient
	trips  adminv1connect.TripServiceClient
	pool   *pgxpool.Pool
}

// newEnv serves the order handler over HTTP, backed by the Postgres at DATABASE_URL
// (default: the one in compose.yaml). The schema must already be migrated.
func newEnv(t *testing.T) env {
	t.Helper()
	url := cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery")
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("Postgres is not reachable; start it with docker compose up -d --wait: %v", err)
	}

	h := &order.Handler{Pool: pool}
	server := connect.NewServer()
	adminv1connect.RegisterOrderServiceHandler(server, h)
	adminv1connect.RegisterTripServiceHandler(server, h)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
	return env{orders: adminv1connect.NewOrderServiceClient(c), trips: adminv1connect.NewTripServiceClient(c), pool: pool}
}

type masterData struct {
	shipperID, typeID, otherTypeID, vehicleID, driverID string
}

// master registers a shipper, a vehicle of one type, another vehicle type, and a driver.
func (e env) master(t *testing.T) masterData {
	t.Helper()
	ctx := t.Context()
	q := db.New(e.pool)
	run := rand.Text()
	s, err := q.CreateShipper(ctx, "shipper "+run)
	must(t, err)
	vt, err := q.CreateVehicleType(ctx, "type "+run)
	must(t, err)
	other, err := q.CreateVehicleType(ctx, "other type "+run)
	must(t, err)
	v, err := q.CreateVehicle(ctx, db.CreateVehicleParams{Name: "vehicle " + run, VehicleTypeID: vt.ID})
	must(t, err)
	d, err := q.CreateDriver(ctx, "driver "+run)
	must(t, err)
	return masterData{
		shipperID: s.ID.String(), typeID: vt.ID.String(), otherTypeID: other.ID.String(),
		vehicleID: v.ID.String(), driverID: d.ID.String(),
	}
}

// order returns the order with id as ListOrders lists it on date, or nil.
func (e env) order(t *testing.T, date, id string) *adminv1.Order {
	t.Helper()
	res, err := e.orders.ListOrders(t.Context(), &adminv1.ListOrdersRequest{Date: date})
	must(t, err)
	i := slices.IndexFunc(res.GetOrders(), func(o *adminv1.Order) bool { return o.GetId() == id })
	if i < 0 {
		return nil
	}
	return res.GetOrders()[i]
}

func (e env) event(t *testing.T, id string, ev adminv1.DeliveryEvent) (*adminv1.ApplyDeliveryEventResponse, error) {
	return e.orders.ApplyDeliveryEvent(t.Context(), &adminv1.ApplyDeliveryEventRequest{Id: id, Event: ev})
}

func input(date, typeID string) *adminv1.DeliveryInput {
	return &adminv1.DeliveryInput{
		Pickup:        &adminv1.Place{Name: "warehouse", Address: "1-1 Minami"},
		Dropoff:       &adminv1.Place{Name: "store", Address: "2-2 Kita"},
		Date:          date,
		Cargo:         &adminv1.Cargo{Item: "boxes", Quantity: 3, WeightKg: 40},
		VehicleTypeId: typeID,
	}
}

// assertOutbox checks the status changes written for a delivery, oldest first, as from>to:event.
func assertOutbox(t *testing.T, pool *pgxpool.Pool, deliveryID string, want ...string) {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT payload->>'from' || '>' || (payload->>'to') || ':' || (payload->>'event')
		FROM outbox
		WHERE type = 'delivery.status_changed' AND payload->>'delivery_id' = $1
		ORDER BY id`, deliveryID)
	must(t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	if !slices.Equal(got, want) {
		t.Errorf("outbox for %s = %q, want %q", deliveryID, got, want)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertEqual(t *testing.T, got, want proto.Message) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// assertListed checks that list holds want, in that order. The database keeps rows from
// earlier runs, so rows with other ids are skipped.
func assertListed[M interface {
	proto.Message
	GetId() string
}](t *testing.T, list []M, want ...M) {
	t.Helper()
	got := slices.DeleteFunc(slices.Clone(list), func(m M) bool {
		return !slices.ContainsFunc(want, func(w M) bool { return w.GetId() == m.GetId() })
	})
	if !slices.EqualFunc(got, want, func(a, b M) bool { return proto.Equal(a, b) }) {
		t.Errorf("listed %v, want %v", got, want)
	}
}

type codeCase struct {
	name string
	err  error
	want connect.Code
}

func errOf[T any](_ T, err error) error { return err }

func assertCodes(t *testing.T, cases []codeCase) {
	t.Helper()
	for _, c := range cases {
		if got := connect.CodeOf(c.err); got != c.want {
			t.Errorf("%s: code = %v, want %v (err: %v)", c.name, got, c.want, c.err)
		}
	}
}
