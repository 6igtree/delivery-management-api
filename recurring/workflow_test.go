package recurring

import (
	"errors"
	"slices"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/6igtree/delivery-management-api/order"
)

func TestCreateUpcomingOrders(t *testing.T) {
	env := newEnv()
	// 00:10 on Tuesday 2026-12-15 in Japan, still Monday in UTC.
	env.SetStartTime(time.Date(2026, 12, 14, 15, 10, 0, 0, time.UTC))
	a, b := uuid.New(), uuid.New()
	due := []order.Due{
		{RecurringOrderID: a, Date: date(15)},
		{RecurringOrderID: b, Date: date(15)},
		{RecurringOrderID: a, Date: date(17)},
	}

	week := []civil.Date{date(15), date(16), date(17), date(18), date(19), date(20), date(21)}
	env.OnActivity(orders.DueRecurringOrders, mock.Anything, week).Return(due, nil).Once()
	for _, d := range due {
		env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, d).Return("order", nil).Once()
	}
	var started []string
	env.SetOnChildWorkflowStartedListener(func(info *workflow.Info, _ workflow.Context, _ converter.EncodedValues) {
		started = append(started, info.WorkflowExecution.ID)
	})

	env.ExecuteWorkflow(CreateUpcomingOrders)
	assertCompleted(t, env)
	env.AssertExpectations(t)
	want := []string{
		"recurring-order-" + a.String() + "-2026-12-15",
		"recurring-order-" + b.String() + "-2026-12-15",
		"recurring-order-" + a.String() + "-2026-12-17",
	}
	slices.Sort(started)
	slices.Sort(want)
	if !slices.Equal(started, want) {
		t.Errorf("started children %q, want %q", started, want)
	}
}

func TestCreateUpcomingOrdersAfterAnEarlierRun(t *testing.T) {
	env := newEnv()
	made := order.Due{RecurringOrderID: uuid.New(), Date: date(15)}
	failed := order.Due{RecurringOrderID: uuid.New(), Date: date(15)}
	fresh := order.Due{RecurringOrderID: uuid.New(), Date: date(16)}

	env.OnActivity(orders.DueRecurringOrders, mock.Anything, mock.Anything).Return([]order.Due{made, failed, fresh}, nil).Once()
	// The earlier run made one order and failed to make the other. The new run makes the failed
	// one and the fresh one, and leaves the made one alone.
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, made).Return("order", nil).Once()
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, failed).Return("", temporal.NewNonRetryableApplicationError("database gone", "test", nil)).Once()
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, failed).Return("order", nil).Once()
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, fresh).Return("order", nil).Once()

	env.ExecuteWorkflow(earlierRunThenCreateUpcomingOrders, []order.Due{made, failed})
	assertCompleted(t, env)
	env.AssertExpectations(t)
}

// earlierRunThenCreateUpcomingOrders starts the children for earlier as an earlier run would, then
// runs CreateUpcomingOrders, which finds those children's workflow IDs in use.
func earlierRunThenCreateUpcomingOrders(ctx workflow.Context, earlier []order.Due) error {
	for _, d := range earlier {
		_ = workflow.ExecuteChildWorkflow(workflow.WithChildOptions(ctx, childOptions(d)), CreateOrder, d).Get(ctx, nil)
	}
	return workflow.ExecuteChildWorkflow(ctx, CreateUpcomingOrders).Get(ctx, nil)
}

func TestCreateUpcomingOrdersFailsAfterTheOtherChildren(t *testing.T) {
	env := newEnv()
	broken := order.Due{RecurringOrderID: uuid.New(), Date: date(15)}
	fine := order.Due{RecurringOrderID: uuid.New(), Date: date(15)}
	env.OnActivity(orders.DueRecurringOrders, mock.Anything, mock.Anything).Return([]order.Due{broken, fine}, nil).Once()
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, broken).Return("", temporal.NewNonRetryableApplicationError("bad row", "test", nil)).Once()
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, fine).Return("order", nil).Once()

	env.ExecuteWorkflow(CreateUpcomingOrders)
	if err := env.GetWorkflowError(); err == nil {
		t.Error("the run succeeded although a child failed")
	}
	env.AssertExpectations(t)
}

func TestCreateOrderRetries(t *testing.T) {
	env := newEnv()
	d := order.Due{RecurringOrderID: uuid.New(), Date: date(15)}
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, d).Return("", errors.New("connection refused")).Times(3)
	env.OnActivity(orders.CreateOrderFromRecurring, mock.Anything, d).Return("order-1", nil).Once()

	env.ExecuteWorkflow(CreateOrder, d)
	assertCompleted(t, env)
	var id string
	if err := env.GetWorkflowResult(&id); err != nil || id != "order-1" {
		t.Errorf("result = %q, %v; want order-1", id, err)
	}
	env.AssertExpectations(t)
}

func newEnv() *testsuite.TestWorkflowEnvironment {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterWorkflow(CreateUpcomingOrders)
	env.RegisterWorkflow(CreateOrder)
	return env
}

func assertCompleted(t *testing.T, env *testsuite.TestWorkflowEnvironment) {
	t.Helper()
	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not complete")
	}
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
}

// date is a day in December 2026.
func date(day int) civil.Date {
	return civil.Date{Year: 2026, Month: time.December, Day: day}
}
