package acpmcp

import (
	"context"
	"errors"
)

// Attribution names the ACP session, and the tool call in it, that an MCP
// request was sent for. It is display and routing information only: it
// grants no permission to run the request.
type Attribution struct {
	// SessionID is the session whose work caused the request: the id the
	// agent uses on session/update for that work, a child session's own id
	// for a subagent's work. Empty when the agent supplied none.
	SessionID string
	// ToolCallID is the tool call in that session the request is part of,
	// as the agent reports it in session/update. Empty when the agent
	// supplied none; it is never set without SessionID.
	ToolCallID string
}

type attributionKey struct{}

// errToolCallWithoutSession is the rule of mcp/message that a tool call is
// only named together with its session.
var errToolCallWithoutSession = errors.New("acpmcp: an attribution with a ToolCallID needs a SessionID")

// WithAttribution returns a context whose MCP requests through a Dialer's
// session name a as the session and tool call they were sent for:
//
//	ctx = acpmcp.WithAttribution(ctx, acpmcp.Attribution{SessionID: string(sessionID), ToolCallID: string(callID)})
//	result, err := tools.CallTool(ctx, params)
//
// Report the tool call to the client before sending the request. A request
// whose attribution has a ToolCallID and no SessionID fails without being
// sent.
func WithAttribution(ctx context.Context, a Attribution) context.Context {
	return context.WithValue(ctx, attributionKey{}, a)
}

// AttributionFrom returns the session and tool call the agent sent the
// current MCP request for. Call it with the context of a handler of an
// [mcp.Server] that a Host serves; ok is false when the agent named no
// session, or the context is not such a handler's.
func AttributionFrom(ctx context.Context) (a Attribution, ok bool) {
	a, _ = ctx.Value(attributionKey{}).(Attribution)
	return a, a.SessionID != ""
}
