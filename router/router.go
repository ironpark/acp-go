// Package router serves ACP v1 and the preview v2 on one endpoint.
//
// A [ProtocolRouter] waits for a connection's `initialize` request and hands
// the connection to the highest configured protocol version that does not
// exceed the version the client asked for. While it waits, it ignores
// notifications and responses and answers anything else with an error,
// without closing the connection, so the client can send `initialize` again.
// Only the initialize parameters are rewritten; every later message is
// forwarded unchanged. This ports the upstream TypeScript SDK's
// AgentProtocolRouter.
//
// The client may also repeat `initialize`, waiting for each response, until it
// sends some other request after an `initialize` succeeds. The router handles
// each repeat like the first, across all configured versions, which lets a
// client fall back to a lower version when it does not support the one
// selected: a client that supports v1 and v3 asks for v3, gets v2, and then
// asks for v1.
//
//   - A repeat that selects the version in use goes to the same agent.
//   - A repeat that selects the other version goes to a new connection to that
//     agent. If it accepts the repeat, the router closes the previous
//     connection; if it rejects it, the previous connection and its
//     initialization stay in effect.
//   - A repeat the router rejects itself, such as one for a version no
//     configured agent supports, also leaves the previous initialization in
//     effect.
//
// A repeat sent before the previous `initialize` was answered goes unchanged to
// the agent handling that one. Once repeats end, every message, `initialize`
// included, goes unchanged to the agent in use.
//
// A v2 client routed to a v1-only agent receives a v1-shaped initialize
// response carrying protocolVersion 1, exactly as upstream does; the client
// decides what to do with the downgrade. [ClientConnector] is that client
// side: it spawns an agent with v2 and restarts it with v1 when needed.
package router

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp1"
	"github.com/ironpark/acp-go/acp2"
	"github.com/ironpark/acp-go/internal/jsonrpc"
	schemav1 "github.com/ironpark/acp-go/schema/v1"
	schemav2 "github.com/ironpark/acp-go/schema/v2"
)

const (
	initializeMethod   = "initialize"
	maxProtocolVersion = 0xffff
)

// ProtocolRouter routes each connection to a v1 or v2 agent implementation.
type ProtocolRouter struct {
	v1   func(*acp1.AgentSideConnection) acp1.Agent
	v2   func(*acp2.AgentSideConnection) acp2.Agent
	opts []acp.Option
}

// New creates a router with no protocol versions configured. opts configure
// the connection of whichever façade a client is routed to.
func New(opts ...acp.Option) *ProtocolRouter { return &ProtocolRouter{opts: opts} }

// WithV1 configures the ACP v1 agent implementation.
func (r *ProtocolRouter) WithV1(newAgent func(*acp1.AgentSideConnection) acp1.Agent) *ProtocolRouter {
	r.v1 = newAgent
	return r
}

// WithV2 configures the ACP v2 (preview) agent implementation.
func (r *ProtocolRouter) WithV2(newAgent func(*acp2.AgentSideConnection) acp2.Agent) *ProtocolRouter {
	r.v2 = newAgent
	return r
}

// Serve routes one connection and runs it until the peer disconnects or ctx
// is cancelled. Its signature is the one [acphttp.NewServer] takes, so an
// HTTP endpoint serves both versions with acphttp.NewServer(r.Serve).
//
// A repeated initialize can move the connection to the other version's agent,
// so one connection may create an agent of each version. Serve returns what
// the connection of the agent in use returns.
//
// [acphttp.NewServer]: https://pkg.go.dev/github.com/ironpark/acp-go/acphttp#NewServer
func (r *ProtocolRouter) Serve(ctx context.Context, transport acp.Transport) error {
	return r.serve(ctx, transport)
}

// routingDecision says what to do with a message that arrives before the first
// initialize is routed, or with a repeated initialize. Exactly one of reject
// and message is set, or neither for a message to ignore.
type routingDecision struct {
	reject *rejection

	version int            // selected protocol version
	id      jsontext.Value // the initialize request's id
	message jsontext.Value // the initialize rewritten for version
}

type rejection struct {
	id  jsontext.Value
	err *acp.RequestError
}

func reject(id jsontext.Value, err *acp.RequestError) routingDecision {
	return routingDecision{reject: &rejection{id: id, err: err}}
}

// routeInitialize routes a valid initialize to a version, ignores
// notifications and responses, and rejects anything else.
func (r *ProtocolRouter) routeInitialize(data jsontext.Value) routingDecision {
	null := jsontext.Value("null")
	if data.Kind() == '[' {
		// ACP does not use JSON-RPC batches on any version.
		return reject(null, acp.InvalidRequest("JSON-RPC batches are not supported"))
	}
	var msg wireMessage
	if data.Kind() != '{' || json.Unmarshal(data, &msg) != nil {
		return reject(null, acp.InvalidRequest("first ACP message must be an initialize request"))
	}
	if msg.Method == "" || len(msg.ID) == 0 {
		return routingDecision{} // notifications and responses get no answer
	}
	if msg.Method != initializeMethod {
		return reject(msg.ID, acp.InvalidRequest("first ACP request must be initialize"))
	}

	requested, ok := protocolVersionOf(msg.Params)
	if !ok {
		return reject(msg.ID, acp.InvalidParams("initialize.protocolVersion must be a valid ACP protocol version"))
	}
	selected, ok := r.highestCompatible(requested)
	if !ok {
		return reject(msg.ID, acp.UnsupportedProtocolVersion(uint16(requested), r.supported()...))
	}
	if selected == 2 && !jsonrpc.ValidRequestID(msg.ID) {
		return reject(null, acp.InvalidRequest("ACP v2 request ids must be strings or integers"))
	}

	params, err := rewriteInitializeParams(msg.Params, requested, selected)
	if err != nil {
		return reject(msg.ID, acp.InvalidParams("invalid initialize params: "+err.Error()))
	}
	msg.Params = params
	rewritten, err := json.Marshal(&msg)
	if err != nil {
		return reject(msg.ID, acp.InternalError(err.Error()))
	}
	return routingDecision{version: selected, id: msg.ID, message: rewritten}
}

// highestCompatible picks the newest configured version the client accepts.
func (r *ProtocolRouter) highestCompatible(requested uint64) (int, bool) {
	if r.v2 != nil && requested >= 2 {
		return 2, true
	}
	if r.v1 != nil && requested >= 1 {
		return 1, true
	}
	return 0, false
}

// supported lists the protocol versions the router serves, in ascending
// order, for an unsupported-protocol-version error.
func (r *ProtocolRouter) supported() []uint16 {
	var versions []uint16
	if r.v1 != nil {
		versions = append(versions, 1)
	}
	if r.v2 != nil {
		versions = append(versions, 2)
	}
	return versions
}

// wireMessage is the subset of a JSON-RPC message the router inspects. Every
// member is kept so the rewritten initialize round-trips intact.
type wireMessage struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  string         `json:"method,omitzero"`
	Params  jsontext.Value `json:"params,omitzero"`
	Result  jsontext.Value `json:"result,omitzero"`
	Error   jsontext.Value `json:"error,omitzero"`
}

// protocolVersionOf extracts the protocolVersion of an initialize request or
// response, which must be an integer in [0, 0xffff]. JSON spells integers
// loosely, so 1.0 is accepted.
func protocolVersionOf(params jsontext.Value) (uint64, bool) {
	var payload struct {
		ProtocolVersion *float64 `json:"protocolVersion"`
	}
	if len(params) == 0 || json.Unmarshal(params, &payload) != nil || payload.ProtocolVersion == nil {
		return 0, false
	}
	v := *payload.ProtocolVersion
	if v != math.Trunc(v) || v < 0 || v > maxProtocolVersion {
		return 0, false
	}
	return uint64(v), true
}

// rewriteInitializeParams validates the initialize params in the shape the
// client sent and re-encodes them in the shape the selected version expects.
func rewriteInitializeParams(params jsontext.Value, requested uint64, selected int) (jsontext.Value, error) {
	if selected == 2 {
		var req schemav2.InitializeRequest
		if err := json.Unmarshal(params, &req, schemav2.Validated()); err != nil {
			return nil, err
		}
		req.ProtocolVersion = 2
		return json.Marshal(&req)
	}
	if requested >= 2 {
		var req schemav2.InitializeRequest
		if err := json.Unmarshal(params, &req, schemav2.Validated()); err != nil {
			return nil, err
		}
		v1, err := v2InitializeToV1(&req)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v1)
	}
	var req schemav1.InitializeRequest
	if err := json.Unmarshal(params, &req, schemav1.Validated()); err != nil {
		return nil, err
	}
	req.ProtocolVersion = 1
	return json.Marshal(&req)
}

// v2InitializeToV1 downgrades a v2 initialize request for a v1 agent.
func v2InitializeToV1(req *schemav2.InitializeRequest) (*schemav1.InitializeRequest, error) {
	capabilities, err := v2ClientCapabilitiesToV1(req.Capabilities)
	if err != nil {
		return nil, err
	}
	info, err := convert[schemav1.Implementation](req.Info)
	if err != nil {
		return nil, err
	}
	return &schemav1.InitializeRequest{
		ProtocolVersion:    1,
		ClientCapabilities: capabilities,
		ClientInfo:         &info,
		Meta:               req.Meta,
	}, nil
}

// v2ClientCapabilitiesToV1 maps v2 client capabilities onto v1's. v2 has no
// fs or terminal methods, so those are reported as unsupported; v1-only
// capabilities that v2 takes for granted are reported as supported.
func v2ClientCapabilitiesToV1(capabilities *schemav2.ClientCapabilities) (*schemav1.ClientCapabilities, error) {
	no := false
	result := &schemav1.ClientCapabilities{
		FS:       &schemav1.FileSystemCapabilities{ReadTextFile: &no, WriteTextFile: &no},
		Terminal: &no,
		Session: &schemav1.ClientSessionCapabilities{
			ConfigOptions: &schemav1.SessionConfigOptionsCapabilities{
				Boolean: &schemav1.BooleanConfigOptionCapabilities{},
			},
		},
		Plan: &schemav1.PlanCapabilities{},
	}
	if capabilities == nil {
		result.Auth = &schemav1.AuthCapabilities{Terminal: &no}
		return result, nil
	}

	auth, err := v2AuthCapabilitiesToV1(capabilities.Auth)
	if err != nil {
		return nil, err
	}
	result.Auth = auth
	if suggestions := capabilities.GetSession().GetPromptSuggestions(); suggestions != nil {
		converted, err := convert[schemav1.PromptSuggestionsCapabilities](suggestions)
		if err != nil {
			return nil, err
		}
		result.Session.PromptSuggestions = &converted
	}
	if capabilities.Elicitation != nil {
		elicitation, err := convert[schemav1.ElicitationCapabilities](capabilities.Elicitation)
		if err != nil {
			return nil, err
		}
		result.Elicitation = &elicitation
	}
	result.Meta = capabilities.Meta
	return result, nil
}

// v2AuthCapabilitiesToV1 collapses v2's terminal auth object into v1's flag.
func v2AuthCapabilitiesToV1(capabilities *schemav2.ClientAuthCapabilities) (*schemav1.AuthCapabilities, error) {
	terminal := capabilities != nil && capabilities.Terminal != nil
	if terminal && capabilities.Terminal.Meta != nil {
		return nil, errors.New("v2 ClientAuthCapabilities.terminal metadata cannot be represented in v1")
	}
	result := &schemav1.AuthCapabilities{Terminal: &terminal}
	if capabilities != nil {
		result.Meta = capabilities.Meta
	}
	return result, nil
}

// convert moves a value between the structurally identical v1 and v2 types.
func convert[T any](src any) (T, error) {
	var out T
	data, err := json.Marshal(src)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

// encodeError encodes an error response to the request with id.
func encodeError(id jsontext.Value, reqErr *acp.RequestError) (jsontext.Value, error) {
	response := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    reqErr.Code,
			"message": reqErr.Message,
		},
	}
	if reqErr.Data != nil {
		response["error"].(map[string]any)["data"] = reqErr.Data
	}
	return json.Marshal(response)
}
