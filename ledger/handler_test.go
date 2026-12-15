package ledger

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/gen/admin/v1/adminv1connect"
)

func TestListJournalEntries(t *testing.T) {
	ctx := t.Context()
	f := newFixture(t)
	server := connect.NewServer()
	adminv1connect.RegisterLedgerServiceHandler(server, &Handler{Queries: db.New(f.pool)})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c := adminv1connect.NewLedgerServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))

	// Completions on either side of midnight in Japan, which is 15:00 UTC.
	times := []time.Time{
		time.Date(2031, 1, 9, 14, 59, 59, 0, time.UTC),  // 2031-01-09 in Japan
		time.Date(2031, 1, 9, 15, 0, 0, 0, time.UTC),    // 2031-01-10
		time.Date(2031, 1, 11, 14, 59, 59, 0, time.UTC), // 2031-01-11
		time.Date(2031, 1, 11, 15, 0, 0, 0, time.UTC),   // 2031-01-12
	}
	var deliveries, events []uuid.UUID
	for i, at := range times {
		d := f.delivery(t, 10000+int64(i))
		deliveries = append(deliveries, d)
		events = append(events, f.completed(t, d, at))
	}
	drain(t, f.pool, batchSize)

	want := func(i int, on string) *adminv1.JournalEntry {
		yen := 10000 + int64(i)
		return &adminv1.JournalEntry{
			BookedOn: on, Description: "配送完了 warehouse→store", SourceEventId: events[i].String(), DeliveryId: deliveries[i].String(),
			Lines: []*adminv1.JournalLine{
				{Account: adminv1.Account_ACCOUNT_ACCOUNTS_RECEIVABLE, Side: adminv1.Side_SIDE_DEBIT, AmountYen: yen, ShipperId: f.shipperID.String()},
				{Account: adminv1.Account_ACCOUNT_SALES, Side: adminv1.Side_SIDE_CREDIT, AmountYen: yen, ShipperId: f.shipperID.String()},
			},
		}
	}
	// mine lists the entries for this test's deliveries, without their ids, in the order listed.
	mine := func(from, to string) []*adminv1.JournalEntry {
		t.Helper()
		res, err := c.ListJournalEntries(ctx, &adminv1.ListJournalEntriesRequest{DateFrom: from, DateTo: to})
		must(t, err)
		var got []*adminv1.JournalEntry
		for _, e := range res.GetEntries() {
			if slices.Contains(deliveries, uuid.MustParse(e.GetDeliveryId())) {
				if _, err := uuid.Parse(e.GetId()); err != nil {
					t.Errorf("entry id %q: %v", e.GetId(), err)
				}
				e.Id = ""
				got = append(got, e)
			}
		}
		return got
	}
	for _, c := range []struct {
		from, to string
		want     []*adminv1.JournalEntry
	}{
		{"2031-01-10", "2031-01-11", []*adminv1.JournalEntry{want(1, "2031-01-10"), want(2, "2031-01-11")}},
		{"2031-01-12", "2031-01-12", []*adminv1.JournalEntry{want(3, "2031-01-12")}},
		{"2031-01-01", "2031-01-31", []*adminv1.JournalEntry{want(0, "2031-01-09"), want(1, "2031-01-10"), want(2, "2031-01-11"), want(3, "2031-01-12")}},
		{"2031-01-13", "2031-01-31", nil},
	} {
		if got := mine(c.from, c.to); !slices.EqualFunc(got, c.want, func(a, b *adminv1.JournalEntry) bool { return proto.Equal(a, b) }) {
			t.Errorf("entries from %s to %s = %v, want %v", c.from, c.to, got, c.want)
		}
	}

	for _, req := range []*adminv1.ListJournalEntriesRequest{
		{DateTo: "2031-01-10"},
		{DateFrom: "2031-01-10"},
		{DateFrom: "2031/01/10", DateTo: "2031-01-11"},
		{DateFrom: "2031-01-10", DateTo: "2031-02-30"},
		{DateFrom: "2031-01-11", DateTo: "2031-01-10"},
	} {
		if _, err := c.ListJournalEntries(ctx, req); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("list from %q to %q: %v, want invalid_argument", req.GetDateFrom(), req.GetDateTo(), err)
		}
	}
}
