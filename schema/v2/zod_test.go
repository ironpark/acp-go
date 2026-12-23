package schema

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"testing"

	"github.com/ironpark/acp-go/schema/internal/zod"
)

// Captured from the pinned TypeScript SDK using Zod 4.6.7. Normal Go tests
// need no Node.js installation; see ../testdata/README.md for provenance.
func TestZodSDKReference(t *testing.T) {
	data, err := os.ReadFile("../testdata/zod-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Schema  string         `json:"schema"`
		Input   jsontext.Value `json:"input"`
		Success bool           `json:"success"`
		Output  jsontext.Value `json:"output"`
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Schema, func(t *testing.T) {
			output, err := zodSchemas.Normalize(c.Schema, c.Input)
			if (err == nil) != c.Success {
				t.Fatalf("input=%s: expected success=%v, got %v", c.Input, c.Success, err)
			}
			if c.Success && !zod.Equal(output, c.Output) {
				t.Fatalf("input=%s: got %s, want %s", c.Input, output, c.Output)
			}
		})
	}
}

// A tagged union with a custom payload member sends an unknown tag to that
// member and a known one only to its own member.
func TestZodTaggedUnionCustomPayload(t *testing.T) {
	cases := []struct {
		input string
		want  string // the normalized output, or "" when rejected
	}{
		{`{"type":"text","text":"hi"}`, `{"type":"text","text":"hi"}`},
		{`{"type":"text","text":1}`, ""},
		{`{"type":"x-custom","data":1}`, `{"type":"x-custom","data":1}`},
		{`{"type":1}`, ""},
		{`{"text":"hi"}`, ""},
	}
	for _, c := range cases {
		got, err := zodSchemas.Normalize("zContentBlock", []byte(c.input))
		if c.want == "" {
			if err == nil {
				t.Errorf("%s: accepted as %s, want rejected", c.input, got)
			}
			continue
		}
		if err != nil || !zod.Equal(got, jsontext.Value(c.want)) {
			t.Errorf("%s = %s, %v; want %s", c.input, got, err, c.want)
		}
	}
}
