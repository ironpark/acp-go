package facade

// V2 is the method table for the ACP v2 (preview) façade in acp2.
//
// Which methods are required is this table's call: the upstream v2 SDK
// registers handlers per method and enforces nothing. The split keeps the
// same shape as v1 — the methods every agent or client needs to hold a
// conversation are required, everything gated by a capability is optional.
var V2 = &Spec{
	Package:       "acp2",
	CapabilityDoc: "capabilities.",
	Dir:           "acp2",
	SchemaPath:    "github.com/ironpark/acp-go/schema/v2",
	Agent: []Group{
		{
			Interface:  "Agent",
			Capability: "session",
			Required:   true,
			Doc: `Agent is the set of methods every ACP v2 agent must handle: the baseline
session methods the session capability advertises, which v2 requires
together. Embedding a [SessionManager] provides the session lifecycle ones.
Implement the optional interfaces for the rest; unimplemented methods are
answered with "method not found".`,
			Methods: []Method{
				{
					Wire: "initialize", Name: "Initialize", Params: "InitializeRequest", Response: "InitializeResponse", Via: "initialize", CallVia: "initialize",
					Doc: `Initialize negotiates the protocol version and exchanges capabilities.`,
					CallDoc: `Initialize negotiates the protocol version and exchanges capabilities. It is
the first call on every connection. A zero ProtocolVersion, or nil params, sends
[ProtocolVersion]. An agent that only speaks v1 answers
with ProtocolVersion 1 and a v1-shaped response; reconnect with the v1
package in that case.`,
				},
				{
					Wire: "session/new", Name: "NewSession", Params: "NewSessionRequest", Response: "NewSessionResponse",
					Doc:     `NewSession creates a conversation session with its own context.`,
					CallDoc: `NewSession creates a session. It may fail with an auth-required error.`,
				},
				{
					Wire: "session/list", Name: "ListSessions", Params: "ListSessionsRequest", Response: "ListSessionsResponse",
					Doc:     `ListSessions lists the agent's sessions, optionally filtered and paginated.`,
					CallDoc: `ListSessions lists sessions, optionally filtered and paginated.`,
				},
				{
					Wire: "session/resume", Name: "ResumeSession", Params: "ResumeSessionRequest", Response: "ResumeSessionResponse",
					Doc: `ResumeSession continues a session. v2 has no session/load: when the
request's ReplayFrom asks for it, the agent replays the history it retains
before answering.`,
					CallDoc: `ResumeSession continues a session, replaying its history first when
ReplayFrom asks for it.`,
				},
				{
					Wire: "session/close", Name: "CloseSession", Params: "CloseSessionRequest", Response: "CloseSessionResponse",
					Doc: `CloseSession cancels the session's ongoing work, as session/cancel does,
and frees the resources it holds on this connection.`,
					CallDoc: `CloseSession cancels any ongoing work and frees the session's resources.`,
				},
				{
					Wire: "session/prompt", Name: "Prompt", Params: "PromptRequest", Response: "PromptResponse",
					Doc: `Prompt accepts a user message into the session, starting foreground work
or contributing to the work already running, and returns once the message
is accepted. The work reports running and idle with state updates.`,
					CallDoc: `Prompt sends a user message and returns once the agent accepts it; the
work it starts ends when the agent reports idle. [ClientSession.Prompt]
follows the turn.`,
				},
				{
					Wire: "session/cancel", Name: "CancelSession", Params: "CancelSessionNotification",
					Doc: `CancelSession is a notification asking the agent to stop the session's
foreground work, which then reports idle with the cancelled stop reason.`,
					CallDoc: `CancelSession asks the agent to stop the session's foreground work.`,
				},
			},
		},
		{
			Interface:    "AuthHandler",
			NoCapability: true,
			Doc: `AuthHandler handles auth/login and auth/logout. A non-empty authMethods
list in the Initialize response advertises them; no capability does.`,
			Methods: []Method{
				{Wire: "auth/login", Name: "Login", Params: "LoginAuthRequest", Response: "LoginAuthResponse",
					CallDoc: `Login authenticates with one of the methods the agent advertised.`},
				{Wire: "auth/logout", Name: "Logout", Params: "LogoutAuthRequest", Response: "LogoutAuthResponse",
					CallDoc: `Logout clears the credentials the agent holds.`},
			},
		},
		{
			Interface:  "SessionDeleter",
			Capability: "session.delete",
			Doc:        `SessionDeleter handles session/delete.`,
			Methods: []Method{{
				Wire: "session/delete", Name: "DeleteSession", Params: "DeleteSessionRequest", Response: "DeleteSessionResponse",
				CallDoc: `DeleteSession deletes a session and its stored history.`,
			}},
		},
		{
			Interface:    "SessionForker",
			Capability:   "session.fork",
			Experimental: true,
			Doc: `SessionForker handles session/fork.

With a cursorId, the new session's history is the source session's history
before that session cursor. Refuse with [acp.InvalidParams] a cursorId the agent
did not announce on the source session, no longer accepts, or whose
capabilities do not include fork; do not fork at another position then.
Without a cursorId the agent picks the position: fork at the latest one it
can, and do not refuse the request only because it has no cursorId, or
because the source session is not active on the connection; refuse one that
does not exist with [acp.SessionNotFound]. The agent may refuse it while
foreground work runs on the source session.

Announce a cursor for the end of the session, with capabilities.fork and
anchored after its last entity, each time foreground work ends (before the
state_update that reports idle) and at the end of a replay. The new session
inherits none of the source's cursors or prompt idempotency keys and starts
with no background work. The response carries none of the copied history: a
client that shows it calls session/resume with replayFrom.`,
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
whose capabilities do not include rewind. When foreground work runs on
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
			Interface:    "ToolCallCanceller",
			NoCapability: true,
			Doc: `ToolCallCanceller handles tool_call/cancel. Each tool call advertises
whether it can be cancelled in its own capabilities.cancel; there is no
connection-wide capability. Answer once the cancellation is accepted and
confirm it with a tool_call_update to a final status. Reject an unknown or
inactive session with [acp.SessionNotFound] (-32002), and an unknown,
final or uncancellable tool call with an invalid-params error (-32602).
An agent that does not implement this interface answers method not found (-32601).

See protocol docs: [Cancelling Tool Calls](https://agentclientprotocol.com/protocol/v2/draft/tool-calls#cancelling-tool-calls)`,
			Methods: []Method{{
				Wire: "tool_call/cancel", Name: "CancelToolCall", Params: "CancelToolCallRequest", Response: "CancelToolCallResponse",
				CallDoc: `CancelToolCall asks the agent to cancel one tool call that advertises
capabilities.cancel. The response means the cancellation was accepted; the
final tool_call_update confirms it.`,
			}},
		},
		{
			Interface:    "TerminalCanceller",
			NoCapability: true,
			Doc: `TerminalCanceller handles terminal/cancel. Each terminal advertises whether
it can be cancelled in its own capabilities.cancel. Answer once the
cancellation is accepted and confirm it with a terminal_update that sets
exitStatus. Cancelling stops the process but does not release the terminal.
Reject an unknown or inactive session with [acp.SessionNotFound] (-32002),
and an unknown, exited or uncancellable terminal with an invalid-params
error (-32602). An agent that does not implement this interface answers
method not found (-32601).

See protocol docs: [Cancelling Terminals](https://agentclientprotocol.com/protocol/v2/draft/tool-calls#cancelling-terminals)`,
			Methods: []Method{{
				Wire: "terminal/cancel", Name: "CancelTerminal", Params: "CancelTerminalRequest", Response: "CancelTerminalResponse",
				CallDoc: `CancelTerminal asks the agent to stop one terminal that advertises
capabilities.cancel. The terminal_update that sets exitStatus confirms it.`,
			}},
		},
		{
			Interface:    "SessionArchiver",
			Capability:   "session.archive",
			Experimental: true,
			Doc: `SessionArchiver handles session/archive and session/unarchive. An agent
that advertises it also supports the archived filter on session/list and
reports SessionInfo.Archived for every listed session.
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
			Capability:   "session.status",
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
			Interface:  "SessionOptionsReader",
			Capability: "session.options",
			Doc: `SessionOptionsReader handles session/options, which reports the config
options a session would start with, without creating or resuming one. It
must not send session updates, list the session or change an existing one,
and should not connect to MCP servers.
With a session id it answers what session/resume would for that
session, which does not have to be active on the connection; an unknown
session is refused with [acp.SessionNotFound].

An agent that advertises it also accepts the initial config option values a
client sends in ConfigOptions of a session setup request. Refuse a malformed
entry, a repeated configId or a value type the agent does not support with
[acp.InvalidParams], even for an unknown configId. Apply the others in order,
ignoring one with an unknown configId, another option's type or a value the
option does not accept, and return the values the session actually has.`,
			Methods: []Method{{
				Wire: "session/options", Name: "GetSessionOptions", Params: "SessionOptionsRequest", Response: "SessionOptionsResponse",
				CallDoc: `GetSessionOptions asks which config options a session would start with,
without creating or resuming one. The answer is a snapshot; the session
setup response has the options the session actually starts with.`,
			}},
		},
		{
			Interface:  "SessionTitleSetter",
			Capability: "session.title",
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
			Interface:    "MCPMessageHandler",
			Capability:   "session.mcp.acp",
			Experimental: true,
			Doc: `MCPMessageHandler receives the request-scoped MCP notifications, such as
progress, that an MCP server the client provides sends over mcp/message
while it works on a request the agent made.`,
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
			Doc: `Client is the set of methods every ACP v2 client must handle. MCP and
elicitation support are optional; implement the matching interface and
advertise the capability from ` + "`InitializeRequest.Capabilities`" + `.`,
			Methods: []Method{
				{
					Wire: "session/update", Name: "SessionUpdate", Params: "UpdateSessionNotification", Via: "sessionUpdate",
					Doc: `SessionUpdate is a notification streaming turn progress to the user.

Notifications are handled one at a time, in order, off the loop that reads
the connection, so a slow handler holds back neither the agent's messages
nor $/cancel_request. Updates stay ahead of the prompt response, and a
request from the agent is handled only after the updates sent before it.
A handler may call the agent and wait for the answer, unless answering needs
a request back to the client: that request waits for the handler to return.
Hand such calls to a goroutine.`,
					CallDoc: `SessionUpdate streams turn progress to the client.`,
				},
				{
					Wire: "session/request_permission", Name: "RequestPermission", Params: "RequestPermissionRequest", Response: "RequestPermissionResponse", Untimed: true,
					Doc: `RequestPermission asks the user to authorize a tool call. When the turn
is cancelled the client MUST answer with the cancelled outcome rather
than leaving the request pending.`,
					CallDoc: `RequestPermission asks the user to authorize a tool call.`,
				},
			},
		},
		{
			Interface:    "MCPProvider",
			NoCapability: true,
			Experimental: true,
			Doc: `MCPProvider serves the MCP servers the client lists with the "acp"
transport in session setup. Each mcp/message request is one MCP operation for
the server its serverId names, identified by its own requestId; there is no
MCP connection or initialization handshake. In v2 this replaces the v1 fs/*
and terminal/* methods.`,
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
			Methods: elicitationMethods("capabilities.elicitation"),
		},
	},
}
