package main

import (
	"fmt"
	"math/rand/v2"

	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// The fictional master data. Plans refer to its rows by index.
var (
	shippers     = []string{"サンプル商事", "みどり食品", "あおば建材", "ひかり飲料", "やまと日用品", "つばさ家具", "かもめ水産"}
	vehicleTypes = []vehicleType{{"2t", 2000, 3000}, {"4t", 4000, 5000}, {"4t冷蔵", 3500, 6500}}
	vehicles     = numberedVehicles(8, 8, 4) // 8 × 2t, 8 × 4t, 4 × 4t冷蔵
	drivers      = []string{
		"山田 太郎", "佐藤 花子", "鈴木 一郎", "高橋 次郎", "田中 美咲", "伊藤 健", "渡辺 陽子", "中村 大輔", "小林 真一", "加藤 由美",
		"吉田 翔", "山本 恵", "松本 誠", "井上 彩", "木村 拓也", "林 舞", "清水 剛", "山口 優子", "森 亮", "池田 千尋",
	}
)

type vehicleType struct {
	name        string
	capacityKg  int32
	baseFareYen int64
}

type vehicle struct {
	name        string
	vehicleType int
}

// numberedVehicles names vehicles 1号車, 2号車, … with counts[t] vehicles of vehicle type t.
func numberedVehicles(counts ...int) []vehicle {
	var vs []vehicle
	for t, n := range counts {
		for range n {
			vs = append(vs, vehicle{fmt.Sprintf("%d号車", len(vs)+1), t})
		}
	}
	return vs
}

// clock is a time of day in minutes since midnight.
type clock int

func (c clock) String() string { return fmt.Sprintf("%02d:%02d", c/60, c%60) }

type window struct{ from, to clock }

type place struct{ name, address string }

type delivery struct {
	shipper, vehicleType int
	pickup, dropoff      place
	window               *window // nil when any time will do
	item                 string
	quantity, weightKg   int32
	memo                 string
	status               adminv1.DeliveryStatus
}

// fareYen is the fictional agreed fare: the vehicle type's base fare and 5 yen a kilogram,
// rounded to 100 yen.
func (d delivery) fareYen() int64 {
	yen := vehicleTypes[d.vehicleType].baseFareYen + 5*int64(d.weightKg)
	return (yen + 50) / 100 * 100
}

type stop struct {
	delivery   int
	start, end clock
}

type trip struct {
	vehicle, driver int
	stops           []stop
}

// plan is one busy day. Deliveries, orders and trips refer to each other by index.
type plan struct {
	deliveries []delivery
	orders     [][]int // the deliveries of each order, all from one shipper
	trips      []trip
}

// The day as it stands at now: stops that end by then are done, and each trip carries the
// next stop's cargo.
const now clock = 11 * 60

// The plan's shape. The last vehicle has no trip.
var (
	stopsPerTrip    = []int{10, 6, 6, 7, 9, 9, 9, 10, 6, 9, 9, 5, 7, 5, 8, 4, 8, 6, 5}
	overloaded      = map[int]bool{2: true, 10: true} // trips loaded past their vehicle's capacity
	lateTrips       = map[int]bool{4: true, 9: true, 13: true}
	lateStop        = 4 // in each late trip, the stop that arrives after its time window
	unassignedCount = 14
)

type goods struct {
	item     string
	shipper  int
	unitKg   int32
	dropoffs []string // name templates taking the area
}

var (
	shops = []string{"ひまわりマート %s店", "まるやスーパー %s店", "コンビニあおぞら %s店"}
	homes = []string{"%s団地", "家具のもり %s店", "ホテルみなと %s"}
	sites = []string{"%s団地の現場", "%s小学校 改修現場", "%s駅前ビルの現場"}
	cold  = []string{"%s市場", "まるやスーパー %s店", "%s給食センター"}

	// goodsByType lists what each vehicle type carries.
	goodsByType = [][]goods{
		{{"食品", 1, 12, shops}, {"飲料", 3, 15, shops}, {"日用品", 4, 8, shops}, {"家具", 5, 30, homes}},
		{{"建材", 2, 40, sites}, {"家具", 5, 30, homes}, {"飲料", 3, 15, shops}},
		{{"冷凍食品", 6, 18, cold}, {"鮮魚", 6, 20, cold}, {"冷凍食品", 1, 18, cold}},
	}
	pickups = []place{
		{"サンプル商事 中央倉庫", "みなと市中央区港町1-4-2"},
		{"みどり食品 北工場", "みなと市北区緑町3-12-5"},
		{"あおば建材 東資材置場", "みなと市東区若葉町8-1-1"},
		{"ひかり飲料 南センター", "みなと市南区旭町2-7-9"},
		{"やまと日用品 西倉庫", "みなと市西区栄町5-3-14"},
		{"つばさ家具 東倉庫", "みなと市東区新町4-20-3"},
		{"かもめ水産 港冷蔵庫", "みなと市中央区港町6-2-1"},
	}
	areas = []string{"北", "南", "東", "西", "中央"}
	towns = []string{"本町", "栄町", "緑町", "旭町", "港町", "若葉町", "青葉町", "新町"}
	memos = []string{"裏口から搬入", "到着前に電話", "台車あり", "2階へ手運び", "検品あり"}
)

// newPlan builds the same day every time.
func newPlan() plan {
	r := rand.New(rand.NewPCG(1, 2))
	var p plan

	// add appends a delivery of about kg on vehicle type vt and returns its index.
	add := func(vt int, kg int32, status adminv1.DeliveryStatus) int {
		g := goodsByType[vt][r.IntN(len(goodsByType[vt]))]
		shipper := g.shipper
		if r.IntN(6) == 0 {
			shipper = 0 // サンプル商事 ships anything
		}
		area := areas[r.IntN(len(areas))]
		d := delivery{
			shipper:     shipper,
			vehicleType: vt,
			pickup:      pickups[shipper],
			dropoff: place{
				fmt.Sprintf(g.dropoffs[r.IntN(len(g.dropoffs))], area),
				fmt.Sprintf("みなと市%s区%s%d-%d-%d", area, towns[r.IntN(len(towns))], 1+r.IntN(9), 1+r.IntN(20), 1+r.IntN(30)),
			},
			item:     g.item,
			quantity: max(1, (kg+g.unitKg/2)/g.unitKg),
			status:   status,
		}
		d.weightKg = d.quantity * g.unitKg
		if r.IntN(10) == 0 {
			d.memo = memos[r.IntN(len(memos))]
		}
		p.deliveries = append(p.deliveries, d)
		return len(p.deliveries) - 1
	}

	for ti, n := range stopsPerTrip {
		vt := vehicles[ti].vehicleType
		load := 0.45 + 0.45*r.Float64()
		if overloaded[ti] {
			load = 1.1
		}
		shares := make([]float64, n)
		var total float64
		for i := range shares {
			shares[i] = 1 + 2*r.Float64()
			total += shares[i]
		}

		t := trip{vehicle: ti, driver: ti}
		at := clock(6*60+30) + clock(ti%4)*15
		inTransit := false
		for i, share := range shares {
			start := at
			end := start + 30 + clock(r.IntN(3))*15
			at = end + clock(r.IntN(2))*15

			status := adminv1.DeliveryStatus_DELIVERY_STATUS_ASSIGNED
			switch {
			case end <= now && r.IntN(8) == 0:
				status = adminv1.DeliveryStatus_DELIVERY_STATUS_ABSENT
			case end <= now:
				status = adminv1.DeliveryStatus_DELIVERY_STATUS_COMPLETED
			case !inTransit:
				status, inTransit = adminv1.DeliveryStatus_DELIVERY_STATUS_IN_TRANSIT, true
			}
			d := add(vt, int32(float64(vehicleTypes[vt].capacityKg)*load*share/total), status)

			switch {
			case lateTrips[ti] && i == lateStop:
				// The window closes by the hour the stop starts in.
				p.deliveries[d].window = &window{start/60*60 - 120, start / 60 * 60}
			case r.IntN(20) < 11:
				p.deliveries[d].window = &window{start/60*60 - clock(r.IntN(2))*60, (end+59)/60*60 + clock(r.IntN(2))*60}
			}
			t.stops = append(t.stops, stop{d, start, end})
		}
		p.trips = append(p.trips, t)
	}

	for i := range unassignedCount {
		d := add(i%len(vehicleTypes), 100+int32(r.IntN(800)), adminv1.DeliveryStatus_DELIVERY_STATUS_ORDERED)
		if r.IntN(2) == 0 {
			from := clock(9+r.IntN(8)) * 60
			p.deliveries[d].window = &window{from, from + clock(1+r.IntN(2))*60}
		}
	}

	// Each shipper's deliveries come in orders of one to four.
	for s := range shippers {
		var mine []int
		for i, d := range p.deliveries {
			if d.shipper == s {
				mine = append(mine, i)
			}
		}
		for len(mine) > 0 {
			n := min(len(mine), 1+r.IntN(4))
			p.orders = append(p.orders, mine[:n])
			mine = mine[n:]
		}
	}
	return p
}

// recurringOrder is a fictional recurring order. It runs from the seeded date on, for days days, or
// with no end when days is 0. Its deliveries come from one shipper and have no status.
type recurringOrder struct {
	weekdays   []adminv1.Weekday // Monday first
	days       int
	deliveries []delivery
}

var recurringOrders = []recurringOrder{
	{
		weekdays: []adminv1.Weekday{
			adminv1.Weekday_WEEKDAY_MONDAY, adminv1.Weekday_WEEKDAY_TUESDAY, adminv1.Weekday_WEEKDAY_WEDNESDAY,
			adminv1.Weekday_WEEKDAY_THURSDAY, adminv1.Weekday_WEEKDAY_FRIDAY,
		},
		deliveries: []delivery{{
			shipper: 1, vehicleType: 0, pickup: pickups[1], dropoff: place{"まるやスーパー 北店", "みなと市北区本町2-3-1"},
			window: &window{8 * 60, 10 * 60}, item: "食品", quantity: 40, weightKg: 480,
		}},
	},
	{
		weekdays: []adminv1.Weekday{adminv1.Weekday_WEEKDAY_MONDAY, adminv1.Weekday_WEEKDAY_WEDNESDAY, adminv1.Weekday_WEEKDAY_FRIDAY},
		deliveries: []delivery{
			{
				shipper: 6, vehicleType: 2, pickup: pickups[6], dropoff: place{"中央市場", "みなと市中央区港町3-1-1"},
				window: &window{5 * 60, 6 * 60}, item: "鮮魚", quantity: 60, weightKg: 1200, memo: "検品あり",
			},
			{
				shipper: 6, vehicleType: 2, pickup: pickups[6], dropoff: place{"南給食センター", "みなと市南区旭町6-4-2"},
				window: &window{7 * 60, 9 * 60}, item: "冷凍食品", quantity: 50, weightKg: 900,
			},
		},
	},
	{
		weekdays: []adminv1.Weekday{adminv1.Weekday_WEEKDAY_TUESDAY, adminv1.Weekday_WEEKDAY_THURSDAY, adminv1.Weekday_WEEKDAY_SATURDAY},
		days:     28,
		deliveries: []delivery{{
			shipper: 3, vehicleType: 0, pickup: pickups[3], dropoff: place{"コンビニあおぞら 東店", "みなと市東区若葉町5-9-3"},
			item: "飲料", quantity: 80, weightKg: 1200, memo: "台車あり",
		}},
	},
}
