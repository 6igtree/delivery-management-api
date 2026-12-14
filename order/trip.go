package order

import (
	"context"
	"fmt"
	"slices"
	"time"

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
	// Rows come one per stop, grouped by trip.
	var trips []*adminv1.Trip
	for _, r := range rows {
		if len(trips) == 0 || trips[len(trips)-1].GetId() != r.Trip.ID.String() {
			trips = append(trips, tripProto(r.Trip, nil))
		}
		if r.DeliveryID.Valid {
			t := trips[len(trips)-1]
			t.Stops = append(t.Stops, stopProto(r.DeliveryID.String(), r.PlannedStart, r.PlannedEnd))
		}
	}
	return &adminv1.ListTripsResponse{Trips: trips}, nil
}

// A stop sent without times starts at the later of its delivery's time_from and the end of the
// previous stop, or of firstStart for the first stop, and lasts stopLength.
const (
	firstStart = 8 * time.Hour
	stopLength = time.Hour
)

// SetTripDeliveries applies only the difference between the trip's stops and the request, so
// sending the same stops again changes nothing. Changing only times writes no outbox event.
func (h *Handler) SetTripDeliveries(ctx context.Context, req *adminv1.SetTripDeliveriesRequest) (*adminv1.SetTripDeliveriesResponse, error) {
	var p parser
	tripID := p.id("trip_id", req.GetTripId())
	thisTrip := pgtype.UUID{Bytes: tripID, Valid: true}
	// What each stop's delivery should become. Stops sent without times get them in the transaction.
	stops := make([]db.SetDeliveryStateParams, len(req.GetStops()))
	ids := make([]uuid.UUID, len(stops))
	for i, s := range req.GetStops() {
		field := fmt.Sprintf("stops[%d]", i)
		ids[i] = p.id(field+".delivery_id", s.GetDeliveryId())
		start := p.timeOfDay(field+".planned_start", s.GetPlannedStart())
		end := p.timeOfDay(field+".planned_end", s.GetPlannedEnd())
		p.check((s.GetPlannedStart() == "") == (s.GetPlannedEnd() == ""), "%s needs both planned_start and planned_end, or neither", field)
		p.check(!start.Valid || !end.Valid || start.Microseconds < end.Microseconds, "%s.planned_start must be before planned_end", field)
		stops[i] = db.SetDeliveryStateParams{
			ID:           ids[i],
			TripID:       thisTrip,
			TripPosition: pgtype.Int4{Int32: int32(i), Valid: true},
			PlannedStart: start,
			PlannedEnd:   end,
		}
	}
	if err := p.err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return nil, connect.Errorf(connect.CodeInvalidArgument, "stops lists %s twice", id)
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

		prevEnd := firstStart.Microseconds()
		for i := range stops {
			want := &stops[i]
			j := slices.IndexFunc(rows, func(d db.Delivery) bool { return d.ID == want.ID })
			if j < 0 {
				return connect.Errorf(connect.CodeNotFound, "delivery %s not found", want.ID)
			}
			d := rows[j]
			if !d.Date.Time.Equal(trip.Date.Time) {
				return connect.Errorf(connect.CodeFailedPrecondition, "delivery %s is on %s, not on the trip's date %s",
					d.ID, civil.DateOf(d.Date.Time), civil.DateOf(trip.Date.Time))
			}
			if d.VehicleTypeID != t.VehicleTypeID {
				return connect.Errorf(connect.CodeFailedPrecondition, "delivery %s needs vehicle type %s, but the trip's vehicle is %s",
					d.ID, d.VehicleTypeID, t.VehicleTypeID)
			}
			if !want.PlannedStart.Valid {
				start := prevEnd
				if d.TimeFrom.Valid {
					start = max(start, d.TimeFrom.Microseconds)
				}
				end := start + stopLength.Microseconds()
				if end >= (24 * time.Hour).Microseconds() {
					return connect.Errorf(connect.CodeInvalidArgument, "stops[%d] would end after midnight; give its planned_start and planned_end", i)
				}
				want.PlannedStart = pgtype.Time{Microseconds: start, Valid: true}
				want.PlannedEnd = pgtype.Time{Microseconds: end, Valid: true}
			}
			prevEnd = want.PlannedEnd.Microseconds

			switch {
			case d.TripID != thisTrip:
				_, err = step(ctx, q, d, eventAssign, *want)
			case d.TripPosition != want.TripPosition || d.PlannedStart != want.PlannedStart || d.PlannedEnd != want.PlannedEnd:
				want.Status = d.Status
				_, err = q.SetDeliveryState(ctx, *want)
			}
			if err != nil {
				return err
			}
		}

		for _, d := range rows {
			if d.TripID == thisTrip && !slices.Contains(ids, d.ID) {
				if _, err := step(ctx, q, d, eventUnassign, db.SetDeliveryStateParams{}); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, dbError(err)
	}
	listed := make([]*adminv1.TripStop, len(stops))
	for i, s := range stops {
		listed[i] = stopProto(s.ID.String(), s.PlannedStart, s.PlannedEnd)
	}
	return &adminv1.SetTripDeliveriesResponse{Trip: tripProto(trip, listed)}, nil
}
