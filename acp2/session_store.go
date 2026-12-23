package acp2

import (
	"context"
	"fmt"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/internal/acpconn"
	schema "github.com/ironpark/acp-go/schema/v2"
)

// SessionStore is [acp.SessionStore] keyed by v2 session ids.
type SessionStore[T any] = acp.SessionStore[SessionID, T]

// MemoryStore is [acp.MemoryStore] keyed by v2 session ids.
type MemoryStore[T any] = acp.MemoryStore[SessionID, T]

// NewMemoryStore creates an empty in-memory store.
func NewMemoryStore[T any]() *MemoryStore[T] { return acp.NewMemoryStore[SessionID, T]() }

// FileStore is [acp.FileStore] keyed by v2 session ids.
type FileStore[T any] = acp.FileStore[SessionID, T]

// NewFileStore opens a store in dir and loads the sessions saved there.
func NewFileStore[T any](dir string) (*FileStore[T], error) {
	return acp.NewFileStore[SessionID, T](dir)
}

// GenerateSessionID returns a new id of the form "session_<UUIDv7>".
func GenerateSessionID() SessionID { return SessionID(acp.GenerateSessionID()) }

// GenerateMessageID returns a new id of the form "message_<UUIDv7>".
func GenerateMessageID() MessageID { return MessageID(acp.GenerateID("message")) }

// GenerateToolCallID returns a new id of the form "call_<UUIDv7>".
// Tool call ids must be unique within a session, across its turns.
func GenerateToolCallID() ToolCallID { return ToolCallID(acp.GenerateID("call")) }

// GenerateCursorID returns a new id of the form "cursor_<UUIDv7>".
// Cursor ids are opaque, unique within a session, and never reused for another
// position.
//
// Experimental: not part of the spec yet; it may change or be removed.
func GenerateCursorID() CursorID { return CursorID(acp.GenerateID("cursor")) }

// SessionInfoLister is [acp.SessionInfoLister] for v2 session descriptions:
// a store that implements it answers the [SessionManager]'s session/list
// pages itself.
type SessionInfoLister = acp.SessionInfoLister[SessionInfo]

// SessionFactory creates the state for a new session along with its id.
// Use [GenerateSessionID] unless the agent has its own id scheme.
type SessionFactory[T any] func(ctx context.Context, params *NewSessionRequest) (SessionID, T, error)

// SessionConfigOptionsReporter is implemented by session state that has
// config options. The [SessionManager] reports them in its session/new and
// session/resume responses; an agent's own ForkSession or ResumeSession
// reports them the same way.
type SessionConfigOptionsReporter interface {
	SessionConfigOptions() []SessionConfigOption
}

// SessionCommandsReporter is implemented by session state that offers slash
// commands. The [SessionManager] reports them as the initial commands of its
// session/new and session/resume responses; an agent's own ForkSession or
// ResumeSession reports them the same way. Send an available_commands_update
// whenever the commands change; it replaces the whole list.
type SessionCommandsReporter interface {
	AvailableCommands() []AvailableCommand
}

// SessionInfoReporter is implemented by session state that can describe
// itself in a session/list response. SessionInfo must set at least the
// session's working directory; the [SessionManager] sets the id.
type SessionInfoReporter interface {
	SessionInfo() SessionInfo
}

// SessionManager implements the session lifecycle methods on top of a
// [SessionStore], so an agent can embed it instead of writing them:
//
//	type myAgent struct {
//		*acp2.SessionManager[*mySession]
//	}
//
//	agent := &myAgent{SessionManager: acp2.NewSessionManager(
//		acp2.NewMemoryStore[*mySession](),
//		func(ctx context.Context, params *acp2.NewSessionRequest) (acp2.SessionID, *mySession, error) {
//			return acp2.GenerateSessionID(), &mySession{cwd: params.Cwd}, nil
//		},
//	)}
//
// Embedding it satisfies [Agent]'s session lifecycle methods — NewSession,
// ListSessions, ResumeSession, CloseSession and CancelSession, the session
// baseline v2 requires — plus [SessionDeleter]; override any of them by declaring the method
// on the agent itself. [CapabilitiesOf] advertises what the agent ends up
// implementing. CancelSession stops the context of the turn started with
// [SessionManager.JoinTurn]. Every v2 agent answers session/list, so the
// session state must implement [SessionInfoReporter], which describes it
// there. When the session state implements
// [SessionConfigOptionsReporter], the session/new and session/resume
// responses carry its config options, and when it implements
// [SessionCommandsReporter], its commands.
// [WithAutoSave] saves a session whenever its turn ends.
//
// It also satisfies [ToolCallCanceller] and [TerminalCanceller]:
// [SessionManager.TrackToolCall] and [SessionManager.TrackTerminal] give the
// work a context that tool_call/cancel or terminal/cancel cancels, and a
// request naming anything not tracked is refused with invalid params, as the
// protocol asks. Clients send these requests only for tool calls and
// terminals that advertise capabilities.cancel, so an agent that tracks
// nothing is unaffected.
//
// v2 has no session/load: session/resume replays the history the agent
// retains when the request's ReplayFrom asks for it. The manager retains no
// history, so its ResumeSession replays nothing and reports the empty replay
// complete; an agent that keeps history overrides it.
type SessionManager[T SessionInfoReporter] struct {
	store     SessionStore[T]
	factory   SessionFactory[T]
	turns     acp.TurnTracker[SessionID]
	toolCalls acp.WorkTracker[toolCallKey]
	terminals acp.WorkTracker[terminalKey]
	pageSize  int
	onSave    func(SessionID, error) // set by WithAutoSave
}

// defaultSessionListPageSize is how many sessions [SessionManager.ListSessions]
// returns per page before it hands back a next cursor.
const defaultSessionListPageSize = 100

// SessionManagerOption configures a [SessionManager].
type SessionManagerOption func(*sessionManagerOptions)

type sessionManagerOptions struct {
	pageSize int
	onSave   func(SessionID, error) // set by WithAutoSave
}

// WithSessionListPageSize sets how many sessions [SessionManager.ListSessions]
// returns per page before it hands back a next cursor, which it caps at this
// size. The default is [defaultSessionListPageSize]; zero or less returns
// every match in one page with no cursor.
func WithSessionListPageSize(size int) SessionManagerOption {
	return func(o *sessionManagerOptions) { o.pageSize = size }
}

// WithAutoSave has the manager save a session to its store with
// [SessionManager.Save] whenever a turn started on it ends, however the turn
// ended, so an agent that changes the session during its turns need not save
// it itself. A session deleted during its turn is not saved back. onError,
// which may be nil, receives the errors of saves that fail, which do not fail
// the turn. Changes made outside a turn, such as by
// session/set_config_option, are still saved by the agent.
func WithAutoSave(onError func(id SessionID, err error)) SessionManagerOption {
	if onError == nil {
		onError = func(SessionID, error) {}
	}
	return func(o *sessionManagerOptions) { o.onSave = onError }
}

// NewSessionManager pairs a store with the factory that fills it.
func NewSessionManager[T SessionInfoReporter](store SessionStore[T], factory SessionFactory[T], opts ...SessionManagerOption) *SessionManager[T] {
	o := sessionManagerOptions{pageSize: defaultSessionListPageSize}
	for _, opt := range opts {
		opt(&o)
	}
	return &SessionManager[T]{store: store, factory: factory, pageSize: o.pageSize, onSave: o.onSave}
}

// Store returns the underlying store, for state the RPC methods do not cover.
func (m *SessionManager[T]) Store() SessionStore[T] { return m.store }

// Lookup returns the state for a session id, or an error to return as is: the
// store's, or resource-not-found when there is no such session.
func (m *SessionManager[T]) Lookup(ctx context.Context, id SessionID) (T, error) {
	session, ok, err := m.store.Get(ctx, id)
	if err != nil {
		return session, err
	}
	if !ok {
		return session, acp.SessionNotFound(id)
	}
	return session, nil
}

// Save writes the session to the store. It detaches from ctx's cancellation,
// since a session is typically saved as its turn ends, cancelled or not.
func (m *SessionManager[T]) Save(ctx context.Context, id SessionID, session T) error {
	return m.store.Set(context.WithoutCancel(ctx), id, session)
}

// saveAfterTurn saves the session as its turn ends, for [WithAutoSave].
func (m *SessionManager[T]) saveAfterTurn(ctx context.Context, id SessionID) {
	ctx = context.WithoutCancel(ctx)
	session, ok, err := m.store.Get(ctx, id)
	if err == nil && ok {
		err = m.store.Set(ctx, id, session)
	}
	if err != nil {
		m.onSave(id, err)
	}
}

// StartTurn answers a prompt by starting the session's turn, or by joining
// the one in progress. A prompt that starts the turn reports running on
// stream, then runs work in a new goroutine with the turn's context and
// reports idle with the stop reason work returns, or [StopReasonCancelled]
// once [SessionManager.CancelSession] has cancelled the turn, before the turn
// ends. Work that returns an error ends the turn with [StopReasonError] and
// the error, since the prompt was accepted and its response cannot report a
// later failure; a panic in work ends it the same way, as an internal error,
// rather than taking the agent down. Both reports are sent even after a
// cancel, so the client's turn always ends. A prompt that arrives while the
// turn runs joins it: joined is true, work does not run, and the running work
// picks the new message up from the conversation. When work returns and a
// prompt joined since it started, it runs again, so it answers the prompts
// not answered yet and returns once none are left; see
// [SessionManager.SettleTurn]. An unknown session and a failed running report
// are returned as errors:
//
//	func (a *myAgent) Prompt(ctx context.Context, params *acp2.PromptRequest) (*acp2.PromptResponse, error) {
//		stream := acp2.NewSessionStream(a.client, params.SessionID)
//		id := a.insert(params) // the user message, now part of the conversation
//		if err := stream.SendUserMessage(ctx, id, params.Prompt...); err != nil {
//			return nil, err
//		}
//		if _, err := a.StartTurn(ctx, params.SessionID, stream, a.work); err != nil {
//			return nil, err
//		}
//		return &acp2.PromptResponse{MessageID: id}, nil
//	}
//
// Work that reports its own state, such as requiring action, uses
// [SessionManager.JoinTurn].
func (m *SessionManager[T]) StartTurn(ctx context.Context, id SessionID, stream *SessionStream, work func(ctx context.Context, session T) (StopReason, error)) (joined bool, err error) {
	turn, done, joined := m.JoinTurn(ctx, id)
	if joined {
		return true, nil // a running turn means the session exists
	}
	session, err := m.Lookup(ctx, id)
	if err != nil {
		done()
		return false, err
	}
	report := context.WithoutCancel(turn)
	if err := stream.Running(report); err != nil {
		done()
		return false, err
	}
	go func() {
		defer done()
		var reason StopReason
		var failure error
		for {
			reason, failure = runWork(turn, session, work)
			if failure != nil {
				break
			}
			if acp.TurnCancelled(turn) {
				reason = StopReasonCancelled
				break
			}
			if m.turns.Settle(id) {
				break
			}
		}
		// The connection is gone if the report fails.
		if failure != nil {
			_ = stream.IdleError(report, failure)
		} else {
			_ = stream.Idle(report, reason)
		}
	}()
	return false, nil
}

// runWork runs work, turning a panic into an error.
func runWork[T any](ctx context.Context, session T, work func(context.Context, T) (StopReason, error)) (reason StopReason, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in turn work: %v", r)
		}
	}()
	return work(ctx, session)
}

// JoinTurn returns the session's foreground work in progress, or starts it.
// In v2 a prompt may contribute to work that is already running, so a prompt
// that arrives mid-turn joins it: joined is true, done is a no-op, and the
// agent folds the new message into the running work. The starter runs the
// work and calls done once it reports idle.
//
// The turn outlives the prompt request, so its context keeps ctx's values but
// not its cancellation; [SessionManager.CancelSession] cancels it with
// [acp.ErrTurnCancelled], and it ends when the connection serving the prompt
// closes, since its updates could reach no one. A client that reconnects
// resumes the session and prompts again:
//
//	func (a *myAgent) Prompt(ctx context.Context, params *acp2.PromptRequest) (*acp2.PromptResponse, error) {
//		turn, done, joined := a.JoinTurn(ctx, params.SessionID)
//		id := a.insert(params) // the user message, now part of the conversation
//		if !joined {
//			go a.run(turn, params.SessionID, done) // report running … idle, then done()
//		}
//		return &acp2.PromptResponse{MessageID: id}, nil
//	}
//
// The work reports idle only once [SessionManager.SettleTurn] allows it, so a
// prompt that joined as it finished is answered too.
//
// With [WithAutoSave], the starter's done saves the session before it ends
// the turn.
func (m *SessionManager[T]) JoinTurn(ctx context.Context, id SessionID) (turn context.Context, done func(), joined bool) {
	turn, end, joined := m.turns.Join(context.WithoutCancel(ctx), id)
	if joined || m.onSave == nil {
		return turn, end, joined
	}
	return turn, func() {
		m.saveAfterTurn(turn, id)
		end()
	}, false
}

// SettleTurn reports whether the session's turn may end, for work started
// with [SessionManager.JoinTurn]: false when a prompt joined it since it
// began or since the last SettleTurn, which the work must answer before
// trying again. Once it reports true, prompts wait for the turn's done and
// start a new turn, so none joins a turn that has stopped reading them:
//
//	for {
//		a.answerPending(turn, id)
//		if a.SettleTurn(id) {
//			break
//		}
//	}
//	stream.Idle(ctx, reason)
//	done()
//
// [SessionManager.StartTurn] does this itself.
func (m *SessionManager[T]) SettleTurn(id SessionID) bool { return m.turns.Settle(id) }

// CancelSession cancels the session's turn in progress, if any.
func (m *SessionManager[T]) CancelSession(_ context.Context, params *CancelSessionNotification) error {
	m.turns.Cancel(params.SessionID)
	return nil
}

// NewSession creates a session with the factory and stores it.
func (m *SessionManager[T]) NewSession(ctx context.Context, params *NewSessionRequest) (*NewSessionResponse, error) {
	id, session, err := m.factory(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := m.store.Set(ctx, id, session); err != nil {
		return nil, err
	}
	return &NewSessionResponse{SessionID: id, ConfigOptions: configOptions(session), AvailableCommands: availableCommands(session)}, nil
}

// ListSessions answers session/list from the store, describing each session
// with its state's [SessionInfoReporter]. It applies the request's cwd filter
// and its archived filter, which by default leaves out the sessions whose
// SessionInfo reports Archived, and lists the most recently updated sessions
// first. It paginates with the request's cursor, returning at most
// [WithSessionListPageSize] sessions per page and a next cursor while more
// remain. A store that implements
// [SessionInfoLister] answers each page with one query; any other store has
// every session read and described per page.
func (m *SessionManager[T]) ListSessions(ctx context.Context, params *ListSessionsRequest) (*ListSessionsResponse, error) {
	if params.Cwd != nil && !acpconn.IsAbsolutePath(string(*params.Cwd)) {
		return nil, acp.InvalidParams("cwd must be an absolute path")
	}
	pager, err := acpconn.NewSessionPager(string(params.GetCursor()), m.pageSize, sessionPosition)
	if err != nil {
		return nil, err
	}
	archived, err := acpconn.ArchiveFilter(params.GetArchived())
	if err != nil {
		return nil, err
	}
	add := func(info SessionInfo) {
		if (params.Cwd == nil || info.Cwd == *params.Cwd) && archived(info.GetArchived()) {
			pager.Add(info)
		}
	}
	// The lister's rows still pass through add and the pager, which trim the
	// extra row into the next cursor and keep a store that bends the
	// contract from breaking the page order.
	if lister, ok := m.store.(SessionInfoLister); ok {
		sessions, err := lister.ListSessionInfo(ctx, acp.SessionListQuery{
			Cwd:      string(params.GetCwd()),
			Archived: string(params.GetArchived()),
			After:    (*acp.SessionListPosition)(pager.After()),
			Limit:    pager.Limit(),
		})
		if err != nil {
			return nil, err
		}
		for _, info := range sessions {
			add(info)
		}
	} else if err := m.describeSessions(ctx, add); err != nil {
		return nil, err
	}
	page, next := pager.Page()
	response := &ListSessionsResponse{Sessions: page}
	if next != "" {
		cursor := schema.SessionListCursor(next)
		response.NextCursor = &cursor
	}
	return response, nil
}

// describeSessions passes every stored session's [SessionInfoReporter]
// description to add, for a store that is not a [SessionInfoLister].
func (m *SessionManager[T]) describeSessions(ctx context.Context, add func(SessionInfo)) error {
	ids, err := m.store.List(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		session, ok, err := m.store.Get(ctx, id)
		if err != nil {
			return err
		}
		if !ok { // deleted since List
			continue
		}
		info := session.SessionInfo()
		info.SessionID = id
		add(info)
	}
	return nil
}

// sessionPosition is a session's position for [acpconn.SessionPager].
func sessionPosition(info SessionInfo) acpconn.SessionPosition {
	return acpconn.SessionPosition{UpdatedAt: info.GetUpdatedAt(), SessionID: string(info.SessionID)}
}

// DeleteSession cancels the session's turn in progress and removes the session
// from the store. Deleting an unknown session succeeds, as the protocol asks.
func (m *SessionManager[T]) DeleteSession(ctx context.Context, params *DeleteSessionRequest) (*DeleteSessionResponse, error) {
	m.turns.Cancel(params.SessionID)
	if err := m.store.Delete(ctx, params.SessionID); err != nil {
		return nil, err
	}
	return &DeleteSessionResponse{}, nil
}

// ResumeSession continues a stored session. The manager retains no history,
// so for a request with a ReplayFrom of start it replays nothing and marks the
// empty replay complete, as the protocol asks of every such request; any other
// ReplayFrom cursor is rejected with invalid params (-32602) without sending
// replay_complete. An agent that keeps history overrides this method: it sends
// the history, then [SessionStream.ReplayComplete], then answers.
func (m *SessionManager[T]) ResumeSession(ctx context.Context, params *ResumeSessionRequest) (*ResumeSessionResponse, error) {
	session, err := m.Lookup(ctx, params.SessionID)
	if err != nil {
		return nil, err
	}
	if !params.ReplayFrom.IsZero() {
		if _, ok := params.ReplayFrom.As[ReplayFromStart](); !ok {
			return nil, acp.InvalidParams("unsupported replayFrom cursor")
		}
		if conn, ok := agentConnFrom(ctx); ok {
			if err := NewSessionStream(conn, params.SessionID).ReplayComplete(ctx); err != nil {
				return nil, err
			}
		}
	}
	return &ResumeSessionResponse{ConfigOptions: configOptions(session), AvailableCommands: availableCommands(session)}, nil
}

// CloseSession cancels the session's turn in progress. The session stays in
// the store, so a client can resume it later; DeleteSession removes it.
func (m *SessionManager[T]) CloseSession(ctx context.Context, params *CloseSessionRequest) (*CloseSessionResponse, error) {
	if _, err := m.Lookup(ctx, params.SessionID); err != nil {
		return nil, err
	}
	m.turns.Cancel(params.SessionID)
	return &CloseSessionResponse{}, nil
}

// toolCallKey and terminalKey name tracked work within its session: ids are
// unique only per session.
type toolCallKey struct {
	session SessionID
	call    ToolCallID
}

type terminalKey struct {
	session  SessionID
	terminal TerminalID
}

// TrackToolCall makes a tool call cancellable with tool_call/cancel: it
// returns a context derived from ctx, the turn's, that
// [SessionManager.CancelToolCall] cancels with [acp.ErrWorkCancelled], and a
// done func to call once the tool call reached a final status. Advertise it
// to the client with [WithCancellable] on the tool call's update:
//
//	ctx, done := a.TrackToolCall(turnCtx, sessionID, id)
//	defer done()
//	stream.StartToolCall(ctx, id, "Run tests", acp2.ToolKindExecute, acp2.WithCancellable(true))
//	err := run(ctx)
//	if acp.WorkCancelled(ctx) {
//		// ctx is done, so report the outcome with one that is not.
//		return stream.UpdateToolCallStatus(context.WithoutCancel(ctx), id, acp2.ToolCallStatusCancelled)
//	}
//
// Cancelling the turn cancels the tool call's context too.
func (m *SessionManager[T]) TrackToolCall(ctx context.Context, sessionID SessionID, id ToolCallID) (context.Context, func()) {
	return m.toolCalls.Track(ctx, toolCallKey{sessionID, id})
}

// CancelToolCall serves tool_call/cancel. It cancels the context
// [SessionManager.TrackToolCall] returned and answers at once, which only
// accepts the cancellation; the agent confirms it with the tool call's final
// status. If the tool call is not tracked, an unknown session is refused with
// [acp.SessionNotFound] (-32002) and a known session whose tool call is
// unknown, finished or not cancellable is refused with invalid params (-32602).
func (m *SessionManager[T]) CancelToolCall(ctx context.Context, params *CancelToolCallRequest) (*CancelToolCallResponse, error) {
	if !m.toolCalls.Cancel(toolCallKey{params.SessionID, params.ToolCallID}) {
		if _, err := m.Lookup(ctx, params.SessionID); err != nil {
			return nil, err
		}
		return nil, acp.InvalidParams(fmt.Sprintf("tool call %s is not running or not cancellable", params.ToolCallID))
	}
	return &CancelToolCallResponse{}, nil
}

// TrackTerminal makes a terminal cancellable with terminal/cancel, as
// [SessionManager.TrackToolCall] does a tool call. Stop the process when the
// returned context is done and report its exit status in a terminal_update,
// which confirms the cancellation; the terminal stays valid. Advertise it with
// a terminal_update whose capabilities set cancel.
func (m *SessionManager[T]) TrackTerminal(ctx context.Context, sessionID SessionID, id TerminalID) (context.Context, func()) {
	return m.terminals.Track(ctx, terminalKey{sessionID, id})
}

// CancelTerminal serves terminal/cancel, cancelling the context
// [SessionManager.TrackTerminal] returned. If the terminal is not tracked, an
// unknown session is refused with [acp.SessionNotFound] (-32002) and a known
// session whose terminal is unknown, exited or not cancellable is refused with
// invalid params (-32602).
func (m *SessionManager[T]) CancelTerminal(ctx context.Context, params *CancelTerminalRequest) (*CancelTerminalResponse, error) {
	if !m.terminals.Cancel(terminalKey{params.SessionID, params.TerminalID}) {
		if _, err := m.Lookup(ctx, params.SessionID); err != nil {
			return nil, err
		}
		return nil, acp.InvalidParams(fmt.Sprintf("terminal %s is not running or not cancellable", params.TerminalID))
	}
	return &CancelTerminalResponse{}, nil
}

// configOptions returns the config options session reports, if any.
func configOptions(session any) []SessionConfigOption {
	if r, ok := session.(SessionConfigOptionsReporter); ok {
		return r.SessionConfigOptions()
	}
	return nil
}

// availableCommands returns the commands session reports, if any. An empty
// list is nil, so the response omits it.
func availableCommands(session any) []AvailableCommand {
	if r, ok := session.(SessionCommandsReporter); ok && len(r.AvailableCommands()) > 0 {
		return r.AvailableCommands()
	}
	return nil
}
