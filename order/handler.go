// Package order serves orders, their deliveries, the trips that carry them, and the recurring
// orders that make orders.
package order

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"cloud.google.com/go/civil"
	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// Handler serves admin.v1.OrderService, TripService and RecurringOrderService.
type Handler struct {
	Pool *pgxpool.Pool
}

// inTx runs f in one transaction and commits when f returns nil.
func (h *Handler) inTx(ctx context.Context, f func(q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, h.Pool, func(tx pgx.Tx) error { return f(db.New(tx)) })
}

// parser parses request fields and collects every problem, so that one error lists them all.
type parser struct {
	problems []string
}

func (p *parser) check(ok bool, format string, args ...any) {
	if !ok {
		p.problems = append(p.problems, fmt.Sprintf(format, args...))
	}
}

// err returns the problems found as one invalid_argument error, or nil.
func (p *parser) err() error {
	if len(p.problems) == 0 {
		return nil
	}
	return connect.NewError(connect.CodeInvalidArgument, strings.Join(p.problems, "; "))
}

func (p *parser) id(field, s string) uuid.UUID {
	id, err := uuid.Parse(s)
	p.check(err == nil, "%s must be a UUID: %v", field, err)
	return id
}

// text trims s and requires it to be non-empty.
func (p *parser) text(field, s string) string {
	s = strings.TrimSpace(s)
	p.check(s != "", "%s is required", field)
	return s
}

// date parses YYYY-MM-DD.
func (p *parser) date(field, s string) pgtype.Date {
	d, err := civil.ParseDate(s)
	p.check(err == nil, "%s must be YYYY-MM-DD: %v", field, err)
	return pgtype.Date{Time: d.In(time.UTC), Valid: err == nil}
}

// timeOfDay parses HH:MM. An empty s means no time.
func (p *parser) timeOfDay(field, s string) pgtype.Time {
	if s == "" {
		return pgtype.Time{}
	}
	t, err := time.Parse(clock, s)
	ok := err == nil && t.Format(clock) == s
	p.check(ok, "%s must be HH:MM", field)
	sinceMidnight := time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute
	return pgtype.Time{Microseconds: sinceMidnight.Microseconds(), Valid: ok}
}

const clock = "15:04"

// delivery parses what staff entered for one delivery. The caller sets OrderID.
func (p *parser) delivery(field string, in *adminv1.DeliveryInput) db.CreateDeliveryParams {
	d := p.undatedDelivery(field, in)
	d.Date = p.date(field+".date", in.GetDate())
	return d
}

// deliveryFields is a delivery as staff enter it, without its date. DeliveryInput and
// RecurringDelivery have these fields.
type deliveryFields interface {
	GetPickup() *adminv1.Place
	GetDropoff() *adminv1.Place
	GetTimeFrom() string
	GetTimeTo() string
	GetCargo() *adminv1.Cargo
	GetVehicleTypeId() string
	GetMemo() string
	GetFareYen() int64
}

// undatedDelivery parses what staff entered for one delivery, without its date. The caller sets
// OrderID and Date.
func (p *parser) undatedDelivery(field string, in deliveryFields) db.CreateDeliveryParams {
	d := db.CreateDeliveryParams{
		PickupName:     p.text(field+".pickup.name", in.GetPickup().GetName()),
		PickupAddress:  p.text(field+".pickup.address", in.GetPickup().GetAddress()),
		DropoffName:    p.text(field+".dropoff.name", in.GetDropoff().GetName()),
		DropoffAddress: p.text(field+".dropoff.address", in.GetDropoff().GetAddress()),
		TimeFrom:       p.timeOfDay(field+".time_from", in.GetTimeFrom()),
		TimeTo:         p.timeOfDay(field+".time_to", in.GetTimeTo()),
		CargoItem:      p.text(field+".cargo.item", in.GetCargo().GetItem()),
		CargoQuantity:  in.GetCargo().GetQuantity(),
		CargoWeightKg:  in.GetCargo().GetWeightKg(),
		VehicleTypeID:  p.id(field+".vehicle_type_id", in.GetVehicleTypeId()),
		Memo:           strings.TrimSpace(in.GetMemo()),
		FareYen:        in.GetFareYen(),
	}
	p.check(!d.TimeFrom.Valid || !d.TimeTo.Valid || d.TimeFrom.Microseconds < d.TimeTo.Microseconds,
		"%s.time_from must be before time_to", field)
	p.check(d.CargoQuantity > 0, "%s.cargo.quantity must be positive", field)
	p.check(d.CargoWeightKg >= 0, "%s.cargo.weight_kg must not be negative", field)
	p.check(d.FareYen > 0, "%s.fare_yen must be positive", field)
	return d
}

const foreignKeyViolation = "23503"

func dbError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewError(connect.CodeNotFound, "id not found")
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == foreignKeyViolation {
		return connect.NewError(connect.CodeInvalidArgument, pgErr.Detail)
	}
	return err
}

// orderProto returns o without its deliveries.
func orderProto(o db.Order) *adminv1.Order {
	return &adminv1.Order{Id: o.ID.String(), ShipperId: o.ShipperID.String(), RecurringOrderId: o.RecurringOrderID.String()}
}

func deliveryProto(d db.Delivery) *adminv1.Delivery {
	return &adminv1.Delivery{
		Id:      d.ID.String(),
		OrderId: d.OrderID.String(),
		Input: &adminv1.DeliveryInput{
			Pickup:        &adminv1.Place{Name: d.PickupName, Address: d.PickupAddress},
			Dropoff:       &adminv1.Place{Name: d.DropoffName, Address: d.DropoffAddress},
			Date:          civil.DateOf(d.Date.Time).String(),
			TimeFrom:      formatTime(d.TimeFrom),
			TimeTo:        formatTime(d.TimeTo),
			Cargo:         &adminv1.Cargo{Item: d.CargoItem, Quantity: d.CargoQuantity, WeightKg: d.CargoWeightKg},
			VehicleTypeId: d.VehicleTypeID.String(),
			Memo:          d.Memo,
			FareYen:       d.FareYen,
		},
		Status:        protoStatus[d.Status],
		TripId:        d.TripID.String(),
		PlannedStart:  formatTime(d.PlannedStart),
		PlannedEnd:    formatTime(d.PlannedEnd),
		AllowedEvents: allowedEvents(d.Status),
	}
}

func formatTime(t pgtype.Time) string {
	if !t.Valid {
		return ""
	}
	return time.UnixMicro(t.Microseconds).UTC().Format(clock)
}

func tripProto(t db.Trip, stops []*adminv1.TripStop) *adminv1.Trip {
	return &adminv1.Trip{
		Id:        t.ID.String(),
		Date:      civil.DateOf(t.Date.Time).String(),
		VehicleId: t.VehicleID.String(),
		DriverId:  t.DriverID.String(),
		Stops:     stops,
	}
}

func stopProto(deliveryID string, start, end pgtype.Time) *adminv1.TripStop {
	return &adminv1.TripStop{DeliveryId: deliveryID, PlannedStart: formatTime(start), PlannedEnd: formatTime(end)}
}
