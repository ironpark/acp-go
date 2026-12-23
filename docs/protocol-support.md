# Protocol Support

[README](../README.md) | [SDK guide](guide.md) | [한국어](protocol-support.ko.md)

This reference covers ACP v1 and preview v2, based on the
[pinned upstream revision](../schema/typescript/REVISION).
Interfaces belong to the corresponding `acp1` or `acp2` package.
`required` identifies methods on the base interface; `unstable` marks features that may change.

[Version comparison](#version-comparison) · [v1 agent](#agent-methods-client--agent) · [v1 client](#client-methods-agent--client) · [v2](#acp-v2-acp2-preview)

## Version Comparison

| Behavior | ACP v1 | ACP v2 (preview) |
| --- | --- | --- |
| Package | `acp1` | `acp2` |
| File and shell access | `fs/*`, `terminal/*` | Through MCP |
| Prompt response | Returns the turn result | Acknowledges message acceptance |
| Turn completion | Prompt response | Agent reports idle state |
| Prompt during a running turn | Rejected with `acp.ErrTurnInProgress` | Joins the running work |

The next two tables describe **ACP v1**.

## Agent methods (client → agent)

| Method | Go interface |
| --- | --- |
| `initialize`, `session/new`, `session/prompt`, `session/cancel` | `Agent` (required) |
| `authenticate` | `Authenticator` |
| `session/load` | `SessionLoader` |
| `session/list` | `SessionLister` |
| `session/delete` | `SessionDeleter` |
| `session/fork` | `SessionForker` (unstable) |
| `session/resume` | `SessionResumer` |
| `session/close` | `SessionCloser` |
| `session/archive`, `session/unarchive` | `SessionArchiver` (unstable) |
| `session/status` | `SessionStatusReader` (unstable) |
| `session/set_title` | `SessionTitleSetter` |
| `session/options` | `SessionOptionsReader` |
| `session/set_mode` | `SessionModeSetter` |
| `session/set_config_option` | `SessionConfigOptionSetter` |
| `providers/list`, `providers/set`, `providers/disable` | `ProviderManager` (unstable) |
| `logout` | `LogoutHandler` |
| `auth/status` | `AuthStatusReader` |
| `quota/status` | `QuotaStatusReader` (unstable) |
| `mcp/message` (notifications) | `MCPMessageHandler` (unstable) |

## Client methods (agent → client)

| Method | Go interface |
| --- | --- |
| `session/update`, `session/request_permission` | `Client` (required) |
| `fs/read_text_file` | `FileReader` |
| `fs/write_text_file` | `FileWriter` |
| `terminal/*` | `TerminalHandler` |
| `elicitation/create`, `elicitation/complete` | `ElicitationHandler` |
| `mcp/message` (requests) | `MCPProvider` (unstable) |
| `auth/status_update` | `AuthStatusListener` |
| `quota/status_update` | `QuotaStatusListener` (unstable) |

`$/cancel_request` is handled by the connection itself.

## ACP v2 (`acp2`, preview)

### Agent methods (client → agent)

| Method | Go interface |
| --- | --- |
| `initialize`, `session/new`, `session/list`, `session/resume`, `session/close`, `session/prompt`, `session/cancel` | `Agent` (required) |
| `auth/login`, `auth/logout` | `AuthHandler` |
| `session/delete` | `SessionDeleter` |
| `session/fork` | `SessionForker` (unstable) |
| `session/rewind` | `SessionRewinder` (unstable) |
| `session/archive`, `session/unarchive` | `SessionArchiver` (unstable) |
| `session/status` | `SessionStatusReader` (unstable) |
| `session/set_title` | `SessionTitleSetter` |
| `session/options` | `SessionOptionsReader` |
| `tool_call/cancel` | `ToolCallCanceller` (provided by `SessionManager`) |
| `terminal/cancel` | `TerminalCanceller` (provided by `SessionManager`) |
| `session/set_config_option` | `SessionConfigOptionSetter` |
| `providers/*` | `ProviderManager` (unstable) |
| `auth/status` | `AuthStatusReader` |
| `quota/status` | `QuotaStatusReader` (unstable) |
| `mcp/message` (notifications) | `MCPMessageHandler` (unstable) |

### Client methods (agent → client)

| Method | Go interface |
| --- | --- |
| `session/update`, `session/request_permission` | `Client` (required) |
| `mcp/message` (requests) | `MCPProvider` (unstable) |
| `elicitation/create`, `elicitation/complete` | `ElicitationHandler` |
| `auth/status_update` | `AuthStatusListener` |
| `quota/status_update` | `QuotaStatusListener` (unstable) |

### Turn behavior

v2 has no client-side `fs/*` or `terminal/*` methods — file and shell access go through MCP — so
`TerminalHandle` exists only in the v1 package. The agent reports the terminals it runs with
`terminal_update`, and the client may stop one with `terminal/cancel` or a tool call with
`tool_call/cancel` when that terminal or tool call advertises `capabilities.cancel`
(`acp2.WithCancellable` sets it on a tool call). An agent without `ToolCallCanceller` or
`TerminalCanceller` answers those requests with `-32601` (method not found); `SessionManager`
implements both and answers `-32002` for an unknown session and `-32602` for an untracked,
finished, or non-cancellable id. In v2 the prompt response only accepts the message;
a `Turn` reads the session's updates until the agent reports the idle state. Clients can pass an
`idempotencyKey` with `ClientSession.PromptWithKey` so retrying a prompt does not insert the user
message twice.

Overlapping prompts follow each version's rules on both sides. A v1 session runs one turn at a
time: `ClientSession.Prompt` and `SessionManager.RunTurn` (or `BeginTurn`) both refuse a second
prompt with `acp.ErrTurnInProgress` (`-32600`). In v2 a prompt may contribute to running work, and
`SessionManager.StartTurn` (or `JoinTurn`) hands the agent the running turn's context, reporting
running and idle around its work. On the client, `ClientSession.Prompt` returns `(MessageID, error)`
once the message is inserted, and a rejection is reported there only. An idle update reports that
the session's foreground work stopped, not that a given prompt was processed, so the session's
updates are queued apart from its prompts from the moment the `ClientSession` is created:
`ClientSession.UntilIdle` reads them up to the next idle update and `NextUpdate` one at a time.
`ClientSession.Close` closes the session and releases its queue.

Once a v2 prompt is accepted, its response cannot report a later failure. Work that fails ends the
turn idle with the `error` stop reason and a JSON-RPC error object: `SessionStream.IdleError`
sends it, `StartTurn` does so when its work returns an error or panics, and the client's
`Turn.Wait` (from `UntilIdle`) returns `acp2.StopReasonError` with that error as an `*acp.RequestError`, as a v1
prompt's error response would.

### Cancellation ordering

A `session/cancel` sent after a prompt always reaches that prompt's turn. `ClientSession.Prompt`
returns only once the prompt is queued, so a `Cancel` after it follows it on the wire, and a cancel
that arrives before the agent's handler starts its turn still starts that turn
cancelled with `acp.ErrTurnCancelled`.
