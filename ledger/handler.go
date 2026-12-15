package ledger

import (
	"context"

	"cloud.google.com/go/civil"
	"connectrpc.com/connect/v2"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// Handler serves admin.v1.LedgerService.
type Handler struct {
	Queries *db.Queries
}

func (h *Handler) ListJournalEntries(ctx context.Context, req *adminv1.ListJournalEntriesRequest) (*adminv1.ListJournalEntriesResponse, error) {
	from, err := parseDate("date_from", req.GetDateFrom())
	if err != nil {
		return nil, err
	}
	to, err := parseDate("date_to", req.GetDateTo())
	if err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, connect.NewError(connect.CodeInvalidArgument, "date_to must not be before date_from")
	}
	rows, err := h.Queries.ListJournalEntries(ctx, db.ListJournalEntriesParams{DateFrom: pgDate(from), DateTo: pgDate(to)})
	if err != nil {
		return nil, err
	}
	// Rows come one per line, grouped by entry.
	var entries []*adminv1.JournalEntry
	for _, r := range rows {
		e := r.LedgerJournalEntry
		if len(entries) == 0 || entries[len(entries)-1].GetId() != e.ID.String() {
			entries = append(entries, &adminv1.JournalEntry{
				Id:            e.ID.String(),
				BookedOn:      civil.DateOf(e.BookedOn.Time).String(),
				Description:   e.Description,
				SourceEventId: e.SourceEventID.String(),
				DeliveryId:    e.DeliveryID.String(),
			})
		}
		l := r.LedgerJournalLine
		last := entries[len(entries)-1]
		last.Lines = append(last.Lines, &adminv1.JournalLine{
			Account:   protoAccount[l.Account],
			Side:      protoSide[l.Side],
			AmountYen: l.AmountYen,
			ShipperId: l.ShipperID.String(),
		})
	}
	return &adminv1.ListJournalEntriesResponse{Entries: entries}, nil
}

// parseDate parses YYYY-MM-DD.
func parseDate(field, s string) (civil.Date, error) {
	d, err := civil.ParseDate(s)
	if err != nil {
		return civil.Date{}, connect.Errorf(connect.CodeInvalidArgument, "%s must be YYYY-MM-DD: %v", field, err)
	}
	return d, nil
}

var protoAccount = map[db.LedgerAccount]adminv1.Account{
	db.LedgerAccountAccountsReceivable: adminv1.Account_ACCOUNT_ACCOUNTS_RECEIVABLE,
	db.LedgerAccountSales:              adminv1.Account_ACCOUNT_SALES,
}

var protoSide = map[db.LedgerSide]adminv1.Side{
	db.LedgerSideDebit:  adminv1.Side_SIDE_DEBIT,
	db.LedgerSideCredit: adminv1.Side_SIDE_CREDIT,
}
