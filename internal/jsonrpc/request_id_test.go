package jsonrpc

import (
	"encoding/json/jsontext"
	"testing"
)

func TestValidRequestID(t *testing.T) {
	for id, want := range map[string]bool{
		`"a"`: true, `""`: true, `1`: true, `-7`: true, `0`: true, `1.0`: true, `1e3`: true,
		`null`: false, `1.5`: false, `true`: false, `{}`: false, `[1]`: false,
	} {
		if got := ValidRequestID(jsontext.Value(id)); got != want {
			t.Errorf("ValidRequestID(%s) = %v, want %v", id, got, want)
		}
	}
}
