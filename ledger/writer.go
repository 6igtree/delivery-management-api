package ledger

import (
	"context"
	"errors"
	"log"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/6igtree/delivery-management-api/db"
)

// batchSize is the most events one transaction books.
const batchSize = 100

// Run books outbox events until ctx is done. When no events are left, or a batch fails, for
// instance while the database is down, it waits idle before it looks again. Writers can run side
// by side: each claims events the others do not hold.
func Run(ctx context.Context, pool *pgxpool.Pool, idle time.Duration) {
	for {
		n, err := bookBatch(ctx, pool, batchSize)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("ledger: %v", err)
		}
		if err != nil || n < batchSize {
			select {
			case <-ctx.Done():
				return
			case <-time.After(idle):
			}
		}
	}
}

// bookBatch books up to size of the oldest unprocessed outbox events and marks them processed, all
// in one transaction, and returns how many events it claimed. An event that fails is marked with
// its error and the rest of the batch goes on: the failure would repeat until someone fixes its
// cause and clears the mark.
func bookBatch(ctx context.Context, pool *pgxpool.Pool, size int32) (int, error) {
	var claimed int
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		events, err := q.ClaimOutbox(ctx, size)
		if err != nil {
			return err
		}
		claimed = len(events)
		for _, ev := range events {
			// A savepoint undoes what a failed event wrote and keeps the transaction usable.
			err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return bookEvent(ctx, db.New(sp), ev) })
			var failure pgtype.Text
			if err != nil {
				failure = pgtype.Text{String: err.Error(), Valid: true}
			}
			if err := q.MarkOutboxProcessed(ctx, db.MarkOutboxProcessedParams{ID: ev.ID, Error: failure}); err != nil {
				return err
			}
			if failure.Valid {
				log.Printf("ledger: event %s failed and is set aside: %s", ev.ID, failure.String)
			}
		}
		return nil
	})
	return claimed, err
}

// bookEvent writes the entry ev books, if any. An event that has an entry already writes nothing.
func bookEvent(ctx context.Context, q *db.Queries, ev db.Outbox) error {
	e, err := book(ev, func(id uuid.UUID) (db.GetDeliveryForLedgerRow, error) { return q.GetDeliveryForLedger(ctx, id) })
	if err != nil || e == nil {
		return err
	}
	if err := e.balanced(); err != nil {
		return err
	}
	id, err := q.InsertJournalEntry(ctx, db.InsertJournalEntryParams{
		SourceEventID: ev.ID,
		DeliveryID:    e.deliveryID,
		BookedOn:      pgDate(e.bookedOn),
		Description:   e.description,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, l := range e.lines {
		err := q.InsertJournalLine(ctx, db.InsertJournalLineParams{
			JournalEntryID: id, Account: l.account, Side: l.side, AmountYen: l.amountYen, ShipperID: l.shipperID,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func pgDate(d civil.Date) pgtype.Date {
	return pgtype.Date{Time: d.In(time.UTC), Valid: true}
}
