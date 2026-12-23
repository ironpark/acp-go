package router_test

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/router"
)

// rejectingV1Agent answers initialize with an error.
type rejectingV1Agent struct{ v1Agent }

func (a *rejectingV1Agent) Initialize(context.Context, *acp1.InitializeRequest) (*acp1.InitializeResponse, error) {
	return nil, acp.InvalidRequest("v1 declines")
}

// slowV2Agent holds each initialize until release is closed.
type slowV2Agent struct {
	v2Agent
	started chan struct{}
	release chan struct{}
}

func (a *slowV2Agent) Initialize(ctx context.Context, params *acp2.InitializeRequest) (*acp2.InitializeResponse, error) {
	a.started <- struct{}{}
	<-a.release
	return a.v2Agent.Initialize(ctx, params)
}

// conns records the façade connections a router creates.
type conns struct {
	v1 chan *acp1.AgentSideConnection
	v2 chan *acp2.AgentSideConnection
}

// repeatRouter configures both versions with agents that accept any number of
// initialize requests, and records each connection the router opens.
func repeatRouter(v1 acp1.Agent, v2 acp2.Agent) (*router.ProtocolRouter, conns) {
	c := conns{v1: make(chan *acp1.AgentSideConnection, 8), v2: make(chan *acp2.AgentSideConnection, 8)}
	if v1 == nil {
		v1 = &v1Agent{initialized: make(chan *acp1.InitializeRequest, 16)}
	}
	if v2 == nil {
		v2 = &v2Agent{initialized: make(chan *acp2.InitializeRequest, 16)}
	}
	r := router.New().
		WithV1(func(conn *acp1.AgentSideConnection) acp1.Agent { c.v1 <- conn; return v1 }).
		WithV2(func(conn *acp2.AgentSideConnection) acp2.Agent { c.v2 <- conn; return v2 })
	return r, c
}

const (
	initV1 = `"method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"c","version":"0"}}}`
	initV2 = `"method":"initialize","params":{"protocolVersion":2,"info":{"name":"c","version":"0"}}}`
	initV3 = `"method":"initialize","params":{"protocolVersion":3,"info":{"name":"c","version":"0"}}}`
)

func request(id int, rest string) string {
	data, _ := json.Marshal(id)
	return `{"jsonrpc":"2.0","id":` + string(data) + `,` + rest
}

// expectVersion checks that msg answers id with protocolVersion version.
func expectVersion(t *testing.T, msg map[string]any, id string, version int) {
	t.Helper()
	data, _ := json.Marshal(msg)
	want := `"protocolVersion":` + string(rune('0'+version))
	if got := string(data); !strings.Contains(got, `"id":`+id) || !strings.Contains(got, want) || strings.Contains(got, `"error"`) {
		t.Fatalf("response = %s, want id %s with %s", got, id, want)
	}
}

func (p *peer) receiveAny() map[string]any {
	p.t.Helper()
	raw := p.receive()
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		var x any
		_ = json.Unmarshal(v, &x)
		out[k] = x
	}
	return out
}

func (p *peer) newSession(id int) string {
	p.t.Helper()
	p.send(request(id, `"method":"session/new","params":{"cwd":"/tmp","mcpServers":[]}}`))
	return string(p.receive()["result"])
}

func waitDone(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not close", what)
	}
}

func TestRepeatedInitializeSwitchesVersions(t *testing.T) {
	r, c := repeatRouter(nil, nil)
	p := serve(t, r)

	// A client that supports v1 and v3 asks for v3 and gets v2.
	p.send(request(1, initV3))
	expectVersion(t, p.receiveAny(), "1", 2)
	v2conn := <-c.v2

	// It falls back to v1, which moves the connection to the v1 agent.
	p.send(request(2, initV1))
	expectVersion(t, p.receiveAny(), "2", 1)
	waitDone(t, v2conn.Done(), "the replaced v2 connection")
	v1conn := <-c.v1

	// And back to v2 on a fresh connection.
	p.send(request(3, initV2))
	expectVersion(t, p.receiveAny(), "3", 2)
	waitDone(t, v1conn.Done(), "the replaced v1 connection")
	if got := p.newSession(4); !strings.Contains(got, "v2-session") {
		t.Fatalf("session/new = %s, want the v2 agent", got)
	}
}

func TestRepeatedInitializeForTheSameVersionStays(t *testing.T) {
	r, c := repeatRouter(nil, nil)
	p := serve(t, r)

	p.send(request(1, initV2))
	expectVersion(t, p.receiveAny(), "1", 2)
	<-c.v2
	p.send(request(2, initV3))
	expectVersion(t, p.receiveAny(), "2", 2)
	if got := p.newSession(3); !strings.Contains(got, "v2-session") {
		t.Fatalf("session/new = %s", got)
	}
	select {
	case <-c.v2:
		t.Fatal("a repeat for the version in use opened another connection")
	default:
	}
}

func TestRejectedRepeatKeepsThePreviousVersion(t *testing.T) {
	r, c := repeatRouter(&rejectingV1Agent{}, nil)
	p := serve(t, r)

	p.send(request(1, initV2))
	expectVersion(t, p.receiveAny(), "1", 2)
	v2conn := <-c.v2

	p.send(request(2, initV1))
	if code, text := errorOf(t, p.receive()); code != int64(acp.ErrorCodeInvalidRequest) || !strings.Contains(text, "v1 declines") {
		t.Fatalf("error = %d %q, want the v1 agent's rejection", code, text)
	}
	waitDone(t, (<-c.v1).Done(), "the rejecting v1 connection")
	select {
	case <-v2conn.Done():
		t.Fatal("the v2 connection closed")
	default:
	}
	if got := p.newSession(3); !strings.Contains(got, "v2-session") {
		t.Fatalf("session/new = %s, want the v2 agent", got)
	}
}

func TestRepeatForUnsupportedVersionListsEveryVersion(t *testing.T) {
	r, _ := repeatRouter(nil, nil)
	p := serve(t, r)

	p.send(request(1, initV2))
	expectVersion(t, p.receiveAny(), "1", 2)
	p.send(request(2, `"method":"initialize","params":{"protocolVersion":0}}`))
	msg := p.receive()
	var e struct {
		Code int64 `json:"code"`
		Data struct {
			Supported []uint16 `json:"supported"`
		} `json:"data"`
	}
	if err := json.Unmarshal(msg["error"], &e); err != nil || e.Code != int64(acp.ErrorCodeUnsupportedProtocolVersion) || len(e.Data.Supported) != 2 {
		t.Fatalf("error = %s, want -32022 with supported [1 2]", msg["error"])
	}
	if got := p.newSession(3); !strings.Contains(got, "v2-session") {
		t.Fatalf("session/new = %s, want the v2 agent", got)
	}
}

func TestNoRepeatsAfterAnotherRequest(t *testing.T) {
	r, c := repeatRouter(nil, nil)
	p := serve(t, r)

	p.send(request(1, initV2))
	expectVersion(t, p.receiveAny(), "1", 2)
	p.newSession(2)

	// The v1 initialize goes to the v2 agent unchanged, which rejects it.
	p.send(request(3, initV1))
	if code, _ := errorOf(t, p.receive()); code != int64(acp.ErrorCodeUnsupportedProtocolVersion) {
		t.Fatalf("code = %d, want the v2 agent's -32022", code)
	}
	select {
	case <-c.v1:
		t.Fatal("the router opened a v1 connection")
	default:
	}
}

func TestRepeatBeforeTheResponseGoesToTheSameAgent(t *testing.T) {
	v2 := &slowV2Agent{
		v2Agent: v2Agent{initialized: make(chan *acp2.InitializeRequest, 16)},
		started: make(chan struct{}, 16),
		release: make(chan struct{}),
	}
	r, c := repeatRouter(nil, v2)
	p := serve(t, r)

	p.send(request(1, initV2))
	<-v2.started
	// Unanswered yet, so the v2 agent's own rules apply: it rejects v1.
	p.send(request(2, initV1))
	if code, _ := errorOf(t, p.receive()); code != int64(acp.ErrorCodeUnsupportedProtocolVersion) {
		t.Fatalf("code = %d, want the v2 agent's -32022", code)
	}
	close(v2.release)
	expectVersion(t, p.receiveAny(), "1", 2)
	select {
	case <-c.v1:
		t.Fatal("the router opened a v1 connection")
	default:
	}
}

func TestServeReturnsWhenTheClientHangsUpAfterSwitching(t *testing.T) {
	r, _ := repeatRouter(nil, nil)
	p := serve(t, r)
	p.send(request(1, initV2))
	p.receive()
	p.send(request(2, initV1))
	p.receive()
	p.hangUp()
}

// ACP v2 allows no null request id; v1 does.
func TestInitializeWithNullID(t *testing.T) {
	r, _ := repeatRouter(nil, nil)
	p := serve(t, r)
	p.send(`{"jsonrpc":"2.0","id":null,` + initV2)
	if msg := p.receive(); string(msg["id"]) != "null" || !strings.Contains(string(msg["error"]), "-32600") {
		t.Fatalf("v2 initialize with a null id: %s %s", msg["id"], msg["error"])
	}

	p = serve(t, r)
	p.send(`{"jsonrpc":"2.0","id":null,` + initV1)
	expectVersion(t, p.receiveAny(), "null", 1)
}
