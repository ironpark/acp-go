package acpmcp_test

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"strings"
	"testing"
	"time"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/acpmcp"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type echoInput struct {
	Message string `json:"message"`
}

type echoOutput struct {
	Reply string `json:"reply"`
}

// newServer is an MCP server with an echo tool that reports progress, and a
// wait tool that runs until it is cancelled, reporting that on cancelled.
func newServer(cancelled chan<- struct{}) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "tools", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "Echoes the message"},
		func(ctx context.Context, req *mcp.CallToolRequest, in echoInput) (*mcp.CallToolResult, echoOutput, error) {
			if token := req.Params.GetProgressToken(); token != nil {
				_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: 1, Total: 1})
			}
			return nil, echoOutput{Reply: "echo: " + in.Message}, nil
		})
	mcp.AddTool(server, &mcp.Tool{Name: "wait", Description: "Waits to be cancelled"},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, struct{}, error) {
			<-ctx.Done()
			cancelled <- struct{}{}
			return nil, struct{}{}, ctx.Err()
		})
	return server
}

// newClient is an MCP client reporting progress and tool list changes.
func newClient(progress chan<- float64, changed chan<- struct{}) *mcp.Client {
	return mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1.0.0"}, &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			progress <- req.Params.Progress
		},
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			select {
			case changed <- struct{}{}:
			default:
			}
		},
	})
}

// side is one ACP version's way to reach a server the client provides: the
// MCP session the agent opens to it, and a raw mcp/message request.
type side struct {
	connect        func(ctx context.Context, server *mcp.Server, client *mcp.Client) (*mcp.ClientSession, error)
	connectUnknown func(ctx context.Context, client *mcp.Client) error
	// message sends tools/call for name to server under requestID and
	// returns the raw response.
	message func(ctx context.Context, server *mcp.Server, requestID, name string) (jsontext.Value, error)
	// orphanToolCall sends a raw request with a toolCallId and no sessionId.
	orphanToolCall func(ctx context.Context, server *mcp.Server) error
	// guard registers server so that its whoami tool needs a session, which
	// must be "s", and tools named "broken" fail the check itself.
	guard func(server *mcp.Server)
}

// admitWhoami is the admission check guard registers.
func admitWhoami(_ context.Context, r *acpmcp.Request) error {
	switch r.ToolName {
	case "broken":
		return errors.New("lookup failed")
	case "whoami":
		id, err := r.RequireSession()
		if err != nil {
			return err
		}
		if id != "s" {
			return r.RejectSession("")
		}
	}
	return nil
}

// exercise runs MCP over ACP: requests, an MCP error, progress, a
// subscription's notification, cancellation and the binding's own errors.
func exercise(t *testing.T, s side) {
	ctx := t.Context()
	cancelled := make(chan struct{}, 1)
	server := newServer(cancelled)
	progress := make(chan float64, 1)
	changed := make(chan struct{}, 1)
	session, err := s.connect(ctx, server, newClient(progress, changed))
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer session.Close()
	if v := session.InitializeResult().ProtocolVersion; v != "2026-07-28" {
		t.Errorf("negotiated MCP %s, want 2026-07-28", v)
	}

	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 2 {
		t.Fatalf("ListTools: %+v %v", tools, err)
	}
	params := &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"message": "hi"}}
	params.SetProgressToken("p1")
	result, err := session.CallTool(ctx, params)
	if err != nil || result.IsError {
		t.Fatalf("CallTool: %+v %v", result, err)
	}
	if got := result.StructuredContent.(map[string]any)["reply"]; got != "echo: hi" {
		t.Errorf("CallTool = %v, want %q", got, "echo: hi")
	}
	select {
	case p := <-progress:
		if p != 1 {
			t.Errorf("progress = %v", p)
		}
	case <-time.After(2 * time.Second):
		t.Error("the progress notification never reached the agent")
	}

	// An MCP error keeps its code through ACP.
	_, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "missing"})
	if wire, ok := errors.AsType[*jsonrpc.Error](err); !ok || wire.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("calling an unknown tool: %v, want an MCP invalid params error", err)
	}

	// The session's subscription carries the server's list change.
	server.AddTool(&mcp.Tool{Name: "late", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Error("no tools/list_changed notification reached the agent")
	}

	// Cancelling a call cancels the tool behind it.
	callCtx, cancel := context.WithCancel(ctx)
	called := make(chan error, 1)
	go func() {
		_, err := session.CallTool(callCtx, &mcp.CallToolParams{Name: "wait", Arguments: map[string]any{}})
		called <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelling the call did not cancel the tool")
	}
	if err := <-called; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled call: %v", err)
	}

	// An MCP error is the response's error outcome, not an ACP error.
	raw, err := s.message(ctx, server, "raw-1", "missing")
	if err != nil {
		t.Fatalf("mcp/message: %v", err)
	}
	var outcome struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := jsonv2.Unmarshal(raw, &outcome); err != nil || outcome.Error == nil || outcome.Error.Code != jsonrpc.CodeInvalidParams {
		t.Errorf("mcp/message for an unknown tool = %s", raw)
	}

	// The binding rejects a request id that is already active.
	go func() { _, _ = s.message(ctx, server, "busy", "wait") }()
	time.Sleep(50 * time.Millisecond)
	if _, err := s.message(ctx, server, "busy", "echo"); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("duplicate active request id: %v, want invalid params", err)
	}

	// A request names the session and tool call it was sent for, and the
	// server's handler reads them; a request without them names none.
	seen := make(chan acpmcp.Attribution, 1)
	server.AddTool(&mcp.Tool{Name: "whoami", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			a, ok := acpmcp.AttributionFrom(ctx)
			if !ok {
				a = acpmcp.Attribution{SessionID: "none"}
			}
			seen <- a
			return &mcp.CallToolResult{}, nil
		})
	whoami := &mcp.CallToolParams{Name: "whoami", Arguments: map[string]any{}}
	want := acpmcp.Attribution{SessionID: "s", ToolCallID: "call-1"}
	if _, err := session.CallTool(acpmcp.WithAttribution(ctx, want), whoami); err != nil {
		t.Fatalf("attributed CallTool: %v", err)
	}
	if got := <-seen; got != want {
		t.Errorf("attribution = %+v, want %+v", got, want)
	}
	if _, err := session.CallTool(ctx, whoami); err != nil {
		t.Fatalf("unattributed CallTool: %v", err)
	}
	if got := <-seen; got.SessionID != "none" {
		t.Errorf("attribution of a request without one = %+v", got)
	}
	// A tool call is only named together with its session, on both sides.
	if _, err := session.CallTool(acpmcp.WithAttribution(ctx, acpmcp.Attribution{ToolCallID: "call-1"}), whoami); err == nil {
		t.Error("a request naming a tool call without a session was sent")
	}
	if err := s.orphanToolCall(ctx, server); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("mcp/message with toolCallId and no sessionId: %v, want invalid params", err)
	}

	// An admission check decides before the server sees a request: a tool
	// that needs a session is refused without one, or with one the check
	// does not know, while the other requests are served.
	guarded := newServer(cancelled)
	guarded.AddTool(&mcp.Tool{Name: "whoami", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			a, _ := acpmcp.AttributionFrom(ctx)
			seen <- a
			return &mcp.CallToolResult{}, nil
		})
	s.guard(guarded)
	checked, err := s.connect(ctx, guarded, newClient(progress, changed))
	if err != nil {
		t.Fatalf("Connect to a guarded server: %v", err)
	}
	defer checked.Close()
	if _, err := checked.CallTool(acpmcp.WithAttribution(ctx, want), whoami); err != nil {
		t.Errorf("admitted CallTool: %v", err)
	} else if got := <-seen; got != want {
		t.Errorf("attribution of an admitted request = %+v, want %+v", got, want)
	}
	for name, callCtx := range map[string]context.Context{
		"no session":      ctx,
		"unknown session": acpmcp.WithAttribution(ctx, acpmcp.Attribution{SessionID: "other"}),
	} {
		_, err := checked.CallTool(callCtx, whoami)
		if wire, ok := errors.AsType[*jsonrpc.Error](err); !ok || wire.Code != int64(acp.ErrorCodeInvalidParams) {
			t.Errorf("%s: %v, want the outer invalid params error", name, err)
		}
		select {
		case got := <-seen:
			t.Errorf("%s: the tool ran for %+v", name, got)
		default:
		}
	}
	_, err = checked.CallTool(ctx, &mcp.CallToolParams{Name: "broken", Arguments: map[string]any{}})
	if wire, ok := errors.AsType[*jsonrpc.Error](err); !ok || wire.Code != int64(acp.ErrorCodeInternalError) {
		t.Errorf("failed admission check: %v, want backend failed", err)
	}

	// A server nobody registered is unavailable.
	if err := s.connectUnknown(ctx, newClient(progress, changed)); err == nil {
		t.Error("connecting to an unknown server succeeded")
	} else if wire, ok := errors.AsType[*jsonrpc.Error](err); !ok || wire.Code != int64(acp.ErrorCodeResourceNotFound) {
		t.Errorf("connecting to an unknown server: %v, want server unavailable", err)
	}
}

type v1Agent struct {
	*acpmcp.DialerV1
}

func (v1Agent) Initialize(context.Context, *acp1.InitializeRequest) (*acp1.InitializeResponse, error) {
	return &acp1.InitializeResponse{ProtocolVersion: acp1.ProtocolVersion}, nil
}
func (v1Agent) NewSession(context.Context, *acp1.NewSessionRequest) (*acp1.NewSessionResponse, error) {
	return &acp1.NewSessionResponse{SessionID: "s"}, nil
}
func (v1Agent) Prompt(context.Context, *acp1.PromptRequest) (*acp1.PromptResponse, error) {
	return &acp1.PromptResponse{StopReason: acp1.StopReasonEndTurn}, nil
}
func (v1Agent) CancelSession(context.Context, *acp1.CancelNotification) error { return nil }

type v1Client struct {
	acp1.UnimplementedClient
	*acpmcp.HostV1
}

func TestMCPOverACPv1(t *testing.T) {
	var agent *v1Agent
	var agentConn *acp1.AgentSideConnection
	var client *v1Client
	acp1.Pipe(t.Context(),
		func(c *acp1.AgentSideConnection) acp1.Agent {
			agentConn, agent = c, &v1Agent{acpmcp.NewDialerV1(c)}
			return agent
		},
		func(c *acp1.ClientSideConnection) acp1.Client {
			client = &v1Client{HostV1: acpmcp.NewHostV1(c)}
			return client
		})

	if !acp1.CapabilitiesOf(agent).GetMCPCapabilities().GetACP() {
		t.Error("an agent embedding DialerV1 does not advertise mcpCapabilities.acp")
	}
	ids := map[*mcp.Server]acp1.MCPServerACPID{}
	guarded := map[*mcp.Server]bool{}
	entry := func(server *mcp.Server) acp1.MCPServerACP {
		e, ok := client.Add("tools", server, admitFor(guarded[server])...).As[acp1.MCPServerACP]() // listed in session/new
		if !ok {
			t.Fatal("Add did not return an acp-transport server")
		}
		ids[server] = e.ServerID
		return e
	}
	exercise(t, side{
		guard: func(server *mcp.Server) { guarded[server] = true },
		connect: func(ctx context.Context, server *mcp.Server, mcpClient *mcp.Client) (*mcp.ClientSession, error) {
			return agent.Connect(ctx, entry(server), mcpClient, nil)
		},
		connectUnknown: func(ctx context.Context, mcpClient *mcp.Client) error {
			_, err := agent.Connect(ctx, acp1.MCPServerACP{Name: "x", ServerID: "unknown"}, mcpClient, nil)
			return err
		},
		message: func(ctx context.Context, server *mcp.Server, requestID, name string) (jsontext.Value, error) {
			response, err := agentConn.MessageMCP(ctx, &acp1.MessageMCPRequest{
				ServerID: ids[server], RequestID: acp1.MCPRequestID(requestID), Method: "tools/call",
				Params: toolCall(name),
			})
			if err != nil {
				return nil, err
			}
			return response.RawJSON(), nil
		},
		orphanToolCall: func(ctx context.Context, server *mcp.Server) error {
			_, err := agentConn.MessageMCP(ctx, &acp1.MessageMCPRequest{
				ServerID: ids[server], RequestID: "orphan", Method: "tools/call",
				Params: toolCall("whoami"), ToolCallID: new(acp1.ToolCallID("call-1")),
			})
			return err
		},
	})
}

type v2Agent struct {
	*acpmcp.DialerV2
}

func (v2Agent) Initialize(context.Context, *acp2.InitializeRequest) (*acp2.InitializeResponse, error) {
	return &acp2.InitializeResponse{ProtocolVersion: acp2.ProtocolVersion}, nil
}
func (v2Agent) NewSession(context.Context, *acp2.NewSessionRequest) (*acp2.NewSessionResponse, error) {
	return &acp2.NewSessionResponse{SessionID: "s"}, nil
}
func (v2Agent) Prompt(context.Context, *acp2.PromptRequest) (*acp2.PromptResponse, error) {
	return &acp2.PromptResponse{MessageID: "m"}, nil
}
func (v2Agent) CancelSession(context.Context, *acp2.CancelSessionNotification) error { return nil }
func (v2Agent) ListSessions(context.Context, *acp2.ListSessionsRequest) (*acp2.ListSessionsResponse, error) {
	return &acp2.ListSessionsResponse{}, nil
}
func (v2Agent) ResumeSession(context.Context, *acp2.ResumeSessionRequest) (*acp2.ResumeSessionResponse, error) {
	return &acp2.ResumeSessionResponse{}, nil
}
func (v2Agent) CloseSession(context.Context, *acp2.CloseSessionRequest) (*acp2.CloseSessionResponse, error) {
	return &acp2.CloseSessionResponse{}, nil
}

type v2Client struct {
	acp2.UnimplementedClient
	*acpmcp.HostV2
}

func TestMCPOverACPv2(t *testing.T) {
	var agent *v2Agent
	var agentConn *acp2.AgentSideConnection
	var client *v2Client
	acp2.Pipe(t.Context(),
		func(c *acp2.AgentSideConnection) acp2.Agent {
			agentConn, agent = c, &v2Agent{acpmcp.NewDialerV2(c)}
			return agent
		},
		func(c *acp2.ClientSideConnection) acp2.Client {
			client = &v2Client{HostV2: acpmcp.NewHostV2(c)}
			return client
		})

	if acp2.CapabilitiesOf(agent).GetSession().GetMCP().GetACP() == nil {
		t.Error("an agent embedding DialerV2 does not advertise session.mcp.acp")
	}
	ids := map[*mcp.Server]acp2.MCPServerACPID{}
	guarded := map[*mcp.Server]bool{}
	entry := func(server *mcp.Server) acp2.MCPServerACP {
		e, _ := client.Add("tools", server, admitFor(guarded[server])...).As[acp2.MCPServerACP]()
		ids[server] = e.ServerID
		return e
	}
	exercise(t, side{
		guard: func(server *mcp.Server) { guarded[server] = true },
		connect: func(ctx context.Context, server *mcp.Server, mcpClient *mcp.Client) (*mcp.ClientSession, error) {
			return agent.Connect(ctx, entry(server), mcpClient, nil)
		},
		connectUnknown: func(ctx context.Context, mcpClient *mcp.Client) error {
			_, err := agent.Connect(ctx, acp2.MCPServerACP{Name: "x", ServerID: "unknown"}, mcpClient, nil)
			return err
		},
		message: func(ctx context.Context, server *mcp.Server, requestID, name string) (jsontext.Value, error) {
			response, err := agentConn.MessageMCP(ctx, &acp2.MessageMCPRequest{
				ServerID: ids[server], RequestID: acp2.MCPRequestID(requestID), Method: "tools/call",
				Params: toolCall(name),
			})
			if err != nil {
				return nil, err
			}
			return response.RawJSON(), nil
		},
		orphanToolCall: func(ctx context.Context, server *mcp.Server) error {
			_, err := agentConn.MessageMCP(ctx, &acp2.MessageMCPRequest{
				ServerID: ids[server], RequestID: "orphan", Method: "tools/call",
				Params: toolCall("whoami"), ToolCallID: new(acp2.ToolCallID("call-1")),
			})
			return err
		},
	})
}

// admitFor is the options of a server registered with or without the check.
func admitFor(guarded bool) []acpmcp.ServerOption {
	if !guarded {
		return nil
	}
	return []acpmcp.ServerOption{acpmcp.WithAdmit(admitWhoami)}
}

// toolCall is the params of a 2026-07-28 tools/call for name.
func toolCall(name string) map[string]jsontext.Value {
	return map[string]jsontext.Value{
		"name":      jsontext.Value(`"` + name + `"`),
		"arguments": jsontext.Value(`{}`),
		"_meta": jsontext.Value(`{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
			`"io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"}}`),
	}
}

// TestKeepAliveServer runs a tool on a server that pings its client while
// the tool works: the binding answers the pings, and the call completes.
func TestKeepAliveServer(t *testing.T) {
	var agent *v1Agent
	var client *v1Client
	acp1.Pipe(t.Context(),
		func(c *acp1.AgentSideConnection) acp1.Agent { agent = &v1Agent{acpmcp.NewDialerV1(c)}; return agent },
		func(c *acp1.ClientSideConnection) acp1.Client {
			client = &v1Client{HostV1: acpmcp.NewHostV1(c)}
			return client
		})

	server := mcp.NewServer(&mcp.Implementation{Name: "tools", Version: "1.0.0"}, &mcp.ServerOptions{KeepAlive: 20 * time.Millisecond})
	mcp.AddTool(server, &mcp.Tool{Name: "slow"},
		func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, struct{}, error) {
			time.Sleep(200 * time.Millisecond)
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "done"}}}, struct{}{}, nil
		})
	entry, _ := client.Add("tools", server).As[acp1.MCPServerACP]()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	session, err := agent.Connect(ctx, entry, newClient(make(chan float64, 1), make(chan struct{}, 1)), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "slow", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("CallTool: %+v %v", result, err)
	}
}

// TestMaxActiveRequests checks that a server over its limit refuses a request
// with -32004 until a running one ends.
func TestMaxActiveRequests(t *testing.T) {
	var agentConn *acp1.AgentSideConnection
	var client *v1Client
	acp1.Pipe(t.Context(),
		func(c *acp1.AgentSideConnection) acp1.Agent { agentConn = c; return &v1Agent{acpmcp.NewDialerV1(c)} },
		func(c *acp1.ClientSideConnection) acp1.Client {
			client = &v1Client{HostV1: acpmcp.NewHostV1(c)}
			return client
		})

	started, release := make(chan struct{}, 1), make(chan struct{})
	server := mcp.NewServer(&mcp.Implementation{Name: "tools", Version: "1.0.0"}, nil)
	server.AddTool(&mcp.Tool{Name: "hold", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			started <- struct{}{}
			<-release
			return &mcp.CallToolResult{}, nil
		})
	server.AddTool(&mcp.Tool{Name: "quick", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{}, nil
		})
	entry, _ := client.Add("tools", server, acpmcp.WithMaxActiveRequests(1)).As[acp1.MCPServerACP]()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	call := func(requestID, tool string) error {
		_, err := agentConn.MessageMCP(ctx, &acp1.MessageMCPRequest{
			ServerID: entry.ServerID, RequestID: acp1.MCPRequestID(requestID), Method: "tools/call",
			Params: toolCall(tool),
		})
		return err
	}

	held := make(chan error, 1)
	go func() { held <- call("a", "hold") }()
	<-started
	err := call("b", "quick")
	if !acp.IsCode(err, acp.ErrorCodeOverloaded) {
		t.Fatalf("request over the limit: %v, want -32004", err)
	}
	if reqErr, ok := errors.AsType[*acp.RequestError](err); !ok || !strings.Contains(string(mustJSON(t, reqErr.Data)), string(entry.ServerID)) {
		t.Errorf("error data = %+v, want the serverId", err)
	}
	close(release)
	if err := <-held; err != nil {
		t.Fatalf("held request: %v", err)
	}
	if err := call("c", "quick"); err != nil {
		t.Fatalf("request after the running one ended: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := jsonv2.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
