package acpmcp

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	acp "github.com/ironpark/acp-go"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
)

// protocolVersion is the only MCP revision the binding carries.
const protocolVersion = "2026-07-28"

// The binding has no error codes of its own. An mcp/message request it could
// not admit, route or complete fails with an outer ACP error, each code with
// its usual meaning:
//
//   - [acp.ErrorCodeInvalidParams]: a malformed envelope, a requestId already
//     in use, or a session the server's admit check rejects or needs.
//   - [acp.ErrorCodeResourceNotFound]: a serverId that names no registered server.
//   - [acp.ErrorCodeOverloaded]: the server has as many requests running as
//     [WithMaxActiveRequests] allows, 64 unless set; a later attempt can
//     succeed.
//   - [acp.ErrorCodeInternalError]: the server ended without an MCP outcome,
//     or its admit check failed.
//
// An MCP error from the server is none of them; it travels inside the response.

// errNoOutcome is returned for a response carrying neither outcome.
var errNoOutcome = &acp.RequestError{Code: acp.ErrorCodeInternalError, Message: "mcp/message response has no outcome"}

// mcpError has the fields of acp1.MCPError and acp2.MCPError, which convert
// to and from it, so the two versions share one conversion.
type mcpError struct {
	Code                 int32                     `json:"code"`
	Message              string                    `json:"message"`
	Data                 jsontext.Value            `json:"data,omitzero"`
	AdditionalProperties map[string]jsontext.Value `json:",embed"`
}

func toMCPError(e *jsonrpc.Error) mcpError {
	return mcpError{Code: int32(e.Code), Message: e.Message, Data: jsontext.Value(e.Data)}
}

func (e mcpError) wire() *jsonrpc.Error {
	return &jsonrpc.Error{Code: int64(e.Code), Message: e.Message, Data: json.RawMessage(e.Data)}
}

// outcome is the inner MCP outcome of one mcp/message request: the result,
// or the MCP error when err is set.
type outcome struct {
	result jsontext.Value
	err    *jsonrpc.Error
}

// message is one MCP message carried by mcp/message, in either direction.
type message struct {
	serverID, requestID, method string
	params                      map[string]jsontext.Value
	// attribution is the session and tool call a request was sent for;
	// notifications carry none.
	attribution Attribution
}

// toParams and fromParams convert between MCP's raw params and the object
// mcp/message flattens them into. MCP params are always objects.
func toParams(raw json.RawMessage) (map[string]jsontext.Value, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var params map[string]jsontext.Value
	if err := jsonv2.Unmarshal(raw, &params); err != nil {
		return nil, fmt.Errorf("acpmcp: MCP params must be an object: %w", err)
	}
	return params, nil
}

func fromParams(params map[string]jsontext.Value) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	return jsonv2.Marshal(params)
}

// toWireError turns the outer error of an mcp/message call into the MCP
// error the local MCP client sees.
func toWireError(err error) *jsonrpc.Error {
	if re, ok := errors.AsType[*acp.RequestError](err); ok {
		wire := &jsonrpc.Error{Code: int64(re.Code), Message: re.Message}
		if re.Data != nil {
			wire.Data, _ = jsonv2.Marshal(re.Data)
		}
		return wire
	}
	return &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: err.Error()}
}
