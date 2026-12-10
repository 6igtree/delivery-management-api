// Package payout runs the payout to one payee for one closing date as a Temporal Workflow.
package payout

import (
	"fmt"

	"cloud.google.com/go/civil"
	"go.temporal.io/sdk/workflow"
)

const (
	TaskQueue     = "payout"
	QueryStatus   = "status"
	UpdateApprove = "approve"
)

type Status string

const (
	StatusAwaitingApproval Status = "awaiting_approval"
	StatusApproved         Status = "approved"
)

type Input struct {
	PayeeID     string
	ClosingDate civil.Date
}

// WorkflowID gives each payee and closing date exactly one payout.
func (in Input) WorkflowID() string {
	return fmt.Sprintf("payout-%s-%s", in.PayeeID, in.ClosingDate)
}

func Workflow(ctx workflow.Context, in Input) error {
	status := StatusAwaitingApproval
	err := workflow.SetQueryHandler(ctx, QueryStatus, func() (Status, error) {
		return status, nil
	})
	if err != nil {
		return err
	}
	err = workflow.SetUpdateHandler(ctx, UpdateApprove, func(workflow.Context) error {
		status = StatusApproved
		return nil
	})
	if err != nil {
		return err
	}
	return workflow.Await(ctx, func() bool { return status == StatusApproved })
}
