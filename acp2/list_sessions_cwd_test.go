package acp2_test

import (
	"testing"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp2"
)

type cwdSession struct{}

func (cwdSession) SessionInfo() acp2.SessionInfo { return acp2.SessionInfo{Cwd: "/work"} }

func TestListSessionsRefusesARelativeCwd(t *testing.T) {
	manager := acp2.NewSessionManager(acp2.NewMemoryStore[cwdSession](), nil)
	relative, absolute := acp2.AbsolutePath("work"), acp2.AbsolutePath("/work")
	if _, err := manager.ListSessions(t.Context(), &acp2.ListSessionsRequest{Cwd: &relative}); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("relative cwd: %v, want invalid params", err)
	}
	if _, err := manager.ListSessions(t.Context(), &acp2.ListSessionsRequest{Cwd: &absolute}); err != nil {
		t.Errorf("absolute cwd: %v", err)
	}
}
