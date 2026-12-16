package acp1

import (
	"context"
	"iter"
	"strings"

	"github.com/ironpark/acp-go/internal/acpconn"
	"github.com/ironpark/acp-go/internal/jsonrpc"
	schema "github.com/ironpark/acp-go/schema/v1"
)

// ClientSession drives prompt turns on one session from the client side:
//
//	session, err := agent.StartSession(ctx, &acp1.NewSessionRequest{Cwd: cwd})
//	turn, err := session.Prompt(ctx, acp1.TextBlock("Summarize README.md"))
//	for update := range turn.Updates() {
//		// render tool calls, plans, message chunks...
//	}
//	response, err := turn.Wait()
//
// The client's [Client.SessionUpdate] still receives every update; a turn
// sees a copy of those that arrive while it runs.
type ClientSession struct {
	ID   SessionID
	conn *ClientSideConnection
}

// StartSession creates a session and returns a handle for prompting it. Use
// [ClientSideConnection.NewSession] instead when the response's modes or
// config options are needed, then [ClientSideConnection.Session].
func (c *ClientSideConnection) StartSession(ctx context.Context, params *NewSessionRequest) (*ClientSession, error) {
	response, err := c.NewSession(ctx, params)
	if err != nil {
		return nil, err
	}
	return c.Session(response.SessionID), nil
}

// Session returns a handle for a session the connection already knows, such
// as one created with NewSession or restored with LoadSession.
func (c *ClientSideConnection) Session(id SessionID) *ClientSession {
	return &ClientSession{ID: id, conn: c}
}

// Prompt starts a turn and returns once the prompt is on its way; the turn
// ends when the agent answers the prompt. A [ClientSession.Cancel] after
// Prompt returns reaches the agent after the prompt. A v1 session runs one
// turn at a time, so Prompt fails with [acp.ErrTurnInProgress] until the
// previous turn has ended.
//
// ctx governs the whole turn, as the prompt request lasts until the turn
// ends. When ctx is cancelled or its deadline passes, Prompt cancels the turn
// the way the protocol intends, with session/cancel as [ClientSession.Cancel]
// sends, and the turn ends once the agent answers, with
// [StopReasonCancelled]. The connection's request timeout does not apply to
// it; give ctx a deadline to bound a turn:
//
//	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
//	defer cancel()
//	turn, err := session.Prompt(ctx, acp1.TextBlock("Fix the failing test"))
//	response, err := turn.Wait() // before cancel runs
//
// Cancelling ctx before the turn ends cancels it, so keep ctx alive while
// the turn runs.
func (s *ClientSession) Prompt(ctx context.Context, content ...ContentBlock) (*Turn, error) {
	t, err := s.conn.turns.Begin(s.ID)
	if err != nil {
		return nil, err
	}
	// The request is cancelled with session/cancel, never abandoned, so its
	// answer still ends the turn; it lasts the whole turn, which no request
	// timeout can foresee.
	wait, err := acpconn.StartCall[PromptResponse](jsonrpc.WithoutTimeout(context.WithoutCancel(ctx)), s.conn.conn, schema.AgentMethodsSessionPrompt,
		&PromptRequest{SessionID: s.ID, Prompt: content})
	if err != nil {
		s.conn.turns.End(s.ID, t, nil, err)
		return nil, err
	}
	// Queued after the prompt, so the cancel always reaches it.
	stop := context.AfterFunc(ctx, func() { _ = s.Cancel(context.WithoutCancel(ctx)) })
	go func() {
		response, err := wait()
		stop()
		s.conn.turns.End(s.ID, t, response, err)
	}()
	return &Turn{t: t}, nil
}

// Cancel asks the agent to stop the session's current turn; the turn then
// ends with [StopReasonCancelled].
func (s *ClientSession) Cancel(ctx context.Context) error {
	return s.conn.CancelSession(ctx, &CancelNotification{SessionID: s.ID})
}

// Close cancels any ongoing work in the session and frees its resources on
// the agent. It needs the agent's sessionCapabilities.close capability.
func (s *ClientSession) Close(ctx context.Context) error {
	_, err := s.conn.CloseSession(ctx, &CloseSessionRequest{SessionID: s.ID})
	return err
}

// SetTitle renames the session and returns the title the agent stored, which
// may be normalized; display that one. It needs the agent's
// sessionCapabilities.title capability.
func (s *ClientSession) SetTitle(ctx context.Context, title string) (string, error) {
	response, err := s.conn.SetSessionTitle(ctx, &SetSessionTitleRequest{SessionID: s.ID, Title: title})
	if err != nil {
		return "", err
	}
	return response.Title, nil
}

// Archive archives the session, hiding it from session/list's default view;
// the agent closes a loaded session first. It needs the agent's
// sessionCapabilities.archive capability.
func (s *ClientSession) Archive(ctx context.Context) error {
	_, err := s.conn.ArchiveSession(ctx, &ArchiveSessionRequest{SessionID: s.ID})
	return err
}

// Unarchive restores an archived session. It does not load or resume it.
func (s *ClientSession) Unarchive(ctx context.Context) error {
	_, err := s.conn.UnarchiveSession(ctx, &UnarchiveSessionRequest{SessionID: s.ID})
	return err
}

// Rewind removes the session's history after a session cursor whose
// capabilities include rewind. The agent sends the session_rewound update,
// which a client applies to its copy of the session, before the response. It
// needs the client's session.rewind capability, without which the agent
// announces no cursor to rewind to.
//
// Experimental: not part of the spec yet; it may change or be removed.
func (s *ClientSession) Rewind(ctx context.Context, cursor CursorID) error {
	_, err := s.conn.RewindSession(ctx, &RewindSessionRequest{SessionID: s.ID, CursorID: cursor})
	return err
}

// Status reports whether the agent holds the session in memory. The answer is
// a snapshot; treat a status you do not recognize as [SessionStatusSaved]. It
// needs the agent's sessionCapabilities.status capability.
func (s *ClientSession) Status(ctx context.Context) (*SessionStatusResponse, error) {
	return s.conn.GetSessionStatus(ctx, &SessionStatusRequest{SessionID: s.ID})
}

// Turn is one prompt turn started by [ClientSession.Prompt].
type Turn struct {
	t *acpconn.Turn[SessionUpdate, *PromptResponse]
}

// Updates yields the turn's session updates in order and stops when the turn
// ends. Updates that arrived before the call are included. Only one reader
// should range over it. The reader is not ordered with the agent's requests:
// a permission request can be handled before the reader reaches the update
// it follows. A client that shows both renders in [Client.SessionUpdate],
// which the connection handles first.
func (t *Turn) Updates() iter.Seq[SessionUpdate] { return t.t.Updates() }

// Wait blocks until the turn ends and returns the agent's response.
func (t *Turn) Wait() (*PromptResponse, error) { return t.t.Wait() }

// Done is closed once the turn ends.
func (t *Turn) Done() <-chan struct{} { return t.t.Done() }

// Text consumes the turn's updates and returns the agent's message text, for
// callers that only want the answer, with the same response and error as Wait.
func (t *Turn) Text() (string, *PromptResponse, error) {
	var b strings.Builder
	for update := range t.Updates() {
		if chunk, ok := update.As[schema.SessionUpdateAgentMessageChunk](); ok {
			if text, ok := TextOf(chunk.Content); ok {
				b.WriteString(text)
			}
		}
	}
	response, err := t.Wait()
	return b.String(), response, err
}
