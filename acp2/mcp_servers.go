package acp2

import (
	"encoding/json/v2"
	"fmt"

	acp "github.com/ironpark/acp-go"
	schema "github.com/ironpark/acp-go/schema/v2"
)

// CheckMCPServers returns the -32602 (Invalid params) error for the first MCP
// server an agent cannot accept, or nil: a server whose name repeats an
// earlier one's, whose transport the agent did not advertise in
// capabilities.session.mcp, or whose stdio command is not an absolute path.
//
// Call it from the session/new, session/resume and session/fork handlers with
// the capabilities.session.mcp value the agent sent in its initialize
// response, and return its error before creating or changing the session:
//
//	if err := acp2.CheckMCPServers(params.MCPServers, a.mcp); err != nil {
//		return nil, err
//	}
//
// A nil capabilities value, or a transport it leaves unset, means the
// transport was not advertised. A custom transport is always rejected, so an
// agent that supports one handles those servers before calling this. The
// error's data names what was refused: the name, the transport type, or the
// name and command.
//
// The agent may run on another machine than the client, so a command is
// accepted when it is absolute in POSIX or in Windows syntax:
// /usr/bin/server, C:\tools\server.exe or \\host\share\server.exe. An agent
// that needs the syntax of its own machine checks that itself. A server that
// passes and then fails to start is not a reason to reject the request:
// continue without it and tell the user.
func CheckMCPServers(servers []MCPServer, capabilities *MCPCapabilities) error {
	names := map[string]bool{}
	for _, server := range servers {
		name, advertised := "", false
		var command *string
		switch v := server.Variant().(type) {
		case schema.MCPServerStdio:
			path := string(v.Command)
			name, advertised, command = v.Name, capabilities.GetStdio() != nil, &path
		case schema.MCPServerHTTP:
			name, advertised = v.Name, capabilities.GetHTTP() != nil
		case schema.MCPServerACP:
			name, advertised = v.Name, capabilities.GetACP() != nil
		case schema.MCPServerCustom:
			// A name that is not a string is not compared.
			_ = json.Unmarshal(v.AdditionalProperties["name"], &name)
		}
		if name != "" {
			if names[name] {
				return invalidMCPServer(fmt.Sprintf("Duplicate MCP server name %s", name), map[string]string{"name": name})
			}
			names[name] = true
		}
		if !advertised {
			return invalidMCPServer(fmt.Sprintf("Unsupported MCP server transport %s", server.Tag()), map[string]string{"type": server.Tag()})
		}
		if command != nil && !absoluteCommand(*command) {
			return invalidMCPServer(fmt.Sprintf("MCP server command must be an absolute path: %s", *command),
				map[string]string{"name": name, "command": *command})
		}
	}
	return nil
}

func invalidMCPServer(message string, data map[string]string) error {
	return &acp.RequestError{Code: acp.ErrorCodeInvalidParams, Message: message, Data: data}
}

// absoluteCommand reports whether path is absolute in POSIX or Windows
// syntax: it starts with a separator, which includes a UNC path, or with a
// drive and a separator. C:server.exe has no separator after the drive, so it
// is relative.
func absoluteCommand(path string) bool {
	separator := func(c byte) bool { return c == '/' || c == '\\' }
	if path == "" {
		return false
	}
	if separator(path[0]) {
		return true
	}
	letter := path[0] | 0x20
	return len(path) >= 3 && letter >= 'a' && letter <= 'z' && path[1] == ':' && separator(path[2])
}
