package order

import (
	"context"
	"fmt"

	"connectrpc.com/connect/v2"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

func (h *Handler) CreateOrder(ctx context.Context, req *adminv1.CreateOrderRequest) (*adminv1.CreateOrderResponse, error) {
	var p parser
	shipperID := p.id("shipper_id", req.GetShipperId())
	p.check(len(req.GetDeliveries()) > 0, "deliveries must not be empty")
	inputs := make([]db.CreateDeliveryParams, len(req.GetDeliveries()))
	for i, in := range req.GetDeliveries() {
		inputs[i] = p.delivery(fmt.Sprintf("deliveries[%d]", i), in)
	}
	if err := p.err(); err != nil {
		return nil, err
	}

	var order *adminv1.Order
	err := h.inTx(ctx, func(q *db.Queries) error {
		o, err := q.CreateOrder(ctx, db.CreateOrderParams{ShipperID: shipperID})
		if err != nil {
			return err
		}
		order = &adminv1.Order{Id: o.ID.String(), ShipperId: o.ShipperID.String()}
		for _, in := range inputs {
			in.OrderID = o.ID
			d, err := q.CreateDelivery(ctx, in)
			if err != nil {
				return err
			}
			order.Deliveries = append(order.Deliveries, deliveryProto(d))
		}
		return nil
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.CreateOrderResponse{Order: order}, nil
}

func (h *Handler) ListOrders(ctx context.Context, req *adminv1.ListOrdersRequest) (*adminv1.ListOrdersResponse, error) {
	var p parser
	date := p.date("date", req.GetDate())
	if err := p.err(); err != nil {
		return nil, err
	}
	rows, err := db.New(h.Pool).ListOrders(ctx, date)
	if err != nil {
		return nil, err
	}
	// Rows come one per delivery, grouped by order.
	var orders []*adminv1.Order
	for _, r := range rows {
		if len(orders) == 0 || orders[len(orders)-1].GetId() != r.Order.ID.String() {
			orders = append(orders, &adminv1.Order{Id: r.Order.ID.String(), ShipperId: r.Order.ShipperID.String()})
		}
		o := orders[len(orders)-1]
		o.Deliveries = append(o.Deliveries, deliveryProto(r.Delivery))
	}
	return &adminv1.ListOrdersResponse{Orders: orders}, nil
}

func (h *Handler) UpdateDelivery(ctx context.Context, req *adminv1.UpdateDeliveryRequest) (*adminv1.UpdateDeliveryResponse, error) {
	var p parser
	id := p.id("id", req.GetId())
	in := p.delivery("input", req.GetInput())
	if err := p.err(); err != nil {
		return nil, err
	}

	var d db.Delivery
	err := h.inTx(ctx, func(q *db.Queries) error {
		cur, err := q.LockDelivery(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != db.DeliveryStatusOrdered {
			return connect.Errorf(connect.CodeFailedPrecondition, "delivery %s is %s; only an ordered delivery can be changed", id, cur.Status)
		}
		d, err = q.UpdateDelivery(ctx, db.UpdateDeliveryParams{
			ID:             id,
			PickupName:     in.PickupName,
			PickupAddress:  in.PickupAddress,
			DropoffName:    in.DropoffName,
			DropoffAddress: in.DropoffAddress,
			Date:           in.Date,
			TimeFrom:       in.TimeFrom,
			TimeTo:         in.TimeTo,
			CargoItem:      in.CargoItem,
			CargoQuantity:  in.CargoQuantity,
			CargoWeightKg:  in.CargoWeightKg,
			VehicleTypeID:  in.VehicleTypeID,
			Memo:           in.Memo,
		})
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.UpdateDeliveryResponse{Delivery: deliveryProto(d)}, nil
}

func (h *Handler) ApplyDeliveryEvent(ctx context.Context, req *adminv1.ApplyDeliveryEventRequest) (*adminv1.ApplyDeliveryEventResponse, error) {
	var p parser
	id := p.id("id", req.GetId())
	ev, ok := protoEvents[req.GetEvent()]
	p.check(ok, "event must be LOAD, COMPLETE, ABSENT or CANCEL")
	if err := p.err(); err != nil {
		return nil, err
	}

	var d db.Delivery
	err := h.inTx(ctx, func(q *db.Queries) error {
		cur, err := q.LockDelivery(ctx, id)
		if err != nil {
			return err
		}
		d, err = step(ctx, q, cur, ev, db.SetDeliveryStateParams{
			TripID: cur.TripID, TripPosition: cur.TripPosition, PlannedStart: cur.PlannedStart, PlannedEnd: cur.PlannedEnd,
		})
		return err
	})
	if err != nil {
		return nil, dbError(err)
	}
	return &adminv1.ApplyDeliveryEventResponse{Delivery: deliveryProto(d)}, nil
}
