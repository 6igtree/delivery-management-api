// Package dbtest gives tests a database of their own, so that test runs leave the dev database alone.
package dbtest

import (
	"cmp"
	"context"
	"io/fs"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/6igtree/delivery-management-api/db"
)

const name = "delivery_test"

var (
	setUpOnce sync.Once
	setUpErr  error
)

// Pool connects to the delivery_test database on the Postgres at DATABASE_URL (default: the one
// in compose.yaml), creating and migrating it first if needed.
func Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	setUpOnce.Do(func() { setUpErr = setUp(context.Background(), cfg.ConnConfig) })
	if setUpErr != nil {
		t.Fatalf("set up %s; is Postgres running (docker compose up -d --wait)? %v", name, setUpErr)
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// setUp creates the test database if it is missing and migrates it. Test binaries of different
// packages run at the same time, so an advisory lock makes them do this one at a time.
func setUp(ctx context.Context, test *pgx.ConnConfig) error {
	admin := test.Copy()
	admin.Database = "postgres"
	conn, err := pgx.ConnectConfig(ctx, admin)
	if err != nil {
		return err
	}
	defer conn.Close(ctx) // also releases the advisory lock

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtext($1))", name); err != nil {
		return err
	}
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
			return err
		}
	}

	sqlDB := stdlib.OpenDB(*test)
	defer sqlDB.Close()
	migrations, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}
