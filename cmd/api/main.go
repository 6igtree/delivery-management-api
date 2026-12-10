package main

import (
	"cmp"
	"log"
	"net/http"
	"os"
	"strings"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	connectcors "connectrpc.com/cors"
	"github.com/rs/cors"
	"go.temporal.io/sdk/client"

	"github.com/6igtree/delivery-management-api/gen/admin/v1/adminv1connect"
	"github.com/6igtree/delivery-management-api/payout"
)

func main() {
	c, err := client.Dial(client.Options{HostPort: os.Getenv("TEMPORAL_ADDRESS")})
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	server := connect.NewServer()
	adminv1connect.RegisterPayoutServiceHandler(server, &payout.Handler{Temporal: c})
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
