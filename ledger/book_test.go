package ledger

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/6igtree/delivery-management-api/db"
)

func TestBook(t *testing.T) {
	delivery := db.GetDeliveryForLedgerRow{
		ID: uuid.New(), ShipperID: uuid.New(), PickupName: "中央倉庫", DropoffName: "まるやスーパー 北店", FareYen: 12000,
	}
	legacy := db.GetDeliveryForLedgerRow{ID: uuid.New(), ShipperID: uuid.New(), PickupName: "a", DropoffName: "b"}
	missing := uuid.New()
	lookUp := func(id uuid.UUID) (db.GetDeliveryForLedgerRow, error) {
		switch id {
		case delivery.ID:
			return delivery, nil
		case legacy.ID:
			return legacy, nil
		}
		return db.GetDeliveryForLedgerRow{}, pgx.ErrNoRows
	}
	change := func(id uuid.UUID, from, to, ev string) []byte {
		return fmt.Appendf(nil, `{"delivery_id":%q,"from":%q,"to":%q,"event":%q}`, id, from, to, ev)
	}
	// 15:00 UTC is midnight in Japan.
	evening := time.Date(2030, 5, 31, 14, 59, 59, 0, time.UTC)
	midnight := time.Date(2030, 5, 31, 15, 0, 0, 0, time.UTC)
	sale := func(on civil.Date) *entry {
		return &entry{
			deliveryID:  delivery.ID,
			bookedOn:    on,
			description: "配送完了 中央倉庫→まるやスーパー 北店",
			lines: []line{
				{db.LedgerAccountAccountsReceivable, db.LedgerSideDebit, 12000, delivery.ShipperID},
				{db.LedgerAccountSales, db.LedgerSideCredit, 12000, delivery.ShipperID},
			},
		}
	}

	cases := []struct {
		name    string
		typ     string
		payload []byte
		at      time.Time
		want    *entry
		wantErr error
	}{
		{"complete", "delivery.status_changed", change(delivery.ID, "in_transit", "completed", "complete"), evening, sale(civil.Date{Year: 2030, Month: 5, Day: 31}), nil},
		{"complete after midnight in Japan", "delivery.status_changed", change(delivery.ID, "in_transit", "completed", "complete"), midnight, sale(civil.Date{Year: 2030, Month: 6, Day: 1}), nil},
		{"assign", "delivery.status_changed", change(delivery.ID, "ordered", "assigned", "assign"), evening, nil, nil},
		{"unassign", "delivery.status_changed", change(delivery.ID, "assigned", "ordered", "unassign"), evening, nil, nil},
		{"load", "delivery.status_changed", change(delivery.ID, "assigned", "in_transit", "load"), evening, nil, nil},
		{"absent", "delivery.status_changed", change(delivery.ID, "in_transit", "absent", "absent"), evening, nil, nil},
		{"cancel an ordered delivery", "delivery.status_changed", change(delivery.ID, "ordered", "canceled", "cancel"), evening, nil, nil},
		{"cancel an assigned delivery", "delivery.status_changed", change(delivery.ID, "assigned", "canceled", "cancel"), evening, nil, nil},
		{"another type", "delivery.created", change(delivery.ID, "", "completed", ""), evening, nil, nil},
		{"complete without a fare", "delivery.status_changed", change(legacy.ID, "in_transit", "completed", "complete"), evening, nil, nil},
		{"complete a missing delivery", "delivery.status_changed", change(missing, "in_transit", "completed", "complete"), evening, nil, pgx.ErrNoRows},
	}
	for _, c := range cases {
		ev := db.Outbox{ID: uuid.New(), Type: c.typ, Payload: c.payload, CreatedAt: pgtype.Timestamptz{Time: c.at, Valid: true}}
		got, err := book(ev, lookUp)
		if !errors.Is(err, c.wantErr) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: book = %+v, %v; want %+v, %v", c.name, got, err, c.want, c.wantErr)
		}
	}

	ev := db.Outbox{ID: uuid.New(), Type: "delivery.status_changed", Payload: []byte(`{"delivery_id":7}`), CreatedAt: pgtype.Timestamptz{Time: evening, Valid: true}}
	if got, err := book(ev, lookUp); err == nil {
		t.Errorf("book with a malformed payload = %+v, want an error", got)
	}
}

func TestBalanced(t *testing.T) {
	shipper := uuid.New()
	debit := func(yen int64) line {
		return line{db.LedgerAccountAccountsReceivable, db.LedgerSideDebit, yen, shipper}
	}
	credit := func(yen int64) line { return line{db.LedgerAccountSales, db.LedgerSideCredit, yen, shipper} }
	cases := []struct {
		name  string
		lines []line
		ok    bool
	}{
		{"one debit and one credit", []line{debit(12000), credit(12000)}, true},
		{"split credits", []line{debit(12000), credit(10000), credit(2000)}, true},
		{"more debits", []line{debit(12000), credit(11999)}, false},
		{"more credits", []line{debit(12000), credit(12000), credit(1)}, false},
		{"only a debit", []line{debit(12000)}, false},
		{"no lines", nil, false},
	}
	for _, c := range cases {
		if err := (entry{lines: c.lines}).balanced(); (err == nil) != c.ok {
			t.Errorf("%s: balanced = %v, want ok %v", c.name, err, c.ok)
		}
	}
}
