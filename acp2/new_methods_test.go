package acp2_test

import (
	"context"
	"testing"
	"time"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/acp2/acp2test"
	"github.com/ironpark/acp-go/schema/optional"
	schema "github.com/ironpark/acp-go/schema/v2"
)

// extrasAgent serves the methods added in schema v2.0.0-alpha.13 on top of
// the helper agent; tool_call/cancel and terminal/cancel come from the
// embedded SessionManager.
type extrasAgent struct {
	helperAgent
	archived chan acp2.SessionID
	initial  chan []acp2.InitialSessionConfigOption // of each session/new
}

func (a *extrasAgent) GetSessionOptions(ctx context.Context, params *acp2.SessionOptionsRequest) (*acp2.SessionOptionsResponse, error) {
	if params.SessionID != nil {
		if _, err := a.Lookup(ctx, *params.SessionID); err != nil {
			return nil, err
		}
	}
	return &acp2.SessionOptionsResponse{AvailableCommands: commandSession{}.AvailableCommands()}, nil
}

func (a *extrasAgent) SetSessionTitle(_ context.Context, params *acp2.SetSessionTitleRequest) (*acp2.SetSessionTitleResponse, error) {
	return &acp2.SetSessionTitleResponse{Title: "[" + params.Title + "]"}, nil
}

func (a *extrasAgent) ArchiveSession(_ context.Context, params *acp2.ArchiveSessionRequest) (*acp2.ArchiveSessionResponse, error) {
	a.archived <- params.SessionID
	return &acp2.ArchiveSessionResponse{}, nil
}

func (a *extrasAgent) UnarchiveSession(context.Context, *acp2.UnarchiveSessionRequest) (*acp2.UnarchiveSessionResponse, error) {
	return &acp2.UnarchiveSessionResponse{}, nil
}

func (a *extrasAgent) GetSessionStatus(ctx context.Context, params *acp2.SessionStatusRequest) (*acp2.SessionStatusResponse, error) {
	if _, err := a.Lookup(ctx, params.SessionID); err != nil {
		return nil, err
	}
	return &acp2.SessionStatusResponse{Status: acp2.SessionStatusOpen}, nil
}

func (a *extrasAgent) GetAuthStatus(context.Context, *acp2.AuthStatusRequest) (*acp2.AuthStatusResponse, error) {
	return &acp2.AuthStatusResponse{State: acp2.AuthStateAuthenticated, Accounts: []acp2.AuthAccount{{Label: "API key"}}}, nil
}

// authStatusClient records auth/status_update notifications.
type authStatusClient struct {
	acp2test.Client
	updates chan acp2.AuthState
}

func (c *authStatusClient) AuthStatusUpdate(_ context.Context, params *acp2.AuthStatusUpdateNotification) error {
	c.updates <- params.State
	return nil
}

func connectExtras(t *testing.T, client acp2.Client) (*extrasAgent, *acp2.ClientSideConnection, *acp2.AgentSideConnection) {
	t.Helper()
	agent := &extrasAgent{archived: make(chan acp2.SessionID, 1), initial: make(chan []acp2.InitialSessionConfigOption, 8)}
	agent.SessionManager = acp2.NewSessionManager(acp2.NewMemoryStore[commandSession](),
		func(_ context.Context, params *acp2.NewSessionRequest) (acp2.SessionID, commandSession, error) {
			agent.initial <- params.ConfigOptions
			return acp2.GenerateSessionID(), commandSession{}, nil
		})
	var agentConn *acp2.AgentSideConnection
	conn := acp2test.Connect(t, func(c *acp2.AgentSideConnection) acp2.Agent {
		agentConn, agent.client = c, c
		return agent
	}, client)
	return agent, conn, agentConn
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestToolCallCancelThroughSessionManager(t *testing.T) {
	ctx := testContext(t)
	client := &acp2test.Client{}
	agent, conn, agentConn := connectExtras(t, client)
	session, err := conn.StartSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}

	// The agent runs a cancellable tool call until the client cancels it.
	stream := acp2.NewSessionStream(agentConn, session.ID)
	callCtx, done := agent.TrackToolCall(ctx, session.ID, "call_1")
	if err := stream.StartToolCall(callCtx, "call_1", "Run", acp2.ToolKindExecute, acp2.WithCancellable(true)); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		defer done()
		<-callCtx.Done()
		if !acp.WorkCancelled(callCtx) {
			finished <- context.Cause(callCtx)
			return
		}
		finished <- stream.UpdateToolCallStatus(context.WithoutCancel(callCtx), "call_1", acp2.ToolCallStatusCancelled)
	}()

	update, err := client.WaitFor(ctx, func(n *acp2.UpdateSessionNotification) bool { return n.Update.Tag() == "tool_call_update" })
	if err != nil {
		t.Fatal(err)
	}
	call, _ := update.Update.As[acp2.SessionUpdateToolCallUpdate]()
	if got, ok := call.Capabilities.Get(); !ok || got.Cancel == nil {
		t.Errorf("tool call capabilities = %+v, want cancel", call.Capabilities)
	}

	if err := session.CancelToolCall(ctx, "call_1"); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatalf("tool call did not end cancelled: %v", err)
	}
	if _, err := client.WaitFor(ctx, func(n *acp2.UpdateSessionNotification) bool {
		u, ok := n.Update.As[acp2.SessionUpdateToolCallUpdate]()
		status, _ := u.Status.Get()
		return ok && status == acp2.ToolCallStatusCancelled
	}); err != nil {
		t.Fatal(err)
	}

	// Once final, or never tracked, the protocol answers invalid params.
	if err := session.CancelToolCall(ctx, "call_1"); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("cancel after the end: got %v, want invalid params", err)
	}
	if err := session.CancelTerminal(ctx, "term_1"); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("cancel of an untracked terminal: got %v, want invalid params", err)
	}
}

func TestClientSessionExtras(t *testing.T) {
	ctx := testContext(t)
	agent, conn, _ := connectExtras(t, &acp2test.Client{})

	caps := acp2.CapabilitiesOf(agent)
	if caps.GetSession().GetTitle() == nil || caps.GetSession().GetArchive() == nil ||
		caps.GetSession().GetStatus() == nil || caps.GetAuth().GetStatus() == nil {
		t.Errorf("capabilities = %+v, want session.title, .archive, .status and auth.status", caps)
	}

	session, err := conn.StartSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if title, err := session.SetTitle(ctx, "plan"); err != nil || title != "[plan]" {
		t.Errorf("SetTitle = %q, %v", title, err)
	}
	if status, err := session.Status(ctx); err != nil || status.Status != acp2.SessionStatusOpen {
		t.Errorf("Status = %+v, %v", status, err)
	}

	if err := session.Archive(ctx); err != nil {
		t.Fatal(err)
	}
	if id := <-agent.archived; id != session.ID {
		t.Errorf("archived %q, want %q", id, session.ID)
	}
	// Archiving closes the session, so the handle stops queueing updates.
	if _, err := session.NextUpdate(ctx); err == nil {
		t.Error("NextUpdate after Archive returned an update")
	}
	if err := session.Unarchive(ctx); err != nil {
		t.Fatal(err)
	}

	// An unknown session carries its id as error data.
	_, err = conn.Session("session_missing").Status(ctx)
	if id, ok := acp.SessionNotFoundID(err); !ok || id != "session_missing" {
		t.Errorf("unknown session: got %v (id %q, %v)", err, id, ok)
	}
}

func TestAuthStatusIsRecorded(t *testing.T) {
	ctx := testContext(t)

	// A client without AuthStatusListener still has the status recorded.
	_, conn, agentConn := connectExtras(t, &acp2test.Client{})
	if conn.AuthStatus() != nil {
		t.Fatal("auth status known before any report")
	}
	if _, err := conn.GetAuthStatus(ctx, &acp2.AuthStatusRequest{}); err != nil {
		t.Fatal(err)
	}
	if got := conn.AuthStatus(); got == nil || got.State != acp2.AuthStateAuthenticated || len(got.Accounts) != 1 {
		t.Errorf("after auth/status: %+v", got)
	}
	if err := agentConn.AuthStatusUpdate(ctx, &acp2.AuthStatusUpdateNotification{State: acp2.AuthStateUnauthenticated}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, ctx, func() bool {
		got := conn.AuthStatus()
		return got != nil && got.State == acp2.AuthStateUnauthenticated
	})

	// A listener also receives the notification.
	client := &authStatusClient{updates: make(chan acp2.AuthState, 1)}
	_, _, agentConn = connectExtras(t, client)
	if err := agentConn.AuthStatusUpdate(ctx, &acp2.AuthStatusUpdateNotification{State: acp2.AuthStateNotRequired}); err != nil {
		t.Fatal(err)
	}
	select {
	case state := <-client.updates:
		if state != acp2.AuthStateNotRequired {
			t.Errorf("auth/status_update state = %q", state)
		}
	case <-ctx.Done():
		t.Fatal("auth/status_update not delivered")
	}
}

func TestInitializeBelowV2IsUnsupported(t *testing.T) {
	ctx := testContext(t)
	_, conn, _ := connectExtras(t, &acp2test.Client{})
	_, err := conn.Initialize(ctx, &acp2.InitializeRequest{ProtocolVersion: 1, Info: schema.Implementation{Name: "c", Version: "0"}})
	supported, ok := acp.SupportedProtocolVersions(err)
	if !ok || len(supported) != 1 || supported[0] != 2 {
		t.Fatalf("got %v (supported %v), want -32022 listing [2]", err, supported)
	}
}

// TestV1InitializeIsUnsupported checks that a v1-shaped initialize, which has
// no v2 info, gets -32022 rather than invalid params, so a v1 client learns it
// should look elsewhere.
func TestV1InitializeIsUnsupported(t *testing.T) {
	ctx := testContext(t)
	_, conn, _ := connectExtras(t, &acp2test.Client{})
	_, err := conn.ExtMethod(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientInfo":         map[string]any{"name": "c", "version": "0"},
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true}},
	})
	supported, ok := acp.SupportedProtocolVersions(err)
	if !ok || len(supported) != 1 || supported[0] != 2 {
		t.Fatalf("got %v (supported %v), want -32022 listing [2]", err, supported)
	}
}

// waitFor polls cond until it holds or ctx ends.
func waitFor(t *testing.T, ctx context.Context, cond func() bool) {
	t.Helper()
	for !cond() {
		select {
		case <-ctx.Done():
			t.Fatal("condition not met")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestSessionOptions(t *testing.T) {
	ctx := testContext(t)
	agent, conn, _ := connectExtras(t, &acp2test.Client{})
	if acp2.CapabilitiesOf(agent).GetSession().GetOptions() == nil {
		t.Error("session.options not advertised for a SessionOptionsReader")
	}

	// Asking creates no session.
	options, err := conn.GetSessionOptions(ctx, &acp2.SessionOptionsRequest{Cwd: "/tmp"})
	if err != nil || len(options.AvailableCommands) != 1 {
		t.Fatalf("session/options = %+v, %v", options, err)
	}
	if listed, err := conn.ListSessions(ctx, &acp2.ListSessionsRequest{}); err != nil || len(listed.Sessions) != 0 {
		t.Errorf("sessions after session/options = %+v, %v", listed, err)
	}
	missing := acp2.SessionID("session_missing")
	_, err = conn.GetSessionOptions(ctx, &acp2.SessionOptionsRequest{Cwd: "/tmp", SessionID: &missing})
	if id, ok := acp.SessionNotFoundID(err); !ok || id != string(missing) {
		t.Errorf("options of an unknown session: %v", err)
	}

	// The initial values of a session setup request reach the agent.
	if _, err := conn.NewSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp", ConfigOptions: []acp2.InitialSessionConfigOption{
		acp2.NewInitialSessionConfigOption(acp2.InitialSessionConfigOptionBoolean{ConfigID: "verbose", Value: true}),
		acp2.NewInitialSessionConfigOption(acp2.InitialSessionConfigOptionID{ConfigID: "model", Value: "fast"}),
	}}); err != nil {
		t.Fatal(err)
	}
	initial := <-agent.initial
	if len(initial) != 2 {
		t.Fatalf("initial config options = %+v", initial)
	}
	if verbose, ok := initial[0].As[acp2.InitialSessionConfigOptionBoolean](); !ok || verbose.ConfigID != "verbose" || !verbose.Value {
		t.Errorf("first initial option = %+v", initial[0])
	}
	if model, ok := initial[1].As[acp2.InitialSessionConfigOptionID](); !ok || model.Value != "fast" {
		t.Errorf("second initial option = %+v", initial[1])
	}
}

func TestToolSession(t *testing.T) {
	content := acp2.ToolSession("session_sub")
	if ref, ok := content.As[acp2.ToolCallContentSession](); !ok || ref.SessionID != "session_sub" || content.Tag() != "session" {
		t.Errorf("ToolSession = %+v (tag %q)", content, content.Tag())
	}
}

// A resume that asks for a replay ends it with replay_complete, though the
// manager keeps no history to replay; one that does not ask sends none.
func TestResumeMarksTheReplayComplete(t *testing.T) {
	ctx := testContext(t)
	client := &acp2test.Client{}
	_, conn, _ := connectExtras(t, client)
	created, err := conn.NewSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	replays := func() (n int) {
		for _, update := range client.Updates() {
			if update.Update.Tag() == "replay_complete" && update.SessionID == created.SessionID {
				n++
			}
		}
		return n
	}

	if _, err := conn.ResumeSession(ctx, &acp2.ResumeSessionRequest{SessionID: created.SessionID, Cwd: "/tmp"}); err != nil {
		t.Fatal(err)
	}
	if n := replays(); n != 0 {
		t.Fatalf("%d replay_complete for a resume without replayFrom", n)
	}
	if _, err := conn.ResumeSession(ctx, &acp2.ResumeSessionRequest{
		SessionID: created.SessionID, Cwd: "/tmp", ReplayFrom: schema.NewReplayFrom(schema.ReplayFromStart{}),
	}); err != nil {
		t.Fatal(err)
	}
	// Updates are handled ahead of the response, so it has arrived by now.
	if n := replays(); n != 1 {
		t.Fatalf("%d replay_complete for a resume with replayFrom, want exactly 1", n)
	}
}

func TestSendPromptSuggestions(t *testing.T) {
	ctx := testContext(t)
	client := &acp2test.Client{}
	_, conn, agentConn := connectExtras(t, client)
	created, err := conn.NewSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	stream := acp2.NewSessionStream(agentConn, created.SessionID)
	if err := stream.SendPromptSuggestions(ctx, acp2.TextSuggestion("Run the tests")); err != nil {
		t.Fatal(err)
	}
	if err := stream.SendPromptSuggestions(ctx); err != nil { // clears them
		t.Fatal(err)
	}
	var lists [][]acp2.PromptSuggestion
	waitFor(t, ctx, func() bool {
		lists = lists[:0]
		for _, n := range client.Updates() {
			if s, ok := n.Update.As[acp2.SessionUpdatePromptSuggestionsUpdate](); ok {
				lists = append(lists, s.Suggestions)
			}
		}
		return len(lists) == 2
	})
	if len(lists[0]) != 1 || acp2.JoinTexts(lists[0][0].Prompt) != "Run the tests" || len(lists[1]) != 0 {
		t.Errorf("suggestion lists = %+v", lists)
	}
}

// minimalAgent implements only the required acp2.Agent methods (no ToolCallCanceller
// or TerminalCanceller).
type minimalAgent struct{}

func (minimalAgent) Initialize(context.Context, *acp2.InitializeRequest) (*acp2.InitializeResponse, error) {
	return &acp2.InitializeResponse{ProtocolVersion: acp2.ProtocolVersion, Info: acp2.Implementation{Name: "minimal", Version: "0"}}, nil
}
func (minimalAgent) NewSession(context.Context, *acp2.NewSessionRequest) (*acp2.NewSessionResponse, error) {
	return &acp2.NewSessionResponse{SessionID: "s1"}, nil
}
func (minimalAgent) ListSessions(context.Context, *acp2.ListSessionsRequest) (*acp2.ListSessionsResponse, error) {
	return &acp2.ListSessionsResponse{}, nil
}
func (minimalAgent) ResumeSession(context.Context, *acp2.ResumeSessionRequest) (*acp2.ResumeSessionResponse, error) {
	return &acp2.ResumeSessionResponse{}, nil
}
func (minimalAgent) CloseSession(context.Context, *acp2.CloseSessionRequest) (*acp2.CloseSessionResponse, error) {
	return &acp2.CloseSessionResponse{}, nil
}
func (minimalAgent) Prompt(context.Context, *acp2.PromptRequest) (*acp2.PromptResponse, error) {
	return &acp2.PromptResponse{MessageID: "m1"}, nil
}
func (minimalAgent) CancelSession(context.Context, *acp2.CancelSessionNotification) error { return nil }

func TestCancelWithoutHandlerAnswersMethodNotFound(t *testing.T) {
	ctx := testContext(t)
	conn := acp2test.Connect(t, func(*acp2.AgentSideConnection) acp2.Agent { return minimalAgent{} }, &acp2test.Client{})

	if _, err := conn.CancelToolCall(ctx, &acp2.CancelToolCallRequest{SessionID: "s1", ToolCallID: "c1"}); !acp.IsCode(err, acp.ErrorCodeMethodNotFound) {
		t.Errorf("tool_call/cancel without handler: got %v, want -32601", err)
	}
	if _, err := conn.CancelTerminal(ctx, &acp2.CancelTerminalRequest{SessionID: "s1", TerminalID: "t1"}); !acp.IsCode(err, acp.ErrorCodeMethodNotFound) {
		t.Errorf("terminal/cancel without handler: got %v, want -32601", err)
	}
}

func TestCancelWorkOnUnknownSessionAnswersSessionNotFound(t *testing.T) {
	ctx := testContext(t)
	_, conn, _ := connectExtras(t, &acp2test.Client{})

	_, err := conn.CancelToolCall(ctx, &acp2.CancelToolCallRequest{SessionID: "session_missing", ToolCallID: "call_1"})
	if id, ok := acp.SessionNotFoundID(err); !ok || id != "session_missing" {
		t.Errorf("tool_call/cancel on unknown session: got %v (id %q, %v), want -32002 with data.sessionId", err, id, ok)
	}
	_, err = conn.CancelTerminal(ctx, &acp2.CancelTerminalRequest{SessionID: "session_missing", TerminalID: "term_1"})
	if id, ok := acp.SessionNotFoundID(err); !ok || id != "session_missing" {
		t.Errorf("terminal/cancel on unknown session: got %v (id %q, %v), want -32002 with data.sessionId", err, id, ok)
	}
}

func TestResumeRejectsUnsupportedReplayFromWithoutReplayComplete(t *testing.T) {
	ctx := testContext(t)
	client := &acp2test.Client{}
	_, conn, _ := connectExtras(t, client)
	created, err := conn.NewSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.ResumeSession(ctx, &acp2.ResumeSessionRequest{
		SessionID:  created.SessionID,
		Cwd:        "/tmp",
		ReplayFrom: schema.NewReplayFrom(schema.ReplayFromCustom{Type: "_unsupported"}),
	})
	if !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Fatalf("resume with unsupported replayFrom: got %v, want -32602", err)
	}
	for _, update := range client.Updates() {
		if update.Update.Tag() == "replay_complete" {
			t.Fatalf("unexpected replay_complete after rejected replayFrom")
		}
	}
}

func TestSendCursor(t *testing.T) {
	ctx := testContext(t)
	client := &acp2test.Client{}
	_, conn, agentConn := connectExtras(t, client)
	created, err := conn.NewSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	id := acp2.GenerateCursorID()
	stream := acp2.NewSessionStream(agentConn, created.SessionID)
	anchor := acp2.NewCursorAnchor(acp2.CursorAnchorUserMessage{
		MessageID: "msg_1",
		Position:  acp2.CursorAnchorPositionBefore,
	})
	if err := stream.SendCursor(ctx, id, anchor, optional.Of(acp2.CursorCapabilities{
		Fork: &acp2.CursorForkCapabilities{},
	})); err != nil {
		t.Fatal(err)
	}
	if err := stream.SendCursor(ctx, id, acp2.CursorAnchor{}, optional.Null[acp2.CursorCapabilities]()); err != nil {
		t.Fatal(err)
	}

	var updates []acp2.SessionUpdateCursorUpdate
	waitFor(t, ctx, func() bool {
		updates = updates[:0]
		for _, n := range client.Updates() {
			if u, ok := n.Update.As[acp2.SessionUpdateCursorUpdate](); ok {
				updates = append(updates, u)
			}
		}
		return len(updates) == 2
	})
	if updates[0].CursorID != id || updates[0].Anchor.Tag() != "user_message" {
		t.Errorf("first cursor_update = %+v", updates[0])
	}
	if caps, ok := updates[0].Capabilities.Get(); !ok || caps.Fork == nil {
		t.Errorf("first capabilities = %+v, want fork", updates[0].Capabilities)
	}
	if !updates[1].Anchor.IsZero() || !updates[1].Capabilities.IsNull() {
		t.Errorf("second cursor_update = %+v, want zero anchor and null capabilities", updates[1])
	}
}

type keyedPromptAgent struct {
	minimalAgent
	keys chan acp2.IdempotencyKey
}

func (a *keyedPromptAgent) Prompt(_ context.Context, params *acp2.PromptRequest) (*acp2.PromptResponse, error) {
	a.keys <- params.GetIdempotencyKey()
	return &acp2.PromptResponse{MessageID: "m1"}, nil
}

func TestPromptWithKey(t *testing.T) {
	ctx := testContext(t)
	agent := &keyedPromptAgent{keys: make(chan acp2.IdempotencyKey, 2)}
	conn := acp2test.Connect(t, func(*acp2.AgentSideConnection) acp2.Agent { return agent }, &acp2test.Client{})
	session, err := conn.StartSession(ctx, &acp2.NewSessionRequest{Cwd: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	id, err := session.PromptWithKey(ctx, "req-1", acp2.TextBlock("hello"))
	if err != nil || id != "m1" {
		t.Fatalf("PromptWithKey = %q, %v", id, err)
	}
	if got := <-agent.keys; got != "req-1" {
		t.Errorf("idempotencyKey = %q, want req-1", got)
	}
	// An empty idempotency key is rejected by schema validation with -32602.
	if _, err := session.PromptWithKey(ctx, "", acp2.TextBlock("hello")); !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
		t.Errorf("empty idempotencyKey: got %v, want -32602", err)
	}
}
