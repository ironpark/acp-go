package acp2_test

import (
	"encoding/json/v2"
	"testing"

	acp "github.com/ironpark/acp-go"
	"github.com/ironpark/acp-go/acp2"
)

func TestCheckMCPServers(t *testing.T) {
	all := &acp2.MCPCapabilities{Stdio: &acp2.MCPStdioCapabilities{}, HTTP: &acp2.MCPHTTPCapabilities{}, ACP: &acp2.MCPACPCapabilities{}}
	stdio := func(name, command string) acp2.MCPServer {
		return acp2.NewMCPServer(acp2.MCPServerStdio{Name: name, Command: acp2.AbsolutePath(command)})
	}
	var custom acp2.MCPServer
	if err := json.Unmarshal([]byte(`{"type":"_pipe","name":"p"}`), &custom); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		servers []acp2.MCPServer
		caps    *acp2.MCPCapabilities
		data    map[string]string // nil when the servers are accepted
	}{
		{"none", nil, nil, nil},
		{"each transport", []acp2.MCPServer{
			stdio("a", "/usr/bin/server"),
			acp2.NewMCPServer(acp2.MCPServerHTTP{Name: "b", URL: "https://example.com/mcp"}),
			acp2.NewMCPServer(acp2.MCPServerACP{Name: "c", ServerID: "id"}),
		}, all, nil},
		{"windows drive", []acp2.MCPServer{stdio("a", `C:\tools\server.exe`), stdio("b", "c:/tools/server.exe")}, all, nil},
		{"unc", []acp2.MCPServer{stdio("a", `\\host\share\server.exe`)}, all, nil},
		{"duplicate name", []acp2.MCPServer{stdio("a", "/x"), acp2.NewMCPServer(acp2.MCPServerACP{Name: "a", ServerID: "id"})}, all,
			map[string]string{"name": "a"}},
		{"no capabilities", []acp2.MCPServer{stdio("a", "/x")}, nil, map[string]string{"type": "stdio"}},
		{"unadvertised transport", []acp2.MCPServer{acp2.NewMCPServer(acp2.MCPServerHTTP{Name: "b", URL: "https://example.com/mcp"})},
			&acp2.MCPCapabilities{Stdio: &acp2.MCPStdioCapabilities{}}, map[string]string{"type": "http"}},
		{"custom transport", []acp2.MCPServer{custom}, all, map[string]string{"type": "_pipe"}},
		{"bare command", []acp2.MCPServer{stdio("a", "npx")}, all, map[string]string{"name": "a", "command": "npx"}},
		{"relative command", []acp2.MCPServer{stdio("a", "./server")}, all, map[string]string{"name": "a", "command": "./server"}},
		{"drive without separator", []acp2.MCPServer{stdio("a", "C:server.exe")}, all, map[string]string{"name": "a", "command": "C:server.exe"}},
		{"empty command", []acp2.MCPServer{stdio("a", "")}, all, map[string]string{"name": "a", "command": ""}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := acp2.CheckMCPServers(c.servers, c.caps)
			if c.data == nil {
				if err != nil {
					t.Fatalf("got %v, want the servers accepted", err)
				}
				return
			}
			if !acp.IsCode(err, acp.ErrorCodeInvalidParams) {
				t.Fatalf("got %v, want invalid params", err)
			}
			got, _ := err.(*acp.RequestError).Data.(map[string]string)
			if len(got) != len(c.data) {
				t.Fatalf("data = %v, want %v", got, c.data)
			}
			for k, v := range c.data {
				if got[k] != v {
					t.Fatalf("data = %v, want %v", got, c.data)
				}
			}
		})
	}
}
