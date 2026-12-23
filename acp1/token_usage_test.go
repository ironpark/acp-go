package acp1_test

import (
	"context"
	"testing"
	"time"

	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp1/acp1test"
	"github.com/ironpark/acp-go/schema/optional"
)

// TestTokenUsageUpdates sends token_usage and the usage_update patch of the
// session's running total.
func TestTokenUsageUpdates(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client := &acp1test.Client{}
	var agentConn *acp1.AgentSideConnection
	acp1test.Connect(t, func(c *acp1.AgentSideConnection) acp1.Agent {
		agentConn = c
		return newHelperAgent(acp1.NewMemoryStore[commandSession]())
	}, client)
	stream := acp1.NewSessionStream(agentConn, "s")

	input := uint64(8)
	if err := stream.SendTokenUsage(ctx, "model-1", acp1.Usage{TotalTokens: 10, InputTokens: &input}); err != nil {
		t.Fatal(err)
	}
	if err := stream.SendTokenUsage(ctx, "", acp1.Usage{TotalTokens: 1}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(ctx, acp1.SessionUpdateUsageUpdate{
		Used: 5, Size: 100,
		CumulativeUsage: optional.Of(acp1.CumulativeUsage{
			TotalTokens: 11,
			Models:      []acp1.ModelUsage{{Model: "model-1", Usage: acp1.Usage{TotalTokens: 10}}},
		}),
	}); err != nil {
		t.Fatal(err)
	}

	var reports []acp1.SessionUpdateTokenUsage
	n, err := client.WaitFor(ctx, func(n *acp1.SessionNotification) bool {
		if u, ok := n.Update.As[acp1.SessionUpdateTokenUsage](); ok {
			reports = append(reports, u)
		}
		_, ok := n.Update.As[acp1.SessionUpdateUsageUpdate]()
		return ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) < 2 || reports[0].GetModel() != "model-1" || reports[0].Usage.GetInputTokens() != 8 || reports[1].Model != nil {
		t.Errorf("token_usage updates = %+v", reports)
	}
	update, _ := n.Update.As[acp1.SessionUpdateUsageUpdate]()
	total, ok := update.CumulativeUsage.Get()
	if !ok || total.TotalTokens != 11 || len(total.Models) != 1 {
		t.Errorf("cumulativeUsage = %+v", update.CumulativeUsage)
	}
}
