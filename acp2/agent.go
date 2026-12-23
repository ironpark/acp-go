package acp2

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"sync/atomic"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/internal/acpconn"
	"github.com/ironpark/acp-go/internal/jsonrpc"
	schema "github.com/ironpark/acp-go/schema/v2"
)

// AgentSideConnection is the agent's view of an ACP v2 connection. It serves
// an [Agent] to the peer and implements [Client] for calls back to it.
type AgentSideConnection struct {
	conn  *jsonrpc.Connection
	agent Agent
	// clientCaps holds the capabilities from the client's initialize request,
	// once it has been answered.
	clientCaps atomic.Pointer[ClientCapabilities]
}

var _ Client = (*AgentSideConnection)(nil)

// NewAgentSideConnection connects an agent to a client. newAgent receives the
// connection being built so the agent can keep it as its [Client]. transport
// carries the messages to and from the client, such as
// [acp.NewStdioTransport] over os.Stdin and os.Stdout.
func NewAgentSideConnection(newAgent func(*AgentSideConnection) Agent, transport acp.Transport, opts ...acp.Option) *AgentSideConnection {
	c := &AgentSideConnection{}
	c.agent = newAgent(c)
	c.conn = acpconn.NewAgentConnection(c.serveRequest, c.handleNotification, transport, strictIDs(opts))
	return c
}

// strictIDs adds v2's rule for request ids to opts: a string or an integer,
// never null.
func strictIDs(opts []acp.Option) []acp.Option {
	return append(slices.Clone(opts), jsonrpc.WithStrictRequestIDs())
}

type agentConnKey struct{}

// agentConnFrom returns the connection serving the request ctx belongs to.
func agentConnFrom(ctx context.Context) (*AgentSideConnection, bool) {
	c, ok := ctx.Value(agentConnKey{}).(*AgentSideConnection)
	return c, ok
}

// serveRequest dispatches a request with the connection in its context.
func (c *AgentSideConnection) serveRequest(ctx context.Context, method string, params jsontext.Value) (any, error) {
	if method == schema.AgentMethodsInitialize {
		// A request for a lower version is written for that version's
		// schema, so its version is checked before its params are validated:
		// a v1 initialize gets an unsupported-protocol-version error, not
		// invalid params.
		var version struct {
			ProtocolVersion *schema.ProtocolVersion `json:"protocolVersion"`
		}
		if json.Unmarshal(params, &version) == nil && version.ProtocolVersion != nil && *version.ProtocolVersion < ProtocolVersion {
			return nil, acp.UnsupportedProtocolVersion(uint16(*version.ProtocolVersion), uint16(ProtocolVersion))
		}
	}
	return c.handleRequest(context.WithValue(ctx, agentConnKey{}, c), method, params)
}

// initialize serves the client's initialize request, and records the
// capabilities it advertised once the agent has answered. A request for a
// version below v2 is refused with an unsupported-protocol-version error
// before the agent sees it: this connection speaks no lower version.
// [github.com/ironpark/acp-go/router] serves v1 beside it.
func (c *AgentSideConnection) initialize(ctx context.Context, params *InitializeRequest) (*InitializeResponse, error) {
	if params.ProtocolVersion < ProtocolVersion {
		return nil, acp.UnsupportedProtocolVersion(uint16(params.ProtocolVersion), uint16(ProtocolVersion))
	}
	response, err := c.agent.Initialize(ctx, params)
	if err == nil {
		c.clientCaps.Store(cmp.Or(params.Capabilities, &ClientCapabilities{}))
	}
	return response, err
}

// ClientCapabilities returns the capabilities the client advertised in its
// initialize request, or nil until the agent has answered it. What the client
// left out it does not support, so an agent checks here before calling an
// optional client method; the returned value is shared, so do not modify it.
func (c *AgentSideConnection) ClientCapabilities() *ClientCapabilities { return c.clientCaps.Load() }

// Client returns the peer client. The connection itself implements [Client].
func (c *AgentSideConnection) Client() Client { return c }
