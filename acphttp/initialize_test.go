package acphttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp2"
)

// TestClientInitializesAgainAfterRejectionWithoutConnection has the server
// reject the first initialize without creating a connection.
func TestClientInitializesAgainAfterRejectionWithoutConnection(t *testing.T) {
	server := NewServer(fakeAgent)
	defer server.Close()
	var posts atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && posts.Add(1) == 1 {
			if r.Header.Get(ConnectionIDHeader) != "" {
				t.Error("the first initialize names a connection")
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"Invalid params"}}`))
			return
		}
		server.ServeHTTP(w, r)
	}))
	defer ts.Close()
	client := NewClientTransport(ts.URL)
	defer client.Close()

	call(t, client, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	expect(t, client, `-32602`)
	call(t, client, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{}}`)
	expect(t, client, `"protocolVersion":1`)
	call(t, client, `{"jsonrpc":"2.0","id":3,"method":"session/new","params":{}}`)
	expect(t, client, `"sessionId":"s1"`)
}

// TestClientRefusesResultWithoutConnection keeps a successful initialize
// without a connection id an error: nothing could be sent after it.
func TestClientRefusesResultWithoutConnection(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1}}`))
	}))
	defer ts.Close()
	client := NewClientTransport(ts.URL)
	defer client.Close()
	err := client.WriteMessage(t.Context(), []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
	if err == nil {
		_, err = readWithin(t, client)
	}
	if err == nil || !strings.Contains(err.Error(), ConnectionIDHeader) {
		t.Fatalf("initialize without a connection id: %v", err)
	}
}

// v2InitAgent only answers initialize; the embedded nil Agent is never called.
type v2InitAgent struct{ acp2.Agent }

func (v2InitAgent) Initialize(context.Context, *acp2.InitializeRequest) (*acp2.InitializeResponse, error) {
	return &acp2.InitializeResponse{ProtocolVersion: 2, Info: acp2.Implementation{Name: "a", Version: "0"}}, nil
}

func serveV2(ctx context.Context, tr acp.Transport) error {
	return acp2.NewAgentSideConnection(func(*acp2.AgentSideConnection) acp2.Agent { return v2InitAgent{} }, tr).Start(ctx)
}

const v2Initialize = `"method":"initialize","params":{"protocolVersion":2,"capabilities":{},"info":{"name":"c","version":"0"}}}`

// TestInitializeWithNullID answers an id v2 does not allow with -32600 and a
// null id, on both transports, and then serves a valid initialize.
func TestInitializeWithNullID(t *testing.T) {
	server := NewServer(serveV2)
	ts := httptest.NewServer(server)
	defer ts.Close()
	defer server.Close()
	ws, err := DialWebSocket(t.Context(), "ws"+strings.TrimPrefix(ts.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	for name, client := range map[string]acp.Transport{"websocket": ws, "http": NewClientTransport(ts.URL)} {
		t.Run(name, func(t *testing.T) {
			defer client.Close()
			for _, step := range []struct{ id, want string }{{"null", "-32600"}, {"1", `"protocolVersion":2`}} {
				if err := client.WriteMessage(t.Context(), []byte(`{"jsonrpc":"2.0","id":`+step.id+`,`+v2Initialize)); err != nil {
					t.Fatal(err)
				}
				got, err := readWithin(t, client)
				if err != nil || !strings.Contains(string(got), step.want) || !strings.Contains(string(got), `"id":`+step.id) {
					t.Fatalf("id %s: got %s, %v; want %s", step.id, got, err, step.want)
				}
			}
		})
	}
}
