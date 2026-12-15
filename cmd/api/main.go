package main

import (
	"cmp"
	"context"
	"log"
	"net/http"
	"os"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	connectcors "connectrpc.com/cors"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/cors"
	"go.temporal.io/sdk/client"

	"github.com/6igtree/delivery-management-api/db"
	"github.com/6igtree/delivery-management-api/gen/admin/v1/adminv1connect"
	"github.com/6igtree/delivery-management-api/ledger"
	"github.com/6igtree/delivery-management-api/master"
	"github.com/6igtree/delivery-management-api/order"
	"github.com/6igtree/delivery-management-api/payout"
)

func main() {
	c, err := client.Dial(client.Options{HostPort: os.Getenv("TEMPORAL_ADDRESS")})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	pool, err := pgxpool.New(context.Background(), cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery"))
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	server := connect.NewServer()
	adminv1connect.RegisterPayoutServiceHandler(server, &payout.Handler{Temporal: c})
	m := &master.Handler{Queries: db.New(pool)}
	adminv1connect.RegisterShipperServiceHandler(server, m)
	adminv1connect.RegisterDriverServiceHandler(server, m)
	adminv1connect.RegisterVehicleServiceHandler(server, m)
	o := &order.Handler{Pool: pool}
	adminv1connect.RegisterOrderServiceHandler(server, o)
	adminv1connect.RegisterTripServiceHandler(server, o)
	adminv1connect.RegisterRecurringOrderServiceHandler(server, o)
	adminv1connect.RegisterLedgerServiceHandler(server, &ledger.Handler{Queries: db.New(pool)})
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)

	origins := cmp.Or(os.Getenv("ALLOWED_ORIGINS"), "http://localhost:5173,http://localhost:5174")
	withCORS := cors.New(cors.Options{
		AllowedOrigins: strings.Split(origins, ","),
		AllowedMethods: connectcors.AllowedMethods(),
		AllowedHeaders: connectcors.AllowedHeaders(),
		ExposedHeaders: connectcors.ExposedHeaders(),
	})

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true) // gRPC clients without TLS
	srv := &http.Server{
		Addr:      ":" + cmp.Or(os.Getenv("PORT"), "8080"),
		Handler:   withCORS.Handler(mux),
		Protocols: protocols,
	}
	log.Printf("api listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
