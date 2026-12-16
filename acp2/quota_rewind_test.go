package acp2_test

import (
	"context"
	"testing"
	"time"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/acp2/acp2test"
)

// quotaRewindAgent serves quota/status and session/rewind, added in schema
// v2.0.0-beta.7, on top of the helper agent.
type quotaRewindAgent struct {
	*helperAgent
	agentConn *acp2.AgentSideConnection
}

func (a *quotaRewindAgent) GetQuotaStatus(context.Context, *acp2.QuotaStatusRequest) (*acp2.QuotaStatusResponse, error) {
	status := acp2.QuotaMeterStatus("warning")
	return &acp2.QuotaStatusResponse{Pools: []acp2.QuotaPool{{
		PoolID: "plan",
		Meters: []acp2.QuotaMeter{{MeterID: "five-hour", Status: &status}},
	}}}, nil
}

// RewindSession accepts only the cursor "cursor_ok" and reports the rewind
// before answering, as the protocol asks.
func (a *quotaRewindAgent) RewindSession(ctx context.Context, params *acp2.RewindSessionRequest) (*acp2.RewindSessionResponse, error) {
	if _, err := a.Lookup(ctx, params.SessionID); err != nil {
		return nil, err
	}
	if params.CursorID != "cursor_ok" {
		return nil, acp.InvalidParams("cursor " + string(params.CursorID) + " does not advertise rewind")
	}
	if err := acp2.NewSessionStream(a.agentConn, params.SessionID).SendRewound(ctx, params.CursorID); err != nil {
		return nil, err
	}
	return &acp2.RewindSessionResponse{}, nil
}

// quotaClient records quota/status_update notifications.
type quotaClient struct {
	acp2test.Client
	updates chan int
}

func (c *quotaClient) QuotaStatusUpdate(_ context.Context, params *acp2.QuotaStatusUpdateNotification) error {
	c.updates <- len(params.Pools)
	return nil
}

func TestQuotaStatusAndRewind(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	agent := &quotaRewindAgent{helperAgent: &helperAgent{SessionManager: acp2.NewSessionManager(acp2.NewMemoryStore[commandSession](),
		func(context.Context, *acp2.NewSessionRequest) (acp2.SessionID, commandSession, error) {
			return acp2.GenerateSessionID(), commandSession{}, nil
		})}}
	client := &quotaClient{updates: make(chan int, 1)}
	conn := acp2test.Connect(t, func(c *acp2.AgentSideConnection) acp2.Agent {
		agent.agentConn = c
		agent.client = c
		return agent
	}, client)

	if acp2.CapabilitiesOf(agent).GetQuota() == nil {
		t.Error("quota not advertised for a QuotaStatusReader")
	}
	if conn.QuotaStatus() != nil {
		t.Error("QuotaStatus before any report is not nil")
	}
	status, err := conn.GetQuotaStatus(ctx, &acp2.QuotaStatusRequest{})
	if err != nil || len(status.Pools) != 1 || status.Pools[0].Meters[0].GetStatus() != "warning" {
		t.Fatalf("quota/status = %+v, %v", status, err)
	}
	if got := conn.QuotaStatus(); got == nil || len(got.Pools) != 1 || got.Pools[0].PoolID != "plan" {
		t.Errorf("QuotaStatus = %+v", got)
	}

	// An update is a full snapshot: an empty one replaces the pools held.
	if err := agent.agentConn.QuotaStatusUpdate(ctx, &acp2.QuotaStatusUpdateNotification{Pools: []acp2.QuotaPool{}}); err != nil {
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

	session, err := conn.StartSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Rewind(ctx, "cursor_other"); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("rewind to an unknown cursor: %v, want invalid params", err)
	}
	if err := session.Rewind(ctx, "cursor_ok"); err != nil {
		t.Fatal(err)
	}
	rewound, err := client.WaitFor(ctx, func(n *acp2.UpdateSessionNotification) bool {
		_, ok := n.Update.As[acp2.SessionUpdateSessionRewound]()
		return ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := rewound.Update.As[acp2.SessionUpdateSessionRewound](); u.CursorID != "cursor_ok" || rewound.SessionID != session.ID {
		t.Errorf("session_rewound = %+v", rewound)
	}
}
