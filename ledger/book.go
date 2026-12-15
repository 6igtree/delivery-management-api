// Package ledger keeps the sub-ledger: it books journal entries from outbox events and serves them.
package ledger

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"

	"github.com/6igtree/delivery-management-api/db"
	"github.com/6igtree/delivery-management-api/order"
)

// jst is Japan time, which has no daylight saving time.
var jst = time.FixedZone("JST", 9*60*60)

type entry struct {
	deliveryID  uuid.UUID
	bookedOn    civil.Date
	description string
	lines       []line
}

type line struct {
	account   db.LedgerAccount
	side      db.LedgerSide
	amountYen int64
	shipperID uuid.UUID
}

// book is the booking rule. It returns the entry ev books, or nil when ev books nothing, and
// looks up the delivery ev is about with delivery.
//
// A delivery that is completed books its fare, on the day of the event in Japan, as a receivable
// from its shipper and as sales. Consumption tax is left to the invoice. Every other event books
// nothing.
func book(ev db.Outbox, delivery func(uuid.UUID) (db.GetDeliveryForLedgerRow, error)) (*entry, error) {
	if ev.Type != order.StatusChangedType {
		return nil, nil
	}
	var change order.StatusChanged
	if err := json.Unmarshal(ev.Payload, &change); err != nil {
		return nil, fmt.Errorf("read the payload: %w", err)
	}
	if change.To != db.DeliveryStatusCompleted {
		return nil, nil
	}
	d, err := delivery(change.DeliveryID)
	if err != nil {
		return nil, fmt.Errorf("look up delivery %s: %w", change.DeliveryID, err)
	}
	if d.FareYen == 0 {
		// Only deliveries from before fares existed have none.
		log.Printf("ledger: delivery %s was completed without a fare, so event %s books nothing", d.ID, ev.ID)
		return nil, nil
	}
	return &entry{
		deliveryID:  d.ID,
		bookedOn:    civil.DateOf(ev.CreatedAt.Time.In(jst)),
		description: fmt.Sprintf("配送完了 %s→%s", d.PickupName, d.DropoffName),
		lines: []line{
			{db.LedgerAccountAccountsReceivable, db.LedgerSideDebit, d.FareYen, d.ShipperID},
			{db.LedgerAccountSales, db.LedgerSideCredit, d.FareYen, d.ShipperID},
		},
	}, nil
}

// balanced returns an error unless e's debits and credits are equal and not zero.
func (e entry) balanced() error {
	var debits, credits int64
	for _, l := range e.lines {
		switch l.side {
		case db.LedgerSideDebit:
			debits += l.amountYen
		case db.LedgerSideCredit:
			credits += l.amountYen
		}
	}
	if debits != credits || debits == 0 {
		return fmt.Errorf("unbalanced entry: debits %d yen, credits %d yen", debits, credits)
	}
	return nil
}
