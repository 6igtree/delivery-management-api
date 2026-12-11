package master_test

import (
	"cmp"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	"github.com/6igtree/delivery-management-api/db"
	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
	"github.com/6igtree/delivery-management-api/gen/admin/v1/adminv1connect"
	"github.com/6igtree/delivery-management-api/master"
)

func TestShipperService(t *testing.T) {
	ctx := t.Context()
	c := adminv1connect.NewShipperServiceClient(newClient(t))
	run := rand.Text()

	created, err := c.CreateShipper(ctx, &adminv1.CreateShipperRequest{Name: "  shipper a " + run + "　"})
	must(t, err)
	a := created.GetShipper()
	assertEqual(t, a, &adminv1.Shipper{Id: a.GetId(), Name: "shipper a " + run})
	created, err = c.CreateShipper(ctx, &adminv1.CreateShipperRequest{Name: "shipper b " + run})
	must(t, err)
	b := &adminv1.Shipper{Id: created.GetShipper().GetId(), Name: "shipper b " + run}

	renamed := &adminv1.Shipper{Id: a.GetId(), Name: "shipper c " + run}
	updated, err := c.UpdateShipper(ctx, &adminv1.UpdateShipperRequest{Shipper: renamed})
	must(t, err)
	assertEqual(t, updated.GetShipper(), renamed)

	listed, err := c.ListShippers(ctx, &adminv1.ListShippersRequest{})
	must(t, err)
	assertListed(t, listed.GetShippers(), renamed, b)

	assertCodes(t, []codeCase{
		{"create with a blank name", errOf(c.CreateShipper(ctx, &adminv1.CreateShipperRequest{Name: " 　"})), connect.CodeInvalidArgument},
		{"update with a blank name", errOf(c.UpdateShipper(ctx, &adminv1.UpdateShipperRequest{Shipper: &adminv1.Shipper{Id: b.GetId()}})), connect.CodeInvalidArgument},
		{"update with a malformed id", errOf(c.UpdateShipper(ctx, &adminv1.UpdateShipperRequest{Shipper: &adminv1.Shipper{Id: "s-1", Name: "x"}})), connect.CodeInvalidArgument},
		{"update a missing shipper", errOf(c.UpdateShipper(ctx, &adminv1.UpdateShipperRequest{Shipper: &adminv1.Shipper{Id: uuid.NewString(), Name: "x"}})), connect.CodeNotFound},
	})
}

func TestDriverService(t *testing.T) {
	ctx := t.Context()
	c := adminv1connect.NewDriverServiceClient(newClient(t))
	run := rand.Text()

	created, err := c.CreateDriver(ctx, &adminv1.CreateDriverRequest{Name: "  driver a " + run + "　"})
	must(t, err)
	a := created.GetDriver()
	assertEqual(t, a, &adminv1.Driver{Id: a.GetId(), Name: "driver a " + run})
	created, err = c.CreateDriver(ctx, &adminv1.CreateDriverRequest{Name: "driver b " + run})
	must(t, err)
	b := &adminv1.Driver{Id: created.GetDriver().GetId(), Name: "driver b " + run}

	renamed := &adminv1.Driver{Id: a.GetId(), Name: "driver c " + run}
	updated, err := c.UpdateDriver(ctx, &adminv1.UpdateDriverRequest{Driver: renamed})
	must(t, err)
	assertEqual(t, updated.GetDriver(), renamed)

	listed, err := c.ListDrivers(ctx, &adminv1.ListDriversRequest{})
	must(t, err)
	assertListed(t, listed.GetDrivers(), renamed, b)

	assertCodes(t, []codeCase{
		{"create with a blank name", errOf(c.CreateDriver(ctx, &adminv1.CreateDriverRequest{Name: " 　"})), connect.CodeInvalidArgument},
		{"update with a blank name", errOf(c.UpdateDriver(ctx, &adminv1.UpdateDriverRequest{Driver: &adminv1.Driver{Id: b.GetId()}})), connect.CodeInvalidArgument},
		{"update with a malformed id", errOf(c.UpdateDriver(ctx, &adminv1.UpdateDriverRequest{Driver: &adminv1.Driver{Id: "d-1", Name: "x"}})), connect.CodeInvalidArgument},
		{"update a missing driver", errOf(c.UpdateDriver(ctx, &adminv1.UpdateDriverRequest{Driver: &adminv1.Driver{Id: uuid.NewString(), Name: "x"}})), connect.CodeNotFound},
	})
}

func TestVehicleService(t *testing.T) {
	ctx := t.Context()
	c := adminv1connect.NewVehicleServiceClient(newClient(t))
	run := rand.Text()

	createdType, err := c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: " type a " + run, CapacityKg: 2000})
	must(t, err)
	typeA := createdType.GetVehicleType()
	assertEqual(t, typeA, &adminv1.VehicleType{Id: typeA.GetId(), Name: "type a " + run, CapacityKg: 2000})
	createdType, err = c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: "type b " + run, CapacityKg: 4000})
	must(t, err)
	typeB := &adminv1.VehicleType{Id: createdType.GetVehicleType().GetId(), Name: "type b " + run, CapacityKg: 4000}

	renamedType := &adminv1.VehicleType{Id: typeA.GetId(), Name: "type c " + run, CapacityKg: 3500}
	updatedType, err := c.UpdateVehicleType(ctx, &adminv1.UpdateVehicleTypeRequest{VehicleType: renamedType})
	must(t, err)
	assertEqual(t, updatedType.GetVehicleType(), renamedType)

	listedTypes, err := c.ListVehicleTypes(ctx, &adminv1.ListVehicleTypesRequest{})
	must(t, err)
	assertListed(t, listedTypes.GetVehicleTypes(), renamedType, typeB)

	created, err := c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: " vehicle a " + run, VehicleTypeId: typeA.GetId()})
	must(t, err)
	a := created.GetVehicle()
	assertEqual(t, a, &adminv1.Vehicle{Id: a.GetId(), Name: "vehicle a " + run, VehicleTypeId: typeA.GetId()})
	created, err = c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: "vehicle b " + run, VehicleTypeId: typeA.GetId()})
	must(t, err)
	b := &adminv1.Vehicle{Id: created.GetVehicle().GetId(), Name: "vehicle b " + run, VehicleTypeId: typeA.GetId()}

	moved := &adminv1.Vehicle{Id: a.GetId(), Name: "vehicle c " + run, VehicleTypeId: typeB.GetId()}
	updated, err := c.UpdateVehicle(ctx, &adminv1.UpdateVehicleRequest{Vehicle: moved})
	must(t, err)
	assertEqual(t, updated.GetVehicle(), moved)

	listed, err := c.ListVehicles(ctx, &adminv1.ListVehiclesRequest{})
	must(t, err)
	assertListed(t, listed.GetVehicles(), moved, b)

	unknownType := uuid.NewString()
	assertCodes(t, []codeCase{
		{"create a type with a blank name", errOf(c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: " 　", CapacityKg: 2000})), connect.CodeInvalidArgument},
		{"create a type without a capacity", errOf(c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: "type d " + run})), connect.CodeInvalidArgument},
		{"create a type with a negative capacity", errOf(c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: "type d " + run, CapacityKg: -1})), connect.CodeInvalidArgument},
		{"create a type with a taken name", errOf(c.CreateVehicleType(ctx, &adminv1.CreateVehicleTypeRequest{Name: typeB.GetName(), CapacityKg: 2000})), connect.CodeAlreadyExists},
		{"update a type without a capacity", errOf(c.UpdateVehicleType(ctx, &adminv1.UpdateVehicleTypeRequest{VehicleType: &adminv1.VehicleType{Id: typeB.GetId(), Name: typeB.GetName()}})), connect.CodeInvalidArgument},
		{"rename a type to a taken name", errOf(c.UpdateVehicleType(ctx, &adminv1.UpdateVehicleTypeRequest{VehicleType: &adminv1.VehicleType{Id: typeB.GetId(), Name: renamedType.GetName(), CapacityKg: 2000}})), connect.CodeAlreadyExists},
		{"update a type with a malformed id", errOf(c.UpdateVehicleType(ctx, &adminv1.UpdateVehicleTypeRequest{VehicleType: &adminv1.VehicleType{Id: "t-1", Name: "x", CapacityKg: 2000}})), connect.CodeInvalidArgument},
		{"update a missing type", errOf(c.UpdateVehicleType(ctx, &adminv1.UpdateVehicleTypeRequest{VehicleType: &adminv1.VehicleType{Id: uuid.NewString(), Name: "x", CapacityKg: 2000}})), connect.CodeNotFound},
		{"create a vehicle with a blank name", errOf(c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: " ", VehicleTypeId: typeA.GetId()})), connect.CodeInvalidArgument},
		{"create a vehicle with a taken name", errOf(c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: b.GetName(), VehicleTypeId: typeA.GetId()})), connect.CodeAlreadyExists},
		{"create a vehicle with a malformed type id", errOf(c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: "vehicle d " + run})), connect.CodeInvalidArgument},
		{"create a vehicle with an unknown type", errOf(c.CreateVehicle(ctx, &adminv1.CreateVehicleRequest{Name: "vehicle d " + run, VehicleTypeId: unknownType})), connect.CodeInvalidArgument},
		{"rename a vehicle to a taken name", errOf(c.UpdateVehicle(ctx, &adminv1.UpdateVehicleRequest{Vehicle: &adminv1.Vehicle{Id: b.GetId(), Name: moved.GetName(), VehicleTypeId: typeA.GetId()}})), connect.CodeAlreadyExists},
		{"move a vehicle to an unknown type", errOf(c.UpdateVehicle(ctx, &adminv1.UpdateVehicleRequest{Vehicle: &adminv1.Vehicle{Id: b.GetId(), Name: b.GetName(), VehicleTypeId: unknownType}})), connect.CodeInvalidArgument},
		{"update a vehicle with a malformed id", errOf(c.UpdateVehicle(ctx, &adminv1.UpdateVehicleRequest{Vehicle: &adminv1.Vehicle{Id: "v-1", Name: "x", VehicleTypeId: typeA.GetId()}})), connect.CodeInvalidArgument},
		{"update a missing vehicle", errOf(c.UpdateVehicle(ctx, &adminv1.UpdateVehicleRequest{Vehicle: &adminv1.Vehicle{Id: uuid.NewString(), Name: "x", VehicleTypeId: typeA.GetId()}})), connect.CodeNotFound},
	})
}

// newClient serves the master handler over HTTP, backed by the Postgres at DATABASE_URL
// (default: the one in compose.yaml). The schema must already be migrated.
func newClient(t *testing.T) *connect.Client {
	t.Helper()
	url := cmp.Or(os.Getenv("DATABASE_URL"), "postgres://delivery:delivery@localhost:5432/delivery")
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("Postgres is not reachable; start it with docker compose up -d --wait: %v", err)
	}

	h := &master.Handler{Queries: db.New(pool)}
	server := connect.NewServer()
	adminv1connect.RegisterShipperServiceHandler(server, h)
	adminv1connect.RegisterDriverServiceHandler(server, h)
	adminv1connect.RegisterVehicleServiceHandler(server, h)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertEqual(t *testing.T, got, want proto.Message) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

type withID interface {
	proto.Message
	GetId() string
}

// assertListed checks that list holds want, in that order. The database keeps rows from
// earlier runs, so rows with other ids are skipped.
func assertListed[M withID](t *testing.T, list []M, want ...M) {
	t.Helper()
	got := slices.DeleteFunc(slices.Clone(list), func(m M) bool {
		return !slices.ContainsFunc(want, func(w M) bool { return w.GetId() == m.GetId() })
	})
	if !slices.EqualFunc(got, want, func(a, b M) bool { return proto.Equal(a, b) }) {
		t.Errorf("listed %v, want %v", got, want)
	}
}

type codeCase struct {
	name string
	err  error
	want connect.Code
}

func errOf[T any](_ T, err error) error { return err }

func assertCodes(t *testing.T, cases []codeCase) {
	t.Helper()
	for _, c := range cases {
		if got := connect.CodeOf(c.err); got != c.want {
			t.Errorf("%s: code = %v, want %v (err: %v)", c.name, got, c.want, c.err)
		}
	}
}
