package payout

import (
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"go.temporal.io/sdk/testsuite"
)

func TestWorkflowWaitsForApproval(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()

	status := func() Status {
		t.Helper()
		v, err := env.QueryWorkflow(QueryStatus)
		if err != nil {
			t.Fatal(err)
		}
		var s Status
		if err := v.Get(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	approve := func(updateID string) {
		env.UpdateWorkflow(UpdateApprove, updateID, &testsuite.TestUpdateCallback{
			OnReject: func(err error) { t.Errorf("approve %s rejected: %v", updateID, err) },
			OnComplete: func(_ any, err error) {
				if err != nil {
					t.Errorf("approve %s failed: %v", updateID, err)
				}
			},
		})
	}

	env.RegisterDelayedCallback(func() {
		if got := status(); got != StatusAwaitingApproval {
			t.Errorf("status before approve = %q, want %q", got, StatusAwaitingApproval)
		}
		approve("first")
		approve("second")
	}, time.Second)
	env.ExecuteWorkflow(Workflow, Input{PayeeID: "p1", ClosingDate: civil.Date{Year: 2026, Month: 12, Day: 31}})

	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not complete")
	}
	if err := env.GetWorkflowError(); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != StatusApproved {
		t.Errorf("status after approve = %q, want %q", got, StatusApproved)
	}
}
