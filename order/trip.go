package order

import (
	"context"
	"fmt"
	"slices"

	"cloud.google.com/go/civil"
	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateTrip(ctx context.Context, req *adminv1.CreateTripRequest) (*adminv1.CreateTripResponse, error) {
	var p parser
	params := db.CreateTripParams{
		Date:      p.date("date", req.GetDate()),
		VehicleID: p.id("vehicle_id", req.GetVehicleId()),
		DriverID:  p.id("driver_id", req.GetDriverId()),
	}
	if err := p.err(); err != nil {
		return nil, err
	}
	t, err := db.New(h.Pool).CreateTrip(ctx, params)
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateTripResponse{Trip: tripProto(t, nil)}, nil
}

func (h *Handler) ListTrips(ctx context.Context, req *adminv1.ListTripsRequest) (*adminv1.ListTripsResponse, error) {
	var p parser
	date := p.date("date", req.GetDate())
	if err := p.err(); err != nil {
		return nil, err
	}
	rows, err := db.New(h.Pool).ListTrips(ctx, date)
	if err != nil {
		return nil, err
	}
	trips := make([]*adminv1.Trip, len(rows))
	for i, r := range rows {
		trips[i] = tripProto(r.Trip, r.DeliveryIds)
	}
	return &adminv1.ListTripsResponse{Trips: trips}, nil
}

// SetTripDeliveries applies only the difference between the trip's deliveries and the request,
// so sending the same list again changes nothing.
func (h *Handler) SetTripDeliveries(ctx context.Context, req *adminv1.SetTripDeliveriesRequest) (*adminv1.SetTripDeliveriesResponse, error) {
	var p parser
	tripID := p.id("trip_id", req.GetTripId())
	ids := make([]uuid.UUID, len(req.GetDeliveryIds()))
	for i, s := range req.GetDeliveryIds() {
		ids[i] = p.id(fmt.Sprintf("delivery_ids[%d]", i), s)
	}
	if err := p.err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "delivery_ids lists %s twice", id)
		}
	}

	var trip db.Trip
	err := h.inTx(ctx, func(q *db.Queries) error {
		t, err := q.LockTrip(ctx, tripID)
		if err != nil {
			return err
		}
		trip = t.Trip
		rows, err := q.LockTripDeliveries(ctx, db.LockTripDeliveriesParams{TripID: tripID, Ids: ids})
		if err != nil {
			return err
		}
		thisTrip := pgtype.UUID{Bytes: tripID, Valid: true}

		for i, id := range ids {
			j := slices.IndexFunc(rows, func(d db.Delivery) bool { return d.ID == id })
			if j < 0 {
				return connect.Errorf(connect.CodeNotFound, "delivery %s not found", id)
			}
			d := rows[j]
			if !d.Date.Time.Equal(trip.Date.Time) {
				return connect.Errorf(connect.CodeFailedPrecondition, "delivery %s is on %s, not on the trip's date %s",
					id, civil.DateOf(d.Date.Time), civil.DateOf(trip.Date.Time))
			}
			if d.VehicleTypeID != t.VehicleTypeID {
				return connect.Errorf(connect.CodeFailedPrecondition, "delivery %s needs vehicle type %s, but the trip's vehicle is %s",
					id, d.VehicleTypeID, t.VehicleTypeID)
			}
			pos := pgtype.Int4{Int32: int32(i), Valid: true}
			switch {
			case d.TripID != thisTrip:
				_, err = step(ctx, q, d, eventAssign, thisTrip, pos)
			case d.TripPosition != pos:
				_, err = q.SetDeliveryState(ctx, db.SetDeliveryStateParams{ID: id, Status: d.Status, TripID: thisTrip, TripPosition: pos})
			}
			if err != nil {
				return err
			}
		}

		for _, d := range rows {
			if d.TripID == thisTrip && !slices.Contains(ids, d.ID) {
				if _, err := step(ctx, q, d, eventUnassign, pgtype.UUID{}, pgtype.Int4{}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.SetTripDeliveriesResponse{Trip: tripProto(trip, ids)}, nil
}
