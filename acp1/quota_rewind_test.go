package acp1_test

import (
	"context"
	"testing"
	"time"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp1/acp1test"
)

// quotaRewindAgent serves quota/status and session/rewind, added in schema
// v1.38, on top of the helper agent.
type quotaRewindAgent struct {
	*helperAgent
	agentConn *acp1.AgentSideConnection
}

func (a *quotaRewindAgent) GetQuotaStatus(context.Context, *acp1.QuotaStatusRequest) (*acp1.QuotaStatusResponse, error) {
	status := acp1.QuotaMeterStatus("warning")
	return &acp1.QuotaStatusResponse{Pools: []acp1.QuotaPool{{
		PoolID: "plan",
		Meters: []acp1.QuotaMeter{{MeterID: "five-hour", Status: &status}},
	}}}, nil
}

// RewindSession accepts only the cursor "cursor_ok" and reports the rewind
// before answering, as the protocol asks.
func (a *quotaRewindAgent) RewindSession(ctx context.Context, params *acp1.RewindSessionRequest) (*acp1.RewindSessionResponse, error) {
	if _, err := a.Lookup(ctx, params.SessionID); err != nil {
		return nil, err
	}
	if params.CursorID != "cursor_ok" {
		return nil, acp.InvalidParams("cursor " + string(params.CursorID) + " does not advertise rewind")
	}
	if err := acp1.NewSessionStream(a.agentConn, params.SessionID).SendRewound(ctx, params.CursorID); err != nil {
		return nil, err
	}
	return &acp1.RewindSessionResponse{}, nil
}

// quotaClient records quota/status_update notifications.
type quotaClient struct {
	acp1test.Client
	updates chan int
}

func (c *quotaClient) QuotaStatusUpdate(_ context.Context, params *acp1.QuotaStatusUpdateNotification) error {
	c.updates <- len(params.Pools)
	return nil
}

func TestQuotaStatusAndRewind(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	agent := &quotaRewindAgent{helperAgent: newHelperAgent(acp1.NewMemoryStore[commandSession]())}
	client := &quotaClient{updates: make(chan int, 1)}
	conn := acp1test.Connect(t, func(c *acp1.AgentSideConnection) acp1.Agent {
		agent.agentConn = c
		return agent
	}, client)

	if acp1.CapabilitiesOf(agent).GetQuota() == nil {
		t.Error("quota not advertised for a QuotaStatusReader")
	}
	if conn.QuotaStatus() != nil {
		t.Error("QuotaStatus before any report is not nil")
	}
	status, err := conn.GetQuotaStatus(ctx, &acp1.QuotaStatusRequest{})
	if err != nil || len(status.Pools) != 1 || status.Pools[0].Meters[0].GetStatus() != "warning" {
		t.Fatalf("quota/status = %+v, %v", status, err)
	}
	if got := conn.QuotaStatus(); got == nil || len(got.Pools) != 1 || got.Pools[0].PoolID != "plan" {
		t.Errorf("QuotaStatus = %+v", got)
	}

	// An update is a full snapshot: an empty one replaces the pools held.
	if err := agent.agentConn.QuotaStatusUpdate(ctx, &acp1.QuotaStatusUpdateNotification{Pools: []acp1.QuotaPool{}}); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-client.updates:
		if n != 0 {
			t.Errorf("listener got %d pools, want 0", n)
		}
	case <-ctx.Done():
		t.Fatal("quota/status_update not delivered")
	}
	if got := conn.QuotaStatus(); got == nil || len(got.Pools) != 0 {
		t.Errorf("QuotaStatus after update = %+v, want no pools", got)
	}

	session, err := conn.StartSession(ctx, &acp1.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Rewind(ctx, "cursor_other"); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("rewind to an unknown cursor: %v, want invalid params", err)
	}
	if err := session.Rewind(ctx, "cursor_ok"); err != nil {
		t.Fatal(err)
	}
	rewound, err := client.WaitFor(ctx, func(n *acp1.SessionNotification) bool {
		_, ok := n.Update.As[acp1.SessionUpdateSessionRewound]()
		return ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := rewound.Update.As[acp1.SessionUpdateSessionRewound](); u.CursorID != "cursor_ok" || rewound.SessionID != session.ID {
		t.Errorf("session_rewound = %+v", rewound)
	}
}
