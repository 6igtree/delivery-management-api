package order

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// event moves a delivery from one status to another. Its value is what the outbox records.
type event string

const (
	eventLoad     event = "load"
	eventComplete event = "complete"
	eventAbsent   event = "absent"
	eventCancel   event = "cancel"
	// Only SetTripDeliveries assigns and unassigns.
	eventAssign   event = "assign"
	eventUnassign event = "unassign"
)

// transitions is the delivery state machine: for each event, the status it moves a delivery from
// and the status it moves it to.
var transitions = map[event]map[db.DeliveryStatus]db.DeliveryStatus{
	eventAssign:   {db.DeliveryStatusOrdered: db.DeliveryStatusAssigned},
	eventUnassign: {db.DeliveryStatusAssigned: db.DeliveryStatusOrdered},
	eventLoad:     {db.DeliveryStatusAssigned: db.DeliveryStatusInTransit},
	eventComplete: {db.DeliveryStatusInTransit: db.DeliveryStatusCompleted},
	eventAbsent:   {db.DeliveryStatusInTransit: db.DeliveryStatusAbsent},
	eventCancel: {
		db.DeliveryStatusOrdered:  db.DeliveryStatusCanceled,
		db.DeliveryStatusAssigned: db.DeliveryStatusCanceled,
	},
}

func transition(s db.DeliveryStatus, e event) (db.DeliveryStatus, error) {
	if to, ok := transitions[e][s]; ok {
		return to, nil
	}
	return "", fmt.Errorf("cannot %s a delivery that is %s", e, s)
}

// onTrip reports whether a delivery in status s belongs to a trip. The deliveries table checks
// the same rule.
func onTrip(s db.DeliveryStatus) bool {
	return s != db.DeliveryStatusOrdered && s != db.DeliveryStatusCanceled
}

// StatusChangedType is the outbox type of a status change, whose payload is a StatusChanged.
const StatusChangedType = "delivery.status_changed"

// StatusChanged is the outbox payload for one status change.
type StatusChanged struct {
	DeliveryID uuid.UUID         `json:"delivery_id"`
	From       db.DeliveryStatus `json:"from"`
	To         db.DeliveryStatus `json:"to"`
	Event      event             `json:"event"`
}

// step moves d by ev and writes the outbox event in q's transaction. The delivery takes the trip,
// position and planned times in at if its new status keeps it on a trip, and leaves its trip
// otherwise. step fills in at's ID and Status.
func step(ctx context.Context, q *db.Queries, d db.Delivery, ev event, at db.SetDeliveryStateParams) (db.Delivery, error) {
	to, err := transition(d.Status, ev)
	if err != nil {
		return db.Delivery{}, connect.Errorf(connect.CodeFailedPrecondition, "delivery %s: %v", d.ID, err)
	}
	if !onTrip(to) {
		at = db.SetDeliveryStateParams{}
	}
	at.ID, at.Status = d.ID, to
	moved, err := q.SetDeliveryState(ctx, at)
	if err != nil {
		return db.Delivery{}, err
	}
	payload, err := json.Marshal(StatusChanged{DeliveryID: d.ID, From: d.Status, To: to, Event: ev})
	if err != nil {
		return db.Delivery{}, err
	}
	return moved, q.InsertOutbox(ctx, db.InsertOutboxParams{Type: StatusChangedType, Payload: payload})
}

var protoEvents = map[adminv1.DeliveryEvent]event{
	adminv1.DeliveryEvent_DELIVERY_EVENT_LOAD:     eventLoad,
	adminv1.DeliveryEvent_DELIVERY_EVENT_COMPLETE: eventComplete,
	adminv1.DeliveryEvent_DELIVERY_EVENT_ABSENT:   eventAbsent,
	adminv1.DeliveryEvent_DELIVERY_EVENT_CANCEL:   eventCancel,
}

// publicEvents are the events callers apply with ApplyDeliveryEvent, in enum order.
var publicEvents = slices.Sorted(maps.Keys(protoEvents))

// allowedEvents lists the public events a delivery in status s accepts, in enum order.
func allowedEvents(s db.DeliveryStatus) []adminv1.DeliveryEvent {
	var allowed []adminv1.DeliveryEvent
	for _, pe := range publicEvents {
		if _, ok := transitions[protoEvents[pe]][s]; ok {
			allowed = append(allowed, pe)
		}
	}
	return allowed
}

var protoStatus = map[db.DeliveryStatus]adminv1.DeliveryStatus{
	db.DeliveryStatusOrdered:   adminv1.DeliveryStatus_DELIVERY_STATUS_ORDERED,
	db.DeliveryStatusAssigned:  adminv1.DeliveryStatus_DELIVERY_STATUS_ASSIGNED,
	db.DeliveryStatusInTransit: adminv1.DeliveryStatus_DELIVERY_STATUS_IN_TRANSIT,
	db.DeliveryStatusCompleted: adminv1.DeliveryStatus_DELIVERY_STATUS_COMPLETED,
	db.DeliveryStatusAbsent:    adminv1.DeliveryStatus_DELIVERY_STATUS_ABSENT,
	db.DeliveryStatusCanceled:  adminv1.DeliveryStatus_DELIVERY_STATUS_CANCELED,
}
