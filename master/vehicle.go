package master

import (
	"context"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateVehicleType(ctx context.Context, req *adminv1.CreateVehicleTypeRequest) (*adminv1.CreateVehicleTypeResponse, error) {
	name, err := parseName("name", req.GetName())
	if err != nil {
		return nil, err
	}
	capacity, err := parseCapacity("capacity_kg", req.GetCapacityKg())
	if err != nil {
		return nil, err
	}
	vt, err := h.Queries.CreateVehicleType(ctx, db.CreateVehicleTypeParams{Name: name, CapacityKg: capacity})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateVehicleTypeResponse{VehicleType: vehicleTypeProto(vt)}, nil
}

func (h *Handler) ListVehicleTypes(ctx context.Context, _ *adminv1.ListVehicleTypesRequest) (*adminv1.ListVehicleTypesResponse, error) {
	rows, err := h.Queries.ListVehicleTypes(ctx)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListVehicleTypesResponse{VehicleTypes: mapSlice(rows, vehicleTypeProto)}, nil
}

func (h *Handler) UpdateVehicleType(ctx context.Context, req *adminv1.UpdateVehicleTypeRequest) (*adminv1.UpdateVehicleTypeResponse, error) {
	id, err := parseID("vehicle_type.id", req.GetVehicleType().GetId())
	if err != nil {
		return nil, err
	}
	name, err := parseName("vehicle_type.name", req.GetVehicleType().GetName())
	if err != nil {
		return nil, err
	}
	capacity, err := parseCapacity("vehicle_type.capacity_kg", req.GetVehicleType().GetCapacityKg())
	if err != nil {
		return nil, err
	}
	vt, err := h.Queries.UpdateVehicleType(ctx, db.UpdateVehicleTypeParams{ID: id, Name: name, CapacityKg: capacity})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateVehicleTypeResponse{VehicleType: vehicleTypeProto(vt)}, nil
}

func (h *Handler) CreateVehicle(ctx context.Context, req *adminv1.CreateVehicleRequest) (*adminv1.CreateVehicleResponse, error) {
	name, err := parseName("name", req.GetName())
	if err != nil {
		return nil, err
	}
	typeID, err := parseID("vehicle_type_id", req.GetVehicleTypeId())
	if err != nil {
		return nil, err
	}
	v, err := h.Queries.CreateVehicle(ctx, db.CreateVehicleParams{Name: name, VehicleTypeID: typeID})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateVehicleResponse{Vehicle: vehicleProto(v)}, nil
}

func (h *Handler) ListVehicles(ctx context.Context, _ *adminv1.ListVehiclesRequest) (*adminv1.ListVehiclesResponse, error) {
	rows, err := h.Queries.ListVehicles(ctx)
	if err != nil {
		return nil, err
	}
	return &adminv1.ListVehiclesResponse{Vehicles: mapSlice(rows, vehicleProto)}, nil
}

func (h *Handler) UpdateVehicle(ctx context.Context, req *adminv1.UpdateVehicleRequest) (*adminv1.UpdateVehicleResponse, error) {
	id, err := parseID("vehicle.id", req.GetVehicle().GetId())
	if err != nil {
		return nil, err
	}
	name, err := parseName("vehicle.name", req.GetVehicle().GetName())
	if err != nil {
		return nil, err
	}
	typeID, err := parseID("vehicle.vehicle_type_id", req.GetVehicle().GetVehicleTypeId())
	if err != nil {
		return nil, err
	}
	v, err := h.Queries.UpdateVehicle(ctx, db.UpdateVehicleParams{ID: id, Name: name, VehicleTypeID: typeID})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateVehicleResponse{Vehicle: vehicleProto(v)}, nil
}

func vehicleTypeProto(vt db.VehicleType) *adminv1.VehicleType {
	return &adminv1.VehicleType{Id: vt.ID.String(), Name: vt.Name, CapacityKg: vt.CapacityKg}
}

func vehicleProto(v db.Vehicle) *adminv1.Vehicle {
	return &adminv1.Vehicle{Id: v.ID.String(), Name: v.Name, VehicleTypeId: v.VehicleTypeID.String()}
}
