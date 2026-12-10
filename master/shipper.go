package master

import (
	"context"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateShipper(ctx context.Context, req *adminv1.CreateShipperRequest) (*adminv1.CreateShipperResponse, error) {
	name, err := parseName("name", req.GetName())
	if err != nil {
		return nil, err
	}
	s, err := h.Queries.CreateShipper(ctx, name)
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateShipperResponse{Shipper: shipperProto(s)}, nil
}

func (h *Handler) ListShippers(ctx context.Context, _ *adminv1.ListShippersRequest) (*adminv1.ListShippersResponse, error) {
	rows, err := h.Queries.ListShippers(ctx)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListShippersResponse{Shippers: mapSlice(rows, shipperProto)}, nil
}

func (h *Handler) UpdateShipper(ctx context.Context, req *adminv1.UpdateShipperRequest) (*adminv1.UpdateShipperResponse, error) {
	id, err := parseID("shipper.id", req.GetShipper().GetId())
	if err != nil {
		return nil, err
	}
	name, err := parseName("shipper.name", req.GetShipper().GetName())
	if err != nil {
		return nil, err
	}
	s, err := h.Queries.UpdateShipper(ctx, db.UpdateShipperParams{ID: id, Name: name})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateShipperResponse{Shipper: shipperProto(s)}, nil
}

func shipperProto(s db.Shipper) *adminv1.Shipper {
	return &adminv1.Shipper{Id: s.ID.String(), Name: s.Name}
}
