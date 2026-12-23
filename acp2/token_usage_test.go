package acp2_test

import (
	"context"
	"testing"
	"time"

	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/acp2/acp2test"
	"github.com/ironpark/acp-go/schema/optional"
)

// TestTokenUsageUpdates sends token_usage and the usage_update patch of the
// session's running total.
func TestTokenUsageUpdates(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := &acp2test.Client{}
	var agentConn *acp2.AgentSideConnection
	acp2test.Connect(t, func(c *acp2.AgentSideConnection) acp2.Agent {
		agentConn = c
		return &helperAgent{}
	}, client)
	stream := acp2.NewSessionStream(agentConn, "s")

	input := uint64(8)
	if err := stream.SendTokenUsage(ctx, "model-1", acp2.Usage{TotalTokens: 10, InputTokens: &input}); err != nil {
		t.Fatal(err)
	}
	if err := stream.SendTokenUsage(ctx, "", acp2.Usage{TotalTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(ctx, acp2.SessionUpdateUsageUpdate{
		CumulativeUsage: optional.Of(acp2.CumulativeUsage{
			TotalTokens: 11,
			Models:      []acp2.ModelUsage{{Model: "model-1", Usage: acp2.Usage{TotalTokens: 10}}},
		}),
	}); err != nil {
		t.Fatal(err)
	}

	var reports []acp2.SessionUpdateTokenUsage
	n, err := client.WaitFor(ctx, func(n *acp2.UpdateSessionNotification) bool {
		if u, ok := n.Update.As[acp2.SessionUpdateTokenUsage](); ok {
			reports = append(reports, u)
		}
		_, ok := n.Update.As[acp2.SessionUpdateUsageUpdate]()
		return ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) < 2 || reports[0].GetModel() != "model-1" || reports[0].Usage.GetInputTokens() != 8 || reports[1].Model != nil {
		t.Errorf("token_usage updates = %+v", reports)
	}
	update, _ := n.Update.As[acp2.SessionUpdateUsageUpdate]()
	total, ok := update.CumulativeUsage.Get()
	if !ok || total.TotalTokens != 11 || len(total.Models) != 1 {
		t.Errorf("cumulativeUsage = %+v", update.CumulativeUsage)
	}
}
