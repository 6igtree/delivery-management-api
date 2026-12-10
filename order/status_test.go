package order

import (
	"testing"

	"github.com/6igtree/delivery-management-api/db"
)

func TestTransition(t *testing.T) {
	statuses := []db.DeliveryStatus{
		db.DeliveryStatusOrdered, db.DeliveryStatusAssigned, db.DeliveryStatusInTransit,
		db.DeliveryStatusCompleted, db.DeliveryStatusAbsent, db.DeliveryStatusCanceled,
	}
	events := []event{eventAssign, eventUnassign, eventLoad, eventComplete, eventAbsent, eventCancel}
	type move struct {
		from db.DeliveryStatus
		ev   event
	}
	// From docs/spec-orders.md. Every pair not listed is refused.
	allowed := map[move]db.DeliveryStatus{
		{db.DeliveryStatusOrdered, eventAssign}:     db.DeliveryStatusAssigned,
		{db.DeliveryStatusAssigned, eventUnassign}:  db.DeliveryStatusOrdered,
		{db.DeliveryStatusAssigned, eventLoad}:      db.DeliveryStatusInTransit,
		{db.DeliveryStatusInTransit, eventComplete}: db.DeliveryStatusCompleted,
		{db.DeliveryStatusInTransit, eventAbsent}:   db.DeliveryStatusAbsent,
		{db.DeliveryStatusOrdered, eventCancel}:     db.DeliveryStatusCanceled,
		{db.DeliveryStatusAssigned, eventCancel}:    db.DeliveryStatusCanceled,
	}

	for _, from := range statuses {
		for _, ev := range events {
			got, err := transition(from, ev)
			want, ok := allowed[move{from, ev}]
			switch {
			case ok && (err != nil || got != want):
				t.Errorf("%s on %s = %q, %v; want %q", ev, from, got, err, want)
			case !ok && err == nil:
				t.Errorf("%s on %s = %q; want an error", ev, from, got)
			}
		}
	}
}
