package main

import (
	"cmp"
	"context"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/6igtree/delivery-management-api/ledger"
	"github.com/6igtree/delivery-management-api/order"
	"github.com/6igtree/delivery-management-api/payout"
	"github.com/6igtree/delivery-management-api/recurring"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	c, err := client.Dial(client.Options{HostPort: os.Getenv("TEMPORAL_ADDRESS")})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	pool, err := pgxpool.New(ctx, cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	if err := recurring.EnsureSchedule(ctx, c.ScheduleClient()); err != nil {
		log.Fatal(err)
	}

	payouts := worker.New(c, payout.TaskQueue, worker.Options{})
	payouts.RegisterWorkflow(payout.Workflow)
	if err := payouts.Start(); err != nil {
		log.Fatal(err)
	}
	defer payouts.Stop()

	// Booking events takes a transaction and no waiting, so the ledger writer runs here rather than
	// in a workflow. It stops on SIGINT or SIGTERM, or when the worker below stops.
	var ledgerWriter sync.WaitGroup
	ledgerWriter.Go(func() { ledger.Run(ctx, pool, time.Second) })
	defer ledgerWriter.Wait()
	defer stop()

	recurringOrders := worker.New(c, recurring.TaskQueue, worker.Options{})
	recurring.Register(recurringOrders, &order.Handler{Pool: pool})
	if err := recurringOrders.Run(worker.InterruptCh()); err != nil {
		log.Fatal(err)
	}
}
