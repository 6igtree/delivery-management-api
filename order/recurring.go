package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateRecurringOrder(ctx context.Context, req *adminv1.CreateRecurringOrderRequest) (*adminv1.CreateRecurringOrderResponse, error) {
	var p parser
	t := p.recurringOrder("", req)
	if err := p.err(); err != nil {
		return nil, err
	}

	var r *adminv1.RecurringOrder
	err := h.inTx(ctx, func(q *db.Queries) error {
		row, err := q.CreateRecurringOrder(ctx, db.CreateRecurringOrderParams{
			ShipperID: t.shipperID, Weekdays: t.weekdays, ValidFrom: t.validFrom, ValidUntil: t.validUntil,
		})
		if err != nil {
			return err
		}
		r, err = insertRecurringDeliveries(ctx, q, row, t.deliveries)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateRecurringOrderResponse{RecurringOrder: r}, nil
}

func (h *Handler) ListRecurringOrders(ctx context.Context, _ *adminv1.ListRecurringOrdersRequest) (*adminv1.ListRecurringOrdersResponse, error) {
	rows, err := db.New(h.Pool).ListRecurringOrders(ctx)
	if err != nil {
		return nil, err
	}
	// Rows come one per delivery, grouped by recurring order.
	var rs []*adminv1.RecurringOrder
	for _, row := range rows {
		if len(rs) == 0 || rs[len(rs)-1].GetId() != row.RecurringOrder.ID.String() {
			rs = append(rs, recurringOrderProto(row.RecurringOrder))
		}
		r := rs[len(rs)-1]
		r.Deliveries = append(r.Deliveries, recurringDeliveryProto(row.RecurringDelivery))
	}
	return &adminv1.ListRecurringOrdersResponse{RecurringOrders: rs}, nil
}

func (h *Handler) UpdateRecurringOrder(ctx context.Context, req *adminv1.UpdateRecurringOrderRequest) (*adminv1.UpdateRecurringOrderResponse, error) {
	var p parser
	in := req.GetRecurringOrder()
	id := p.id("recurring_order.id", in.GetId())
	t := p.recurringOrder("recurring_order.", in)
	if err := p.err(); err != nil {
		return nil, err
	}

	var r *adminv1.RecurringOrder
	err := h.inTx(ctx, func(q *db.Queries) error {
		row, err := q.UpdateRecurringOrder(ctx, db.UpdateRecurringOrderParams{
			ID: id, ShipperID: t.shipperID, Weekdays: t.weekdays, ValidFrom: t.validFrom, ValidUntil: t.validUntil, Active: in.GetActive(),
		})
		if err != nil {
			return err
		}
		if err := q.DeleteRecurringDeliveries(ctx, id); err != nil {
			return err
		}
		r, err = insertRecurringDeliveries(ctx, q, row, t.deliveries)
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateRecurringOrderResponse{RecurringOrder: r}, nil
}

// Due is an order that a recurring order should make: the recurring order and the date.
type Due struct {
	RecurringOrderID uuid.UUID
	Date             civil.Date
}

// DueRecurringOrders lists the orders that recurring orders should make on dates and have not
// made yet, by date and then by recurring order.
func (h *Handler) DueRecurringOrders(ctx context.Context, dates []civil.Date) ([]Due, error) {
	q := db.New(h.Pool)
	rs, err := q.ListActiveRecurringOrders(ctx)
	if err != nil {
		return nil, err
	}
	pgDates := make([]pgtype.Date, len(dates))
	for i, d := range dates {
		pgDates[i] = pgDate(d)
	}
	made, err := q.ListRecurringOrderDates(ctx, pgDates)
	if err != nil {
		return nil, err
	}
	isMade := make(map[Due]bool, len(made))
	for _, m := range made {
		isMade[Due{m.RecurringOrderID, civil.DateOf(m.RecurringDate.Time)}] = true
	}

	var due []Due
	for _, d := range dates {
		for _, r := range rs {
			if k := (Due{r.ID, d}); runsOn(r, d) && !isMade[k] {
				due = append(due, k)
			}
		}
	}
	return due, nil
}

// CreateOrderFromRecurring makes the order for d, as if staff had sent CreateOrder with the
// recurring order's shipper and deliveries on d's date, and returns its id. It makes nothing and
// returns "" when the recurring order has made that order already or does not run on that date.
func (h *Handler) CreateOrderFromRecurring(ctx context.Context, d Due) (string, error) {
	var id string
	err := h.inTx(ctx, func(q *db.Queries) error {
		r, err := q.LockRecurringOrder(ctx, d.RecurringOrderID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !runsOn(r, d.Date) {
			return nil
		}
		rds, err := q.ListRecurringDeliveries(ctx, r.ID)
		if err != nil {
			return err
		}
		req := &adminv1.CreateOrderRequest{ShipperId: r.ShipperID.String()}
		for _, rd := range rds {
			req.Deliveries = append(req.Deliveries, deliveryInput(recurringDeliveryProto(rd), d.Date))
		}
		o, deliveries, err := parseOrder(req)
		if err != nil {
			return err
		}
		o.RecurringOrderID = pgtype.UUID{Bytes: r.ID, Valid: true}
		o.RecurringDate = pgDate(d.Date)
		order, err := insertOrder(ctx, q, o, deliveries)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		id = order.GetId()
		return nil
	})
	return id, err
}

// runsOn reports whether r makes an order for date: r is active, and date is within r's validity
// and on one of r's weekdays.
func runsOn(r db.RecurringOrder, date civil.Date) bool {
	return r.Active &&
		!date.Before(civil.DateOf(r.ValidFrom.Time)) &&
		(!r.ValidUntil.Valid || !date.After(civil.DateOf(r.ValidUntil.Time))) &&
		slices.Contains(r.Weekdays, isoWeekday(date))
}

// isoWeekday numbers date's weekday from 1 for Monday to 7 for Sunday.
func isoWeekday(date civil.Date) int32 {
	if wd := date.Weekday(); wd != time.Sunday {
		return int32(wd)
	}
	return 7
}

// recurringTemplate is a parsed recurring order without its id and active flag.
type recurringTemplate struct {
	shipperID             uuid.UUID
	weekdays              []int32 // ISO day numbers, ascending
	validFrom, validUntil pgtype.Date
	deliveries            []db.CreateDeliveryParams // without OrderID and Date
}

// recurringFields are the fields CreateRecurringOrderRequest and RecurringOrder share.
type recurringFields interface {
	GetShipperId() string
	GetWeekdays() []adminv1.Weekday
	GetValidFrom() string
	GetValidUntil() string
	GetDeliveries() []*adminv1.RecurringDelivery
}

// recurringOrder parses the recurring order in, naming its fields with prefix.
func (p *parser) recurringOrder(prefix string, in recurringFields) recurringTemplate {
	t := recurringTemplate{
		shipperID: p.id(prefix+"shipper_id", in.GetShipperId()),
		weekdays:  p.weekdays(prefix+"weekdays", in.GetWeekdays()),
		validFrom: p.date(prefix+"valid_from", in.GetValidFrom()),
	}
	if in.GetValidUntil() != "" {
		t.validUntil = p.date(prefix+"valid_until", in.GetValidUntil())
		p.check(!t.validFrom.Valid || !t.validUntil.Valid || !t.validUntil.Time.Before(t.validFrom.Time),
			"%svalid_until must not be before valid_from", prefix)
	}
	p.check(len(in.GetDeliveries()) > 0, "%sdeliveries must not be empty", prefix)
	for i, d := range in.GetDeliveries() {
		t.deliveries = append(t.deliveries, p.undatedDelivery(fmt.Sprintf("%sdeliveries[%d]", prefix, i), d))
	}
	return t
}

// weekdays parses at least one weekday, each at most once, into ISO day numbers in ascending order.
func (p *parser) weekdays(field string, ws []adminv1.Weekday) []int32 {
	p.check(len(ws) > 0, "%s must not be empty", field)
	var days []int32
	for _, w := range ws {
		p.check(w >= adminv1.Weekday_WEEKDAY_MONDAY && w <= adminv1.Weekday_WEEKDAY_SUNDAY, "%s has an unknown weekday %v", field, w)
		p.check(!slices.Contains(days, int32(w)), "%s has %v more than once", field, w)
		days = append(days, int32(w))
	}
	slices.Sort(days)
	return days
}

// insertRecurringDeliveries inserts r's deliveries in q's transaction and returns r with them.
func insertRecurringDeliveries(ctx context.Context, q *db.Queries, r db.RecurringOrder, deliveries []db.CreateDeliveryParams) (*adminv1.RecurringOrder, error) {
	out := recurringOrderProto(r)
	for _, d := range deliveries {
		row, err := q.CreateRecurringDelivery(ctx, db.CreateRecurringDeliveryParams{
			RecurringOrderID: r.ID,
			PickupName:       d.PickupName,
			PickupAddress:    d.PickupAddress,
			DropoffName:      d.DropoffName,
			DropoffAddress:   d.DropoffAddress,
			TimeFrom:         d.TimeFrom,
			TimeTo:           d.TimeTo,
			CargoItem:        d.CargoItem,
			CargoQuantity:    d.CargoQuantity,
			CargoWeightKg:    d.CargoWeightKg,
			VehicleTypeID:    d.VehicleTypeID,
			Memo:             d.Memo,
			FareYen:          d.FareYen,
		})
		if err != nil {
			return nil, err
		}
		out.Deliveries = append(out.Deliveries, recurringDeliveryProto(row))
	}
	return out, nil
}

// recurringOrderProto returns r without its deliveries.
func recurringOrderProto(r db.RecurringOrder) *adminv1.RecurringOrder {
	out := &adminv1.RecurringOrder{
		Id:        r.ID.String(),
		ShipperId: r.ShipperID.String(),
		ValidFrom: civil.DateOf(r.ValidFrom.Time).String(),
		Active:    r.Active,
	}
	for _, w := range r.Weekdays {
		out.Weekdays = append(out.Weekdays, adminv1.Weekday(w))
	}
	if r.ValidUntil.Valid {
		out.ValidUntil = civil.DateOf(r.ValidUntil.Time).String()
	}
	return out
}

func recurringDeliveryProto(d db.RecurringDelivery) *adminv1.RecurringDelivery {
	return &adminv1.RecurringDelivery{
		Pickup:        &adminv1.Place{Name: d.PickupName, Address: d.PickupAddress},
		Dropoff:       &adminv1.Place{Name: d.DropoffName, Address: d.DropoffAddress},
		TimeFrom:      formatTime(d.TimeFrom),
		TimeTo:        formatTime(d.TimeTo),
		Cargo:         &adminv1.Cargo{Item: d.CargoItem, Quantity: d.CargoQuantity, WeightKg: d.CargoWeightKg},
		VehicleTypeId: d.VehicleTypeID.String(),
		Memo:          d.Memo,
		FareYen:       d.FareYen,
	}
}

// deliveryInput is d on date, as staff would enter it in CreateOrder.
func deliveryInput(d *adminv1.RecurringDelivery, date civil.Date) *adminv1.DeliveryInput {
	return &adminv1.DeliveryInput{
		Pickup:        d.GetPickup(),
		Dropoff:       d.GetDropoff(),
		Date:          date.String(),
		TimeFrom:      d.GetTimeFrom(),
		TimeTo:        d.GetTimeTo(),
		Cargo:         d.GetCargo(),
		VehicleTypeId: d.GetVehicleTypeId(),
		Memo:          d.GetMemo(),
		FareYen:       d.GetFareYen(),
	}
}

func pgDate(d civil.Date) pgtype.Date {
	return pgtype.Date{Time: d.In(time.UTC), Valid: true}
}
