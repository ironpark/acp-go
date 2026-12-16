package facade

// V1 is the method table for the stable ACP v1 façade in acp1.
var V1 = &Spec{
	Package:    "acp1",
	Dir:        "acp1",
	SchemaPath: "github.com/ironpark/acp-go/schema/v1",
	Agent: []Group{
		{
			Interface: "Agent",
			Required:  true,
			Doc: `Agent is the set of methods every ACP agent must handle.

Everything beyond these four methods is optional and gated by a capability
the agent advertises from [Agent.Initialize]. Implement the matching optional
interface and the connection routes the method to it; when it is not
implemented the peer receives "method not found".

See protocol docs: [Agent](https://agentclientprotocol.com/protocol/overview#agent)`,
			Methods: []Method{
				{
					Wire: "initialize", Name: "Initialize", Params: "InitializeRequest", Response: "InitializeResponse", Via: "initialize", CallVia: "initialize",
					Doc: `Initialize negotiates the protocol version and exchanges capabilities.

See protocol docs: [Initialization](https://agentclientprotocol.com/protocol/initialization)`,
					CallDoc: `Initialize negotiates the protocol version and exchanges capabilities. It is
the first call on every connection. A zero ProtocolVersion, or nil params, sends
[ProtocolVersion].`,
				},
				{
					Wire: "session/new", Name: "NewSession", Params: "NewSessionRequest", Response: "NewSessionResponse",
					Doc: `NewSession creates a conversation session with its own context.

See protocol docs: [Session Setup](https://agentclientprotocol.com/protocol/session-setup)`,
					CallDoc: `NewSession creates a session. It may fail with an auth-required error.`,
				},
				{
					Wire: "session/prompt", Name: "Prompt", Params: "PromptRequest", Response: "PromptResponse", Untimed: true,
					Doc: `Prompt runs one prompt turn and returns once it stops.

See protocol docs: [Prompt Turn](https://agentclientprotocol.com/protocol/prompt-turn)`,
					CallDoc: `Prompt runs one prompt turn and returns once the agent stops.

Cancelling ctx cancels the JSON-RPC request; to cancel the turn itself with
the protocol's own semantics, send [ClientSideConnection.CancelSession].

See protocol docs: [Prompt Turn](https://agentclientprotocol.com/protocol/prompt-turn)`,
				},
				{
					Wire: "session/cancel", Name: "CancelSession", Params: "CancelNotification",
					Doc: `CancelSession is a notification asking the agent to abort the current turn.
The pending Prompt call should return with StopReasonCancelled.

See protocol docs: [Cancellation](https://agentclientprotocol.com/protocol/prompt-turn#cancellation)`,
					CallDoc: `CancelSession asks the agent to end the current turn. The pending Prompt call
returns with the cancelled stop reason.

See protocol docs: [Cancellation](https://agentclientprotocol.com/protocol/prompt-turn#cancellation)`,
				},
			},
		},
		{
			Interface:    "Authenticator",
			NoCapability: true,
			Doc: `Authenticator handles authenticate. Implement it when the agent lists
` + "`authMethods`" + ` in its Initialize response; an agent that needs no
credentials leaves it out and the method answers "method not found".

See protocol docs: [Authentication](https://agentclientprotocol.com/protocol/authentication)`,
			Methods: []Method{{
				Wire: "authenticate", Name: "Authenticate", Params: "AuthenticateRequest", Response: "AuthenticateResponse",
				CallDoc: `Authenticate authenticates with one of the methods the agent advertised.`,
			}},
		},
		{
			Interface:  "SessionLoader",
			Capability: "loadSession",
			Doc: `SessionLoader handles session/load. Loading replays the conversation,
which only the agent knows, so [SessionManager] leaves it to the agent;
[SessionManager.Lookup] finds the session to replay.`,
			Methods: []Method{{
				Wire: "session/load", Name: "LoadSession", Params: "LoadSessionRequest", Response: "LoadSessionResponse",
				CallDoc: `LoadSession resumes a session and replays its history as notifications.
Requires the agent's ` + "`loadSession`" + ` capability.`,
			}},
		},
		{
			Interface:  "SessionLister",
			Capability: "sessionCapabilities.list",
			Doc:        `SessionLister handles session/list.`,
			Methods: []Method{{
				Wire: "session/list", Name: "ListSessions", Params: "ListSessionsRequest", Response: "ListSessionsResponse",
				CallDoc: `ListSessions lists sessions, optionally filtered and paginated.`,
			}},
		},
		{
			Interface:  "SessionDeleter",
			Capability: "sessionCapabilities.delete",
			Doc:        `SessionDeleter handles session/delete.`,
			Methods: []Method{{
				Wire: "session/delete", Name: "DeleteSession", Params: "DeleteSessionRequest", Response: "DeleteSessionResponse",
				CallDoc: `DeleteSession deletes a session and its stored history.`,
			}},
		},
		{
			Interface:    "SessionForker",
			Capability:   "sessionCapabilities.fork",
			Experimental: true,
			Doc: `SessionForker handles session/fork.

With a cursorId, the new session's history is the source session's history
before that session cursor. Refuse with [acp.InvalidParams] a cursorId the agent
did not announce on the source session, no longer accepts, or whose
capabilities do not include fork; do not fork at another position then.
Without a cursorId the agent picks the position: fork at the latest one it
can, and do not refuse the request only because it has no cursorId. The
agent may refuse it while a prompt turn runs on the source session.

To a client that advertises session.cursors, announce a cursor for the end
of the session, with capabilities.fork and anchored after its last entity,
each time a prompt turn ends (before the session/prompt response) and at the
end of a replay. The new session inherits none of the source's cursors, and
the response carries none of the copied history: a client that shows it
calls session/load, so an agent that advertises fork also advertises
loadSession.`,
			Methods: []Method{{
				Wire: "session/fork", Name: "ForkSession", Params: "ForkSessionRequest", Response: "ForkSessionResponse",
				CallDoc: `ForkSession branches a session so work continues without touching the
original history.`,
			}},
		},
		{
			Interface:    "SessionRewinder",
			NoCapability: true,
			Experimental: true,
			Doc: `SessionRewinder handles session/rewind. No agent capability advertises it:
each session cursor the client may rewind to carries capabilities.rewind,
which the agent advertises, along with the session_rewound update, only to a
client that advertises session.rewind.

Remove the session's history after the position of the cursor cursorId
names; the session keeps its id and the history before it. A rewind starts
no work and does not restore files. Refuse with [acp.InvalidParams] a
cursorId the agent did not announce on the session, no longer accepts, or
whose capabilities do not include rewind. When a prompt turn runs on
the session, cancel it as session/cancel would, then rewind, and stop
background work the removed history started.

Send session_rewound before the response, on every connection where the
session is active. It invalidates the cursor it names and every cursor
anchored to a removed entity; send no cursor_update for them and no update
for a removed entity. A rewind the agent starts on its own, such as for an
undo command, sends the same update; avoid one for a client without
session.rewind.`,
			Methods: []Method{{
				Wire: "session/rewind", Name: "RewindSession", Params: "RewindSessionRequest", Response: "RewindSessionResponse",
				CallDoc: `RewindSession removes a session's history after a session cursor that
advertises capabilities.rewind. The session_rewound update arrives before
the response.`,
			}},
		},
		{
			Interface:  "SessionResumer",
			Capability: "sessionCapabilities.resume",
			Doc: `SessionResumer handles session/resume, continuing a session without
replaying its history.`,
			Methods: []Method{{
				Wire: "session/resume", Name: "ResumeSession", Params: "ResumeSessionRequest", Response: "ResumeSessionResponse",
				CallDoc: `ResumeSession continues a session without replaying its history.`,
			}},
		},
		{
			Interface:  "SessionCloser",
			Capability: "sessionCapabilities.close",
			Doc:        `SessionCloser handles session/close.`,
			Methods: []Method{{
				Wire: "session/close", Name: "CloseSession", Params: "CloseSessionRequest", Response: "CloseSessionResponse",
				CallDoc: `CloseSession cancels any ongoing work and frees the session's resources.`,
			}},
		},
		{
			Interface:    "SessionArchiver",
			Capability:   "sessionCapabilities.archive",
			Experimental: true,
			Doc: `SessionArchiver handles session/archive and session/unarchive. An agent
that advertises it also supports the archived filter on session/list and
reports SessionInfo.Archived for every listed session, and must advertise sessionCapabilities.list.
Archive state persists across connections; archiving a loaded session first
cancels its work and frees it as session/close does. Archiving an archived
session, or unarchiving one that is not, succeeds.`,
			Methods: []Method{
				{Wire: "session/archive", Name: "ArchiveSession", Params: "ArchiveSessionRequest", Response: "ArchiveSessionResponse",
					CallDoc: `ArchiveSession hides a session from session/list's default view, closing it
first if it is loaded.`},
				{Wire: "session/unarchive", Name: "UnarchiveSession", Params: "UnarchiveSessionRequest", Response: "UnarchiveSessionResponse",
					CallDoc: `UnarchiveSession restores an archived session. It does not load or resume it.`},
			},
		},
		{
			Interface:    "SessionStatusReader",
			Capability:   "sessionCapabilities.status",
			Experimental: true,
			Doc: `SessionStatusReader handles session/status, which reports whether the agent
holds a session in memory (open) or only in storage (saved).`,
			Methods: []Method{{
				Wire: "session/status", Name: "GetSessionStatus", Params: "SessionStatusRequest", Response: "SessionStatusResponse",
				CallDoc: `GetSessionStatus reports whether the agent holds a session in memory. The
answer is a snapshot; treat a status you do not recognize as saved.`,
			}},
		},
		{
			Interface:    "SessionOptionsReader",
			Capability:   "sessionCapabilities.options",
			Experimental: true,
			Doc: `SessionOptionsReader handles session/options, which reports the config
options a session would start with, without creating or resuming one. It
must not send session updates, list the session or change an existing one.
With a session id it answers what session/load or session/resume would for that
session, and an unknown session is refused with [acp.SessionNotFound]. An
agent that advertises it also accepts the initial config option values a
client sends on session setup requests.`,
			Methods: []Method{{
				Wire: "session/options", Name: "GetSessionOptions", Params: "SessionOptionsRequest", Response: "SessionOptionsResponse",
				CallDoc: `GetSessionOptions asks which config options a session would start with,
without creating or resuming one. The answer is a snapshot; the session
setup response has the options the session actually starts with.`,
			}},
		},
		{
			Interface:  "SessionTitleSetter",
			Capability: "sessionCapabilities.title",
			Doc: `SessionTitleSetter handles session/set_title. Agents report titles through
session/list and session_info_update without it; it lets the client set one.

The session does not have to be active on the connection, so a client can
rename one it found through session/list; refuse a session that does not
exist with [acp.SessionNotFound]. Answer once the title is stored, with the
title stored, which may be normalized, for example trimmed or truncated.
Refuse a title the agent does not accept with [acp.InvalidParams] and a
message saying why; a title empty after normalization is always refused.
After a successful answer, do not replace the title with a generated one,
and drop one being generated. The request may arrive during a turn and does
not affect it.`,
			Methods: []Method{{
				Wire: "session/set_title", Name: "SetSessionTitle", Params: "SetSessionTitleRequest", Response: "SetSessionTitleResponse",
				CallDoc: `SetSessionTitle renames a session. The response carries the title the agent
stored, which may be normalized; display that one.`,
			}},
		},
		{
			Interface:  "AuthStatusReader",
			Capability: "auth.status",
			Doc: `AuthStatusReader handles auth/status. An agent that advertises it may also
send the auth/status_update notification whenever the status changes.

A client may send auth/status at any time after initialize. Answering must
not change agent state and must not fail with [acp.AuthRequired]. When a
check would take long, answer [AuthStateUnknown] and send auth/status_update
once it completes.`,
			Methods: []Method{{
				Wire: "auth/status", Name: "GetAuthStatus", Params: "AuthStatusRequest", Response: "AuthStatusResponse", CallVia: "getAuthStatus",
				CallDoc: `GetAuthStatus reports whether the agent can start sessions without the user
signing in first, and the accounts it has configured.
[ClientSideConnection.AuthStatus] keeps the answer.`,
			}},
		},
		{
			Interface:    "QuotaStatusReader",
			Capability:   "quota",
			Experimental: true,
			Doc: `QuotaStatusReader handles quota/status. An agent that advertises it may also
send the quota/status_update notification whenever its quota data changes.

Answer with every quota pool the agent knows about, in display order, or an
empty Pools when it has none. The snapshot must be at least as recent as the
last quota/status_update sent on the connection. Report only what the
provider reports; never make up a value.`,
			Methods: []Method{{
				Wire: "quota/status", Name: "GetQuotaStatus", Params: "QuotaStatusRequest", Response: "QuotaStatusResponse", CallVia: "getQuotaStatus",
				CallDoc: `GetQuotaStatus asks for a snapshot of every quota pool the agent knows about
for the accounts it uses. It names no session, so it may be sent at any time
after initialize. [ClientSideConnection.QuotaStatus] keeps the answer.`,
			}},
		},
		{
			Interface:    "SessionModeSetter",
			NoCapability: true,
			Doc: `SessionModeSetter handles session/set_mode.

See protocol docs: [Session Modes](https://agentclientprotocol.com/protocol/session-modes)`,
			Methods: []Method{{
				Wire: "session/set_mode", Name: "SetSessionMode", Params: "SetSessionModeRequest", Response: "SetSessionModeResponse",
				CallDoc: `SetSessionMode switches the session between the agent's advertised modes.`,
			}},
		},
		{
			Interface:    "SessionConfigOptionSetter",
			NoCapability: true,
			Doc: `SessionConfigOptionSetter handles session/set_config_option. The response
carries every option and its current value, since changing one option may
change the others.`,
			Methods: []Method{{
				Wire: "session/set_config_option", Name: "SetSessionConfigOption", Params: "SetSessionConfigOptionRequest", Response: "SetSessionConfigOptionResponse",
				CallDoc: `SetSessionConfigOption sets one configuration option. The response returns
every option, since one change may affect the others.`,
			}},
		},
		{
			Interface:    "ProviderManager",
			Capability:   "providers",
			Experimental: true,
			Doc:          `ProviderManager handles the providers/* methods.`,
			Methods: []Method{
				{Wire: "providers/list", Name: "ListProviders", Params: "ListProvidersRequest", Response: "ListProvidersResponse",
					CallDoc: "ListProviders lists the model providers the agent can use."},
				{Wire: "providers/set", Name: "SetProvider", Params: "SetProviderRequest", Response: "SetProviderResponse",
					CallDoc: "SetProvider configures one provider."},
				{Wire: "providers/disable", Name: "DisableProvider", Params: "DisableProviderRequest", Response: "DisableProviderResponse",
					CallDoc: "DisableProvider turns one provider off."},
			},
		},
		{
			Interface:  "LogoutHandler",
			Capability: "auth.logout",
			Doc:        `LogoutHandler handles the logout method, clearing stored credentials.`,
			Methods: []Method{{
				Wire: "logout", Name: "Logout", Params: "LogoutRequest", Response: "LogoutResponse",
				CallDoc: `Logout clears the credentials the agent holds.`,
			}},
		},
		{
			Interface:    "MCPMessageHandler",
			Capability:   "mcpCapabilities.acp",
			Experimental: true,
			Doc: `MCPMessageHandler receives the request-scoped MCP notifications, such as
progress, that an MCP server the client provides sends over mcp/message
while it works on a request the agent made.

MCP-over-ACP is an RFD-stage draft; the wire format may still change.`,
			Methods: []Method{
				{Wire: "mcp/message", Name: "NotifyMCP", Params: "MessageMCPNotification",
					CallDoc: `NotifyMCP sends the agent a notification belonging to one of its MCP requests.`},
			},
		},
	},
	Client: []Group{
		{
			Interface: "Client",
			Required:  true,
			Doc: `Client is the set of methods every ACP client must handle.

File system, terminal and elicitation support are optional; implement the
matching interface and advertise the capability from
` + "`InitializeRequest.ClientCapabilities`" + `.

See protocol docs: [Client](https://agentclientprotocol.com/protocol/overview#client)`,
			Methods: []Method{
				{
					Wire: "session/update", Name: "SessionUpdate", Params: "SessionNotification", Via: "sessionUpdate",
					Doc: `SessionUpdate is a notification streaming turn progress to the user.

Notifications are handled one at a time, in order, off the loop that reads
the connection, so a slow handler holds back neither the agent's messages
nor $/cancel_request. Updates stay ahead of the prompt response, and a
request from the agent is handled only after the updates sent before it.
A handler may call the agent and wait for the answer, unless answering needs
a request back to the client: that request waits for the handler to return.
Hand such calls to a goroutine.

See protocol docs: [Agent Reports Output](https://agentclientprotocol.com/protocol/prompt-turn#3-agent-reports-output)`,
					CallDoc: `SessionUpdate streams turn progress to the client.`,
				},
				{
					Wire: "session/request_permission", Name: "RequestPermission", Params: "RequestPermissionRequest", Response: "RequestPermissionResponse", Untimed: true,
					Doc: `RequestPermission asks the user to authorize a tool call.

When the turn is cancelled the client MUST answer with the cancelled
outcome rather than leaving the request pending.

See protocol docs: [Requesting Permission](https://agentclientprotocol.com/protocol/tool-calls#requesting-permission)`,
					CallDoc: `RequestPermission asks the user to authorize a tool call.`,
				},
			},
		},
		{
			Interface:  "FileReader",
			Capability: "fs.readTextFile",
			Doc:        `FileReader handles fs/read_text_file.`,
			Methods: []Method{{
				Wire: "fs/read_text_file", Name: "ReadTextFile", Params: "ReadTextFileRequest", Response: "ReadTextFileResponse",
				CallDoc: `ReadTextFile reads a text file through the client. Requires the client's
` + "`fs.readTextFile`" + ` capability.`,
			}},
		},
		{
			Interface:  "FileWriter",
			Capability: "fs.writeTextFile",
			Doc:        `FileWriter handles fs/write_text_file.`,
			Methods: []Method{{
				Wire: "fs/write_text_file", Name: "WriteTextFile", Params: "WriteTextFileRequest", Response: "WriteTextFileResponse",
				CallDoc: `WriteTextFile writes a text file through the client. Requires the client's
` + "`fs.writeTextFile`" + ` capability.`,
			}},
		},
		{
			Interface:  "TerminalHandler",
			Capability: "terminal",
			Doc: `TerminalHandler handles every terminal/* method; one capability covers all
five.

See protocol docs: [Terminals](https://agentclientprotocol.com/protocol/terminals)`,
			Methods: []Method{
				{Wire: "terminal/create", Name: "CreateTerminal", Params: "CreateTerminalRequest", Response: "CreateTerminalResponse",
					CallDoc: `CreateTerminal starts a command in a client-managed terminal. Requires the
client's ` + "`terminal`" + ` capability. [AgentSideConnection.NewTerminal] also returns
a handle bound to the new terminal.`},
				{Wire: "terminal/output", Name: "TerminalOutput", Params: "TerminalOutputRequest", Response: "TerminalOutputResponse",
					CallDoc: `TerminalOutput returns a terminal's output so far without waiting for exit.`},
				{Wire: "terminal/release", Name: "ReleaseTerminal", Params: "ReleaseTerminalRequest", Response: "ReleaseTerminalResponse",
					CallDoc: `ReleaseTerminal kills the command if needed and frees the terminal.`},
				{Wire: "terminal/wait_for_exit", Name: "WaitForTerminalExit", Params: "WaitForTerminalExitRequest", Response: "WaitForTerminalExitResponse",
					CallDoc: `WaitForTerminalExit blocks until the terminal's command exits.`},
				{Wire: "terminal/kill", Name: "KillTerminal", Params: "KillTerminalRequest", Response: "KillTerminalResponse",
					CallDoc: `KillTerminal kills the command but keeps the terminal id valid.`},
			},
		},
		{
			Interface:    "MCPProvider",
			NoCapability: true,
			Experimental: true,
			Doc: `MCPProvider serves the MCP servers the client lists with the "acp"
transport in session/new. Each mcp/message request is one MCP operation for
the server its serverId names, identified by its own requestId; there is no
MCP connection or initialization handshake.

MCP-over-ACP is an RFD-stage draft; the wire format may still change.`,
			Methods: []Method{
				{Wire: "mcp/message", Name: "MessageMCP", Params: "MessageMCPRequest", Response: "MessageMCPResponse",
					CallDoc: `MessageMCP sends one MCP request to a server the client provides and returns
its outcome: the MCP result, or the MCP error, which is not an ACP error.`},
			},
		},
		{
			Interface:    "AuthStatusListener",
			NoCapability: true,
			Doc: `AuthStatusListener receives auth/status_update, which an agent advertising
auth.status sends when its authentication status changes.

Each notification is a complete snapshot that replaces the status held for
the whole connection. Treat a state you do not recognize as
[AuthStateUnknown]. Accounts are for display only: do not decide from them
whether to sign in, and do not log their names, emails or organizations.`,
			Methods: []Method{{
				Wire: "auth/status_update", Name: "AuthStatusUpdate", Params: "AuthStatusUpdateNotification", Via: "authStatusUpdate",
				CallDoc: `AuthStatusUpdate tells the client the agent's authentication status changed.
Send it only when the status differs from the last one sent on the connection.`,
			}},
		},
		{
			Interface:    "QuotaStatusListener",
			NoCapability: true,
			Experimental: true,
			Doc: `QuotaStatusListener receives quota/status_update, which an agent advertising
quota sends when the quota data it holds changes.

Each notification is a complete snapshot that replaces the one held for the
whole connection; a pool or meter missing from it no longer applies. Agents
never replay it, so call quota/status on a new connection.`,
			Methods: []Method{{
				Wire: "quota/status_update", Name: "QuotaStatusUpdate", Params: "QuotaStatusUpdateNotification", Via: "quotaStatusUpdate",
				CallDoc: `QuotaStatusUpdate sends the client a full quota snapshot. It may be sent at
any time after initialize; do not repeat the last snapshot sent on the
connection.`,
			}},
		},
		{
			Interface:  "ElicitationHandler",
			Capability: "elicitation",
			Doc: `ElicitationHandler handles elicitation/create and the elicitation/complete
notification.`,
			Methods: elicitationMethods("elicitation"),
		},
	},
}

// elicitationMethods takes the capability path, which differs between versions.
func elicitationMethods(capability string) []Method {
	return []Method{
		{Wire: "elicitation/create", Name: "CreateElicitation", Params: "CreateElicitationRequest", Response: "CreateElicitationResponse", Untimed: true,
			CallDoc: `CreateElicitation asks the client to collect input from the user. Requires
the client's ` + "`" + capability + "`" + ` capability.`},
		{Wire: "elicitation/complete", Name: "CompleteElicitation", Params: "CompleteElicitationNotification",
			CallDoc: `CompleteElicitation tells the client an elicitation no longer needs an answer.`},
	}
}
