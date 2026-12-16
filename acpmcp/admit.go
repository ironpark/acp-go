package acpmcp

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"strconv"

	acp "github.com/ironpark/acp-go"
)

// Request is one mcp/message request as an admission check sees it, before
// the MCP server it is addressed to runs it.
type Request struct {
	// ServerID is the registered server the request is addressed to.
	ServerID string
	// RequestID is the agent's id for the MCP request.
	RequestID string
	// Method is the inner MCP method, such as tools/call or server/discover.
	Method string
	// Params is the inner MCP params; nil when the request has none.
	Params map[string]jsontext.Value
	// ToolName is the tool a tools/call request names. It is empty for every
	// other method, and for a tools/call without a string name.
	ToolName string
	// Attribution is the session and tool call the agent sent the request
	// for. It is a statement by the agent, not a credential: before a request
	// acts on a session by it, check that the session is active on this
	// connection, or an announced child of one that is, and that the server
	// was declared to it or to one of its ancestors.
	Attribution
}

// RequireSession returns the session the request names, or a [SessionError]
// saying that the server needs one when the agent named none.
func (r *Request) RequireSession() (string, error) {
	if r.SessionID == "" {
		return "", &SessionError{Message: sessionRequired}
	}
	return r.SessionID, nil
}

// RejectSession returns a [SessionError] with message, for a session the
// server's own check refuses: one that is not active on this connection, say,
// or one the server was not declared to. With an empty message the error
// names the rejected session, or says that one is needed when the request
// has none.
func (r *Request) RejectSession(message string) error {
	switch {
	case message != "":
	case r.SessionID == "":
		message = sessionRequired
	default:
		message = "this MCP server rejected sessionId " + strconv.Quote(r.SessionID)
	}
	return &SessionError{Message: message}
}

// sessionRequired is worded for a model that reads it through an MCP client:
// it states what is missing without asking for something a model cannot send.
const sessionRequired = "this MCP server needs to know which ACP session the request is for, and the agent did not say"

// SessionError rejects an mcp/message request because of its session: it
// names none and the server needs one, or the server's own check refuses the
// one it names. Returned from an admission check, it answers the agent with
// the outer ACP error -32602 (Invalid params) and its Message. It is neither
// an inner MCP error nor a binding failure.
type SessionError struct {
	Message string
}

func (e *SessionError) Error() string { return e.Message }

// ServerOption configures a server registered with a Host's Add.
type ServerOption func(*hosted)

// WithMaxActiveRequests limits how many requests to the server run at once;
// the default is 64. A request over the limit fails with -32004
// (acp.ErrorCodeOverloaded) before the admission check, and a later attempt
// can succeed. A request counts from the binding's checks until its response,
// including while its admission check runs. It panics if n is below 1.
func WithMaxActiveRequests(n int) ServerOption {
	if n < 1 {
		panic("acpmcp: WithMaxActiveRequests needs a positive limit")
	}
	return func(s *hosted) { s.maxActive = n }
}

// WithAdmit sets the check that decides whether a request to the server is
// served. The host calls it for every mcp/message request to the server,
// before the server sees the request, and after the binding's own checks:
// the server is registered, the request id is not in use, and the server is
// under its [WithMaxActiveRequests] limit.
//
// Return nil to admit the request; the server's handlers then read the
// session with [AttributionFrom]. Return a [*SessionError], as
// [Request.RequireSession] and [Request.RejectSession] make, to reject it:
// the server does not see the request, and the agent gets -32602 with the
// error's message and the serverId, and the sessionId if the request has
// one, as data. Any other error is a failure of the check rather than a
// rejection, and the agent gets [acp.ErrorCodeInternalError].
//
// Rules can differ by request; a tool that works on a session's files needs
// one, while discovery does not:
//
//	host.Add("project-tools", server, acpmcp.WithAdmit(func(ctx context.Context, r *acpmcp.Request) error {
//		if r.ToolName != "word_count" {
//			return nil
//		}
//		id, err := r.RequireSession()
//		if err != nil {
//			return err
//		}
//		if !open(id) {
//			return r.RejectSession("")
//		}
//		return nil
//	}))
//
// Decide here, not in a tool: the MCP SDK turns an error a tool returns into
// a tool result, which does not reject the request. ctx ends when the agent
// cancels the request or the connection closes; the request then ends as
// cancelled whatever the check returns.
func WithAdmit(admit func(ctx context.Context, r *Request) error) ServerOption {
	return func(s *hosted) { s.admit = admit }
}

// admission is what an admission check sees of m.
func admission(m message) *Request {
	r := &Request{
		ServerID: m.serverID, RequestID: m.requestID, Method: m.method, Params: m.params,
		Attribution: m.attribution,
	}
	if m.method == "tools/call" {
		// A name that is not a string leaves ToolName empty.
		_ = jsonv2.Unmarshal(m.params["name"], &r.ToolName)
	}
	return r
}

// admit runs the server's admission check on m and returns the outer ACP
// error that rejects the request, or nil.
func (s *hosted) admitRequest(ctx context.Context, m message) error {
	if s.admit == nil {
		return nil
	}
	err := s.admit(ctx, admission(m))
	if ctx.Err() != nil {
		return ctx.Err() // cancelled while the check ran, whatever it decided
	}
	if err == nil {
		return nil
	}
	if rejected, ok := errors.AsType[*SessionError](err); ok {
		data := map[string]string{"serverId": m.serverID}
		if m.attribution.SessionID != "" {
			data["sessionId"] = m.attribution.SessionID
		}
		return &acp.RequestError{Code: acp.ErrorCodeInvalidParams, Message: rejected.Message, Data: data}
	}
	return &acp.RequestError{Code: acp.ErrorCodeInternalError, Message: "MCP server admission check failed"}
}
