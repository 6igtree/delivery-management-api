package payout

import (
	"context"
	"errors"

	"cloud.google.com/go/civil"
	"connectrpc.com/connect/v2"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	adminv1 "github.com/6igtree/delivery-management-api/gen/admin/v1"
)

// Handler serves admin.v1.PayoutService by driving the payout workflow.
type Handler struct {
	Temporal client.Client
}

func (h *Handler) StartPayout(ctx context.Context, req *adminv1.StartPayoutRequest) (*adminv1.StartPayoutResponse, error) {
	in, err := parseKey(req.GetKey())
	if err != nil {
		return nil, err
	}
	// REJECT_DUPLICATE keeps a completed payout from running again. When the ID is taken,
	// the SDK returns the existing run instead of an error.
	_, err = h.Temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                    in.WorkflowID(),
		TaskQueue:             TaskQueue,
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
	}, Workflow, in)
	if err != nil {
		return nil, err
	}
	p, err := h.payout(ctx, in)
	if err != nil {
		return nil, err
	}
	return &adminv1.StartPayoutResponse{Payout: p}, nil
}

func (h *Handler) GetPayout(ctx context.Context, req *adminv1.GetPayoutRequest) (*adminv1.GetPayoutResponse, error) {
	in, err := parseKey(req.GetKey())
	if err != nil {
		return nil, err
	}
	p, err := h.payout(ctx, in)
	if err != nil {
		return nil, err
	}
	return &adminv1.GetPayoutResponse{Payout: p}, nil
}

func (h *Handler) ApprovePayout(ctx context.Context, req *adminv1.ApprovePayoutRequest) (*adminv1.ApprovePayoutResponse, error) {
	in, err := parseKey(req.GetKey())
	if err != nil {
		return nil, err
	}
	u, err := h.Temporal.UpdateWorkflow(ctx, client.UpdateWorkflowOptions{
		WorkflowID: in.WorkflowID(),
		UpdateName: UpdateApprove,
		// One update ID per payout: the server answers a repeat approve with the first
		// one's outcome, even after the workflow has completed.
		UpdateID:     UpdateApprove,
		WaitForStage: client.WorkflowUpdateStageCompleted,
	})
	if err != nil {
		return nil, rpcError(err)
	}
	if err := u.Get(ctx, nil); err != nil {
		return nil, rpcError(err)
	}
	p, err := h.payout(ctx, in)
	if err != nil {
		return nil, err
	}
	return &adminv1.ApprovePayoutResponse{Payout: p}, nil
}

func (h *Handler) payout(ctx context.Context, in Input) (*adminv1.Payout, error) {
	v, err := h.Temporal.QueryWorkflow(ctx, in.WorkflowID(), "", QueryStatus)
	if err != nil {
		return nil, rpcError(err)
	}
	var s Status
	if err := v.Get(&s); err != nil {
		return nil, err
	}
	return &adminv1.Payout{
		Key:    &adminv1.PayoutKey{PayeeId: in.PayeeID, ClosingDate: in.ClosingDate.String()},
		Status: protoStatus[s],
	}, nil
}

var protoStatus = map[Status]adminv1.PayoutStatus{
	StatusAwaitingApproval: adminv1.PayoutStatus_PAYOUT_STATUS_AWAITING_APPROVAL,
	StatusApproved:         adminv1.PayoutStatus_PAYOUT_STATUS_APPROVED,
}

func parseKey(k *adminv1.PayoutKey) (Input, error) {
	if k.GetPayeeId() == "" {
		return Input{}, connect.NewError(connect.CodeInvalidArgument, "key.payee_id is required")
	}
	d, err := civil.ParseDate(k.GetClosingDate())
	if err != nil {
		return Input{}, connect.Errorf(connect.CodeInvalidArgument, "key.closing_date must be YYYY-MM-DD: %v", err)
	}
	return Input{PayeeID: k.GetPayeeId(), ClosingDate: d}, nil
}

func rpcError(err error) error {
	if _, ok := errors.AsType[*serviceerror.NotFound](err); ok {
		return connect.NewError(connect.CodeNotFound, err.Error())
	}
	return err
}
