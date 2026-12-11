// Package master serves the master data that staff register: shippers, drivers, vehicle types, and vehicles.
package master

import (
	"errors"
	"strings"

	"connectrpc.com/connect/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/6igtree/delivery-management-api/db"
)

// Handler serves admin.v1.ShipperService, DriverService, and VehicleService.
type Handler struct {
	Queries *db.Queries
}

func parseName(field, s string) (string, error) {
	name := strings.TrimSpace(s)
	if name == "" {
		return "", connect.Errorf(connect.CodeInvalidArgument, "%s is required", field)
	}
	return name, nil
}

func parseCapacity(field string, kg int32) (int32, error) {
	if kg <= 0 {
		return 0, connect.Errorf(connect.CodeInvalidArgument, "%s must be positive", field)
	}
	return kg, nil
}

func parseID(field, s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, connect.Errorf(connect.CodeInvalidArgument, "%s must be a UUID: %v", field, err)
	}
	return id, nil
}

// PostgreSQL error codes.
const (
	foreignKeyViolation = "23503"
	uniqueViolation     = "23505"
)

func dbError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewError(connect.CodeNotFound, "id not found")
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch pgErr.Code {
		case uniqueViolation:
			return connect.NewError(connect.CodeAlreadyExists, pgErr.Detail)
		case foreignKeyViolation:
			return connect.NewError(connect.CodeInvalidArgument, pgErr.Detail)
		}
	}
	return err
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, len(in))
	for i, v := range in {
		out[i] = f(v)
	}
	return out
}
