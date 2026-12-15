package order_test

import (
	"slices"
	"sync"
	"testing"

	"cloud.google.com/go/civil"
	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/order"
)

const (
	monday    = adminv1.Weekday_WEEKDAY_MONDAY
	tuesday   = adminv1.Weekday_WEEKDAY_TUESDAY
	wednesday = adminv1.Weekday_WEEKDAY_WEDNESDAY
	thursday  = adminv1.Weekday_WEEKDAY_THURSDAY
	friday    = adminv1.Weekday_WEEKDAY_FRIDAY
	saturday  = adminv1.Weekday_WEEKDAY_SATURDAY
	sunday    = adminv1.Weekday_WEEKDAY_SUNDAY
)

var everyDay = []adminv1.Weekday{monday, tuesday, wednesday, thursday, friday, saturday, sunday}

func TestRecurringOrderService(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	m := e.master(t)

	first := recurringDelivery(m.typeID)
	first.Pickup = &adminv1.Place{Name: "  warehouse　", Address: " 1-1 Minami "}
	first.TimeFrom, first.TimeTo = "09:00", "12:00"
	first.Memo = " back door "
	created, err := e.recurring.CreateRecurringOrder(ctx, &adminv1.CreateRecurringOrderRequest{
		ShipperId:  m.shipperID,
		Weekdays:   []adminv1.Weekday{friday, monday},
		ValidFrom:  "2030-04-01",
		Deliveries: []*adminv1.RecurringDelivery{first, recurringDelivery(m.otherTypeID)},
	})
	must(t, err)
	trimmed := recurringDelivery(m.typeID)
	trimmed.Pickup = &adminv1.Place{Name: "warehouse", Address: "1-1 Minami"}
	trimmed.TimeFrom, trimmed.TimeTo = "09:00", "12:00"
	trimmed.Memo = "back door"
	want := &adminv1.RecurringOrder{
		Id:         created.GetRecurringOrder().GetId(),
		ShipperId:  m.shipperID,
		Weekdays:   []adminv1.Weekday{monday, friday},
		ValidFrom:  "2030-04-01",
		Active:     true,
		Deliveries: []*adminv1.RecurringDelivery{trimmed, recurringDelivery(m.otherTypeID)},
	}
	assertEqual(t, created.GetRecurringOrder(), want)
	e.assertRecurring(t, want)

	// An update replaces every field and the deliveries.
	replaced := &adminv1.RecurringOrder{
		Id:         want.GetId(),
		ShipperId:  m.shipperID,
		Weekdays:   []adminv1.Weekday{sunday},
		ValidFrom:  "2030-04-02",
		ValidUntil: "2030-04-30",
		Deliveries: []*adminv1.RecurringDelivery{recurringDelivery(m.otherTypeID)},
	}
	updated, err := e.recurring.UpdateRecurringOrder(ctx, &adminv1.UpdateRecurringOrderRequest{RecurringOrder: replaced})
	must(t, err)
	assertEqual(t, updated.GetRecurringOrder(), replaced)
	e.assertRecurring(t, replaced)

	oneDay, err := e.recurring.CreateRecurringOrder(ctx, &adminv1.CreateRecurringOrderRequest{
		ShipperId: m.shipperID, Weekdays: everyDay, ValidFrom: "2030-04-01", ValidUntil: "2030-04-01",
		Deliveries: []*adminv1.RecurringDelivery{recurringDelivery(m.typeID)},
	})
	must(t, err)
	if got := oneDay.GetRecurringOrder().GetValidUntil(); got != "2030-04-01" {
		t.Errorf("valid_until = %q, want the day it starts", got)
	}

	create := func(edit func(*adminv1.CreateRecurringOrderRequest)) error {
		req := &adminv1.CreateRecurringOrderRequest{
			ShipperId: m.shipperID, Weekdays: []adminv1.Weekday{monday}, ValidFrom: "2030-04-01",
			Deliveries: []*adminv1.RecurringDelivery{recurringDelivery(m.typeID)},
		}
		edit(req)
		return errOf(e.recurring.CreateRecurringOrder(ctx, req))
	}
	update := func(edit func(*adminv1.RecurringOrder)) error {
		r := proto.CloneOf(replaced)
		edit(r)
		return errOf(e.recurring.UpdateRecurringOrder(ctx, &adminv1.UpdateRecurringOrderRequest{RecurringOrder: r}))
	}
	assertCodes(t, []codeCase{
		{"create without weekdays", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Weekdays = nil }), connect.CodeInvalidArgument},
		{"create with a weekday twice", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Weekdays = []adminv1.Weekday{monday, tuesday, monday} }), connect.CodeInvalidArgument},
		{"create with an unspecified weekday", create(func(r *adminv1.CreateRecurringOrderRequest) {
			r.Weekdays = []adminv1.Weekday{adminv1.Weekday_WEEKDAY_UNSPECIFIED}
		}), connect.CodeInvalidArgument},
		{"create with an unknown weekday", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Weekdays = []adminv1.Weekday{8} }), connect.CodeInvalidArgument},
		{"create without valid_from", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ValidFrom = "" }), connect.CodeInvalidArgument},
		{"create with a malformed valid_from", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ValidFrom = "2030/04/01" }), connect.CodeInvalidArgument},
		{"create with a malformed valid_until", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ValidUntil = "2030-04-31" }), connect.CodeInvalidArgument},
		{"create ending before it starts", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ValidUntil = "2030-03-31" }), connect.CodeInvalidArgument},
		{"create without deliveries", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries = nil }), connect.CodeInvalidArgument},
		{"create with a blank pickup name", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries[0].Pickup.Name = " " }), connect.CodeInvalidArgument},
		{"create with a time window that ends first", create(func(r *adminv1.CreateRecurringOrderRequest) {
			r.Deliveries[0].TimeFrom, r.Deliveries[0].TimeTo = "12:00", "09:00"
		}), connect.CodeInvalidArgument},
		{"create with no cargo", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries[0].Cargo.Quantity = 0 }), connect.CodeInvalidArgument},
		{"create without a fare", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries[0].FareYen = 0 }), connect.CodeInvalidArgument},
		{"create with a negative fare", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries[0].FareYen = -1000 }), connect.CodeInvalidArgument},
		{"create with a malformed shipper id", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ShipperId = "s-1" }), connect.CodeInvalidArgument},
		{"create for an unknown shipper", create(func(r *adminv1.CreateRecurringOrderRequest) { r.ShipperId = uuid.NewString() }), connect.CodeInvalidArgument},
		{"create with an unknown vehicle type", create(func(r *adminv1.CreateRecurringOrderRequest) { r.Deliveries[0].VehicleTypeId = uuid.NewString() }), connect.CodeInvalidArgument},
		{"update with a malformed id", update(func(r *adminv1.RecurringOrder) { r.Id = "r-1" }), connect.CodeInvalidArgument},
		{"update a missing recurring order", update(func(r *adminv1.RecurringOrder) { r.Id = uuid.NewString() }), connect.CodeNotFound},
		{"update without weekdays", update(func(r *adminv1.RecurringOrder) { r.Weekdays = nil }), connect.CodeInvalidArgument},
		{"update ending before it starts", update(func(r *adminv1.RecurringOrder) { r.ValidUntil = "2030-04-01" }), connect.CodeInvalidArgument},
		{"update for an unknown shipper", update(func(r *adminv1.RecurringOrder) { r.ShipperId = uuid.NewString() }), connect.CodeInvalidArgument},
		{"update with an unknown vehicle type", update(func(r *adminv1.RecurringOrder) { r.Deliveries[0].VehicleTypeId = uuid.NewString() }), connect.CodeInvalidArgument},
		{"update without a fare", update(func(r *adminv1.RecurringOrder) { r.Deliveries[0].FareYen = 0 }), connect.CodeInvalidArgument},
	})
	// The refused updates changed nothing.
	e.assertRecurring(t, replaced)
}

func TestRecurringOrdersMakeOrders(t *testing.T) {
	ctx := t.Context()
	e := newEnv(t)
	m := e.master(t)
	week := dates("2030-04-01", 7) // Monday to Sunday

	newRecurring := func(from, until string, weekdays ...adminv1.Weekday) *adminv1.RecurringOrder {
		t.Helper()
		res, err := e.recurring.CreateRecurringOrder(ctx, &adminv1.CreateRecurringOrderRequest{
			ShipperId: m.shipperID, Weekdays: weekdays, ValidFrom: from, ValidUntil: until,
			Deliveries: []*adminv1.RecurringDelivery{recurringDelivery(m.typeID), recurringDelivery(m.otherTypeID)},
		})
		must(t, err)
		return res.GetRecurringOrder()
	}
	mwf := newRecurring("2030-04-01", "", monday, wednesday, friday)
	short := newRecurring("2030-04-03", "2030-04-04", everyDay...)
	later := newRecurring("2030-04-08", "", everyDay...)
	paused := newRecurring("2030-04-01", "", everyDay...)
	paused.Active = false
	_, err := e.recurring.UpdateRecurringOrder(ctx, &adminv1.UpdateRecurringOrderRequest{RecurringOrder: paused})
	must(t, err)
	mine := []*adminv1.RecurringOrder{mwf, short, later, paused}

	// The database keeps recurring orders from earlier runs, so due skips those.
	due := func() []order.Due {
		t.Helper()
		all, err := e.handler.DueRecurringOrders(ctx, week)
		must(t, err)
		return slices.DeleteFunc(all, func(d order.Due) bool {
			return !slices.ContainsFunc(mine, func(r *adminv1.RecurringOrder) bool { return r.GetId() == d.RecurringOrderID.String() })
		})
	}
	wantDue := []order.Due{
		dueOn(mwf, "2030-04-01"),
		dueOn(mwf, "2030-04-03"),
		dueOn(short, "2030-04-03"),
		dueOn(short, "2030-04-04"),
		dueOn(mwf, "2030-04-05"),
	}
	if got := due(); !slices.Equal(got, wantDue) {
		t.Fatalf("due = %v, want %v", got, wantDue)
	}

	byID := map[string]*adminv1.RecurringOrder{mwf.GetId(): mwf, short.GetId(): short}
	made := map[order.Due]*adminv1.Order{}
	for _, d := range wantDue {
		id, err := e.handler.CreateOrderFromRecurring(ctx, d)
		must(t, err)
		got := e.order(t, d.Date.String(), id)
		assertEqual(t, got, orderFrom(byID[d.RecurringOrderID.String()], d.Date, got))
		made[d] = got
	}
	if got := due(); len(got) != 0 {
		t.Errorf("due after making the orders = %v, want none", got)
	}

	// Making an order again makes nothing.
	for _, d := range wantDue {
		id, err := e.handler.CreateOrderFromRecurring(ctx, d)
		must(t, err)
		if id != "" {
			t.Errorf("made %v again as %s", d, id)
		}
		e.assertMade(t, d, made[d])
	}

	// Asked directly, recurring orders that do not run on the date make nothing.
	for _, d := range []order.Due{
		dueOn(mwf, "2030-04-02"),    // a Tuesday
		dueOn(short, "2030-04-05"),  // after valid_until
		dueOn(later, "2030-04-07"),  // before valid_from
		dueOn(paused, "2030-04-01"), // paused
		{RecurringOrderID: uuid.New(), Date: civil.Date{Year: 2030, Month: 4, Day: 1}},
	} {
		id, err := e.handler.CreateOrderFromRecurring(ctx, d)
		must(t, err)
		if id != "" {
			t.Errorf("made %v as %s", d, id)
		}
		e.assertMade(t, d, nil)
	}

	// Callers racing for the same order make it once.
	race := dueOn(mwf, "2030-04-08")
	ids := make([]string, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			var err error
			ids[i], err = e.handler.CreateOrderFromRecurring(ctx, race)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if ids = slices.DeleteFunc(ids, func(id string) bool { return id == "" }); len(ids) != 1 {
		t.Fatalf("racing callers made %v, want one order", ids)
	}
	e.assertMade(t, race, e.order(t, race.Date.String(), ids[0]))

	// Updating a recurring order leaves the orders it made as they were, and later orders follow it.
	edited := proto.CloneOf(mwf)
	edited.Deliveries = edited.Deliveries[:1]
	edited.Deliveries[0].Cargo.Quantity = 9
	edited.Deliveries[0].FareYen = 9500
	_, err = e.recurring.UpdateRecurringOrder(ctx, &adminv1.UpdateRecurringOrderRequest{RecurringOrder: edited})
	must(t, err)
	for _, d := range wantDue {
		e.assertMade(t, d, made[d])
	}
	next := dueOn(mwf, "2030-04-10")
	id, err := e.handler.CreateOrderFromRecurring(ctx, next)
	must(t, err)
	got := e.order(t, next.Date.String(), id)
	assertEqual(t, got, orderFrom(edited, next.Date, got))
}

func recurringDelivery(typeID string) *adminv1.RecurringDelivery {
	return &adminv1.RecurringDelivery{
		Pickup:        &adminv1.Place{Name: "warehouse", Address: "1-1 Minami"},
		Dropoff:       &adminv1.Place{Name: "store", Address: "2-2 Kita"},
		Cargo:         &adminv1.Cargo{Item: "boxes", Quantity: 3, WeightKg: 40},
		VehicleTypeId: typeID,
		FareYen:       8000,
	}
}

// assertRecurring checks that ListRecurringOrders lists want as it is.
func (e env) assertRecurring(t *testing.T, want *adminv1.RecurringOrder) {
	t.Helper()
	res, err := e.recurring.ListRecurringOrders(t.Context(), &adminv1.ListRecurringOrdersRequest{})
	must(t, err)
	assertListed(t, res.GetRecurringOrders(), want)
}

// assertMade checks that want is the only order listed on d's date that d's recurring order made.
// A nil want means there is none.
func (e env) assertMade(t *testing.T, d order.Due, want *adminv1.Order) {
	t.Helper()
	res, err := e.orders.ListOrders(t.Context(), &adminv1.ListOrdersRequest{Date: d.Date.String()})
	must(t, err)
	got := slices.DeleteFunc(res.GetOrders(), func(o *adminv1.Order) bool { return o.GetRecurringOrderId() != d.RecurringOrderID.String() })
	var wantList []*adminv1.Order
	if want != nil {
		wantList = append(wantList, want)
	}
	if !slices.EqualFunc(got, wantList, func(a, b *adminv1.Order) bool { return proto.Equal(a, b) }) {
		t.Errorf("orders made for %v = %v, want %v", d, got, wantList)
	}
}

// orderFrom is the order r should make on date: r's shipper and r's deliveries on that date, newly
// ordered. Ids come from got.
func orderFrom(r *adminv1.RecurringOrder, date civil.Date, got *adminv1.Order) *adminv1.Order {
	want := &adminv1.Order{Id: got.GetId(), ShipperId: r.GetShipperId(), RecurringOrderId: r.GetId()}
	for i, rd := range r.GetDeliveries() {
		d := &adminv1.Delivery{
			OrderId: got.GetId(),
			Input: &adminv1.DeliveryInput{
				Pickup: rd.GetPickup(), Dropoff: rd.GetDropoff(), Date: date.String(), TimeFrom: rd.GetTimeFrom(), TimeTo: rd.GetTimeTo(),
				Cargo: rd.GetCargo(), VehicleTypeId: rd.GetVehicleTypeId(), Memo: rd.GetMemo(), FareYen: rd.GetFareYen(),
			},
			Status:        ordered,
			AllowedEvents: allowedEvents[ordered],
		}
		if i < len(got.GetDeliveries()) {
			d.Id = got.GetDeliveries()[i].GetId()
		}
		want.Deliveries = append(want.Deliveries, d)
	}
	return want
}

func dueOn(r *adminv1.RecurringOrder, date string) order.Due {
	return order.Due{RecurringOrderID: uuid.MustParse(r.GetId()), Date: mustDate(date)}
}

// dates lists n days from the day from.
func dates(from string, n int) []civil.Date {
	ds := make([]civil.Date, n)
	for i := range ds {
		ds[i] = mustDate(from).AddDays(i)
	}
	return ds
}

func mustDate(s string) civil.Date {
	d, err := civil.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}
