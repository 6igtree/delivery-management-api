package main

import (
	"slices"
	"testing"

	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// TestPlan checks the day has what the dispatch screen needs to be judged on.
func TestPlan(t *testing.T) {
	p := newPlan()

	if got := len(p.deliveries); got < 140 || got > 160 {
		t.Errorf("%d deliveries, want about 150", got)
	}
	inOrders := 0
	for _, o := range p.orders {
		inOrders += len(o)
		for _, i := range o {
			if p.deliveries[i].shipper != p.deliveries[o[0]].shipper {
				t.Errorf("order %v mixes shippers", o)
			}
		}
	}
	if inOrders != len(p.deliveries) {
		t.Errorf("orders hold %d deliveries, want all %d", inOrders, len(p.deliveries))
	}

	onTrip := map[int]bool{}
	usedVehicles := map[int]bool{}
	overloadedTrips, lateStops := 0, 0
	for _, tr := range p.trips {
		usedVehicles[tr.vehicle] = true
		vt := vehicles[tr.vehicle].vehicleType
		var kg int32
		var prevEnd clock
		for _, s := range tr.stops {
			d := p.deliveries[s.delivery]
			onTrip[s.delivery] = true
			kg += d.weightKg
			if d.vehicleType != vt {
				t.Errorf("delivery %d needs %s but rides on %s", s.delivery, vehicleTypes[d.vehicleType].name, vehicleTypes[vt].name)
			}
			if d.status == adminv1.DeliveryStatus_DELIVERY_STATUS_ORDERED || d.status == adminv1.DeliveryStatus_DELIVERY_STATUS_CANCELED {
				t.Errorf("delivery %d is on a trip but %s", s.delivery, d.status)
			}
			if s.start < prevEnd || s.end <= s.start || s.end >= 24*60 {
				t.Errorf("stop %v overlaps the previous one or leaves the day", s)
			}
			prevEnd = s.end
			if w := d.window; w != nil {
				if w.from >= w.to {
					t.Errorf("delivery %d has an empty window %v", s.delivery, *w)
				}
				if s.start < w.from || s.end > w.to {
					lateStops++
				}
			}
		}
		if kg > vehicleTypes[vt].capacityKg {
			overloadedTrips++
		}
	}

	unassigned := 0
	for i, d := range p.deliveries {
		if !onTrip[i] {
			unassigned++
			if d.status != adminv1.DeliveryStatus_DELIVERY_STATUS_ORDERED {
				t.Errorf("unassigned delivery %d is %s", i, d.status)
			}
		}
	}
	if unassigned != 14 {
		t.Errorf("%d unassigned deliveries, want 14", unassigned)
	}
	if overloadedTrips != 2 {
		t.Errorf("%d trips over capacity, want 2", overloadedTrips)
	}
	if lateStops != 3 {
		t.Errorf("%d stops outside their time window, want 3", lateStops)
	}
	if idle := len(vehicles) - len(usedVehicles); idle != 1 || len(usedVehicles) != len(p.trips) {
		t.Errorf("%d vehicles without a trip and %d trips, want 1 and one trip per other vehicle", idle, len(p.trips))
	}
	if len(shippers) != 7 || len(drivers) != 20 || len(vehicles) != 20 {
		t.Errorf("%d shippers, %d drivers, %d vehicles; want 7, 20, 20", len(shippers), len(drivers), len(vehicles))
	}
}

// TestRecurringOrders checks that seed can create each recurring order and find it again on the
// next run, which compares weekdays in the order the API returns them.
func TestRecurringOrders(t *testing.T) {
	for i, r := range recurringOrders {
		if !slices.IsSorted(r.weekdays) || len(slices.Compact(slices.Clone(r.weekdays))) != len(r.weekdays) {
			t.Errorf("recurring order %d has weekdays %v, want each at most once, Monday first", i, r.weekdays)
		}
		for _, d := range r.deliveries {
			if d.shipper != r.deliveries[0].shipper {
				t.Errorf("recurring order %d mixes shippers", i)
			}
		}
	}
}
