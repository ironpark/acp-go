package acp1_test

import (
	"context"
	"testing"
	"time"

	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp1/acp1test"
)

// quotaAgent serves quota/status on top of the helper agent.
type quotaAgent struct {
	*helperAgent
	agentConn *acp1.AgentSideConnection
}

func (a *quotaAgent) GetQuotaStatus(context.Context, *acp1.QuotaStatusRequest) (*acp1.QuotaStatusResponse, error) {
	status := acp1.QuotaMeterStatus("warning")
	return &acp1.QuotaStatusResponse{Pools: []acp1.QuotaPool{{
		PoolID: "plan",
		Meters: []acp1.QuotaMeter{{MeterID: "five-hour", Status: &status}},
	}}}, nil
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

func TestQuotaStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	agent := &quotaAgent{helperAgent: newHelperAgent(acp1.NewMemoryStore[commandSession]())}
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
}
