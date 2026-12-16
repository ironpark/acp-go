package acphttp

import (
	"testing"

	schema1 "github.com/ironpark/acp-go/schema/v1"
	schema2 "github.com/ironpark/acp-go/schema/v2"
)

// TestRoutedMethodsExist keeps the routing tables in step with the schema: a
// method the schema drops or renames fails here instead of silently losing
// its session routing.
func TestRoutedMethodsExist(t *testing.T) {
	known := map[string]bool{}
	for _, m := range []string{
		schema1.AgentMethodsSessionSetMode,
		schema1.AgentMethodsSessionSetConfigOption,
		schema1.AgentMethodsSessionPrompt,
		schema1.AgentMethodsSessionCancel,
		schema1.AgentMethodsSessionClose,
		schema1.AgentMethodsSessionRewind,
		schema1.AgentMethodsSessionLoad,
		schema1.AgentMethodsSessionResume,
		schema2.AgentMethodsSessionSetConfigOption,
		schema2.AgentMethodsSessionPrompt,
		schema2.AgentMethodsSessionCancel,
		schema2.AgentMethodsSessionClose,
		schema2.AgentMethodsSessionRewind,
		schema2.AgentMethodsSessionResume,
		schema2.AgentMethodsToolCallCancel,
		schema2.AgentMethodsTerminalCancel,
	} {
		known[m] = true
	}
	for _, table := range []map[string]bool{sessionScopedMethods, reattachMethods} {
		for m := range table {
			if !known[m] {
				t.Errorf("%s is routed but is not a session method of v1 or v2", m)
			}
		}
	}
}
