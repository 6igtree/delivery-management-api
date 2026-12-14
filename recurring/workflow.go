// Package recurring makes the orders that recurring orders call for, a week ahead, from a Temporal
// Schedule that runs every day.
package recurring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"cloud.google.com/go/civil"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/6igtree/delivery-management-api/order"
)

const (
	TaskQueue  = "recurring-orders"
	ScheduleID = "recurring-orders"
	// days is how many days each run makes orders for, today included.
	days = 7
)

// jst is Japan time, which has no daylight saving time.
var jst = time.FixedZone("JST", 9*60*60)

// orders names the activities, which are order.Handler methods. Workflows only take the names from
// it, so it stays nil.
var orders *order.Handler

// Register registers the workflows, and the activities that run on h.
func Register(w worker.Registry, h *order.Handler) {
	w.RegisterWorkflow(CreateUpcomingOrders)
	w.RegisterWorkflow(CreateOrder)
	w.RegisterActivity(h.DueRecurringOrders)
	w.RegisterActivity(h.CreateOrderFromRecurring)
}

// EnsureSchedule creates the schedule that starts CreateUpcomingOrders at 00:10 Japan time every
// day, or gives an existing one this spec, action and policies. It leaves the schedule's state
// alone, so a schedule paused by hand stays paused.
func EnsureSchedule(ctx context.Context, c client.ScheduleClient) error {
	opts := client.ScheduleOptions{
		ID: ScheduleID,
		Spec: client.ScheduleSpec{
			Calendars: []client.ScheduleCalendarSpec{{
				Hour:   []client.ScheduleRange{{Start: 0}},
				Minute: []client.ScheduleRange{{Start: 10}},
			}},
			TimeZoneName: "Asia/Tokyo",
		},
		Action: &client.ScheduleWorkflowAction{
			// The server adds the scheduled time to each run's ID.
			ID:        ScheduleID,
			Workflow:  CreateUpcomingOrders,
			TaskQueue: TaskQueue,
		},
		// Skip a run while the previous one is still going: every date falls in seven runs, so the
		// next run makes what a skipped one would have.
		Overlap: enumspb.SCHEDULE_OVERLAP_POLICY_SKIP,
		// A run the scheduler missed, for instance while the Temporal server was down, still
		// starts if the server is back within a day.
		CatchupWindow: 24 * time.Hour,
	}
	_, err := c.Create(ctx, opts)
	if !errors.Is(err, temporal.ErrScheduleAlreadyRunning) {
		return err
	}
	return c.GetHandle(ctx, ScheduleID).Update(ctx, client.ScheduleUpdateOptions{
		DoUpdate: func(in client.ScheduleUpdateInput) (*client.ScheduleUpdate, error) {
			s := in.Description.Schedule
			s.Spec = &opts.Spec
			s.Action = opts.Action
			s.Policy = &client.SchedulePolicies{Overlap: opts.Overlap, CatchupWindow: opts.CatchupWindow}
			return &client.ScheduleUpdate{Schedule: &s}, nil
		},
	})
}

// activityOptions retry a failed database call with backoff for up to an hour, then give up: every
// date falls in seven daily runs, so the next run makes what this one could not.
var activityOptions = workflow.ActivityOptions{
	StartToCloseTimeout:    30 * time.Second,
	ScheduleToCloseTimeout: time.Hour,
	RetryPolicy:            &temporal.RetryPolicy{MaximumInterval: time.Minute},
}

// CreateUpcomingOrders makes the orders due from today to six days ahead in Japan time, one child
// workflow per order. It fails if a child fails, once every child has finished.
func CreateUpcomingOrders(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, activityOptions)
	var due []order.Due
	if err := workflow.ExecuteActivity(ctx, orders.DueRecurringOrders, upcomingDates(workflow.Now(ctx))).Get(ctx, &due); err != nil {
		return err
	}
	children := make([]workflow.ChildWorkflowFuture, len(due))
	for i, d := range due {
		children[i] = workflow.ExecuteChildWorkflow(workflow.WithChildOptions(ctx, childOptions(d)), CreateOrder, d)
	}
	var errs []error
	for _, c := range children {
		// A child that exists already has made its order or is making it.
		if err := c.Get(ctx, nil); err != nil && !temporal.IsWorkflowExecutionAlreadyStartedError(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// upcomingDates lists the dates a run at now makes orders for: today in Japan and the days after.
func upcomingDates(now time.Time) []civil.Date {
	today := civil.DateOf(now.In(jst))
	ds := make([]civil.Date, days)
	for i := range ds {
		ds[i] = today.AddDays(i)
	}
	return ds
}

// childOptions give each recurring order and date one workflow ID. While Temporal keeps the
// history of a child that completed, the ID stays taken; a child that failed lets the next run
// start it again.
func childOptions(d order.Due) workflow.ChildWorkflowOptions {
	return workflow.ChildWorkflowOptions{
		WorkflowID:            fmt.Sprintf("recurring-order-%s-%s", d.RecurringOrderID, d.Date),
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY,
	}
}

// CreateOrder makes the order for one recurring order and date and returns its id, or "" when
// there was nothing to make. The database makes at most one order per recurring order and date,
// so this stays safe after Temporal has dropped the history behind the workflow ID.
func CreateOrder(ctx workflow.Context, d order.Due) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, activityOptions)
	var id string
	err := workflow.ExecuteActivity(ctx, orders.CreateOrderFromRecurring, d).Get(ctx, &id)
	return id, err
}
