package master

import (
	"context"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateDriver(ctx context.Context, req *adminv1.CreateDriverRequest) (*adminv1.CreateDriverResponse, error) {
	name, err := parseName("name", req.GetName())
	if err != nil {
		return nil, err
	}
	d, err := h.Queries.CreateDriver(ctx, name)
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateDriverResponse{Driver: driverProto(d)}, nil
}

func (h *Handler) ListDrivers(ctx context.Context, _ *adminv1.ListDriversRequest) (*adminv1.ListDriversResponse, error) {
	rows, err := h.Queries.ListDrivers(ctx)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListDriversResponse{Drivers: mapSlice(rows, driverProto)}, nil
}

func (h *Handler) UpdateDriver(ctx context.Context, req *adminv1.UpdateDriverRequest) (*adminv1.UpdateDriverResponse, error) {
	id, err := parseID("driver.id", req.GetDriver().GetId())
	if err != nil {
		return nil, err
	}
	name, err := parseName("driver.name", req.GetDriver().GetName())
	if err != nil {
		return nil, err
	}
	d, err := h.Queries.UpdateDriver(ctx, db.UpdateDriverParams{ID: id, Name: name})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateDriverResponse{Driver: driverProto(d)}, nil
}

func driverProto(d db.Driver) *adminv1.Driver {
	return &adminv1.Driver{Id: d.ID.String(), Name: d.Name}
}
