# Changelog

All notable changes to this module are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Unstable areas
(`acpmcp`, MCP-over-ACP, providers) may change in any release.

## [Unreleased]

### Changed

- `acpmcp` requires `github.com/ironpark/acp-go v0.10.0` and is tagged `acpmcp/v0.4.0`. Its own API
  is unchanged.

## [0.10.0] - 2026-12-24

### Schema

- Pinned the TypeScript SDK at `8eb76ba` (2.16.0). The ACP schema moves to **v1.39.1**, and v2 to
  **2.0.0-beta.9**.
- **Stabilized upstream:** `session/options`, its capability and the initial `configOptions` of the
  session setup requests, in both versions. `SessionOptionsReader` loses the `Experimental:` note,
  and its docs state which entries an agent refuses and which it ignores.
- **Token usage (unstable):** the `token_usage` session update, `CumulativeUsage`, `ModelUsage`,
  and `cumulativeUsage` on `usage_update`, an `optional.Value` since absent and null differ. v1
  has the client `session.tokenUsage` capability; an agent sends `token_usage` only to a client
  that advertises it.
- Reference fixtures gain 53 cases for token usage and the removed members, checked against Zod
  4.6.7 together with the existing ones, of which only those for v1 rewind changed; the evaluator
  snapshots are rewritten.

### Breaking

- **v1 session rewind is gone**, as upstream made it v2-only: `acp1.SessionRewinder`,
  `ClientSession.Rewind`, `SessionStream.SendRewound`, the `session_rewound` update and the
  `rewind` capabilities. `acp2` keeps them, and v1 keeps session cursors and forking at one.
- `acp1.PromptResponse.Usage` and the `Usage` of every `IdleStateUpdate` variant, in both versions,
  are gone. Report tokens with `SessionStream.SendTokenUsage` or `cumulativeUsage` instead.
- `Usage.InputTokens` and `Usage.OutputTokens` are pointers: only `TotalTokens` is required.

### Added

- `acp1`/`acp2`: `SessionStream.SendTokenUsage` reports the tokens of one completed model call.

### Fixed

- **`acp2` refuses a request whose id is null, fractional or not a string or number** with `-32600`
  and a null id, as v2 requires, instead of serving it. `router` does the same for an `initialize`
  that selects v2, and the HTTP server returns that error as the reply to the POST. v1, which
  allows a null id, is unchanged.
- `acphttp.ClientTransport` delivers the agent's error when a server rejects `initialize` without
  creating a connection, and stays open so `initialize` can be sent again (upstream #412). It
  failed with a missing `Acp-Connection-Id` header.
- The v2 `SessionManager` refuses a relative `cwd` in `session/list` with `-32602`.
- The protocol support tables list `quota/status`, `quota/status_update` and v2's
  `session/rewind`, and no longer call stable methods unstable.

### Changed

- `acpmcp` requires `github.com/ironpark/acp-go v0.9.0` and is tagged `acpmcp/v0.3.0`, carrying
  `WithMaxActiveRequests` and the ACP error codes listed under 0.9.0. It names
  `acp.ErrorCodeOverloaded` instead of spelling `-32004` out.

## [0.9.0] - 2026-12-17

### Schema

- Pinned the TypeScript SDK at `757d4ab` (2.15.0). The ACP schema moves to **v1.38.0**, and v2 to
  **2.0.0-beta.7**.
- **Stabilized upstream:** authentication status (`auth/status`, `auth/status_update`, the
  `auth.status` capability), session titles (`session/set_title` and its capability) and the
  `speed` config option category, in both versions. `AuthStatusReader`, `AuthStatusListener` and
  `SessionTitleSetter` lose the `Experimental:` note, and their docs state the stable rules.
- **Quota (unstable):** `quota/status`, the `quota/status_update` notification, the agent `quota`
  capability, quota pools with an optional `url`, and the `-32003` (Quota exceeded) error, whose
  data in v2 is `QuotaExceededErrorData`.
- **Session rewind (unstable):** `session/rewind`, the `session_rewound` session update, the
  `rewind` capability on session cursors and the client `session.rewind` capability.
- **`-32004` (Overloaded, unstable)**, which MCP-over-ACP now uses for a capacity limit.
- v2 `ErrorData` is validated as any value, as the Rust schema keeps `Error.data` raw: custom error
  data such as `{"errorKind":"rate_limit"}` and keys beside a defined shape are no longer dropped
  by validated decoding.
- Fork and set-title handler docs follow upstream's rules: the end-of-session fork cursor, a fork
  response carries none of the copied history, and a title set by the client is not replaced.
- Reference fixtures gain 53 cases for quota, rewind, error data and usage patches, checked
  against Zod 4.6.7 together with the existing ones, none of which changed; the evaluator
  snapshots are rewritten.

### Added

- `acp1`/`acp2`: `QuotaStatusReader` (`quota/status`, advertised as `quota`) and
  `QuotaStatusListener` (`quota/status_update`), with `ClientSideConnection.GetQuotaStatus` and
  `AgentSideConnection.QuotaStatusUpdate`. `ClientSideConnection.QuotaStatus` keeps the latest
  snapshot from either, whether or not the client implements the listener.
- `acp1`/`acp2`: `SessionRewinder` (`session/rewind`), `ClientSession.Rewind` and
  `SessionStream.SendRewound`.
- `acp.ErrorCodeQuotaExceeded` (`-32003`), `acp.ErrorCodeOverloaded` (`-32004`) and their
  constructors `acp.QuotaExceeded` and `acp.Overloaded`.
- `acpmcp.WithMaxActiveRequests`: a server runs at most 64 requests at once by default, as
  upstream, and a request over the limit gets `-32004` (Overloaded) before the admission check.

### Fixed

- `acphttp` routes `session/rewind` and the v2 `tool_call/cancel` and `terminal/cancel` on the
  session: their POSTs carry `Acp-Session-Id` and their replies use the session stream, so the
  `session_rewound` update stays ahead of the rewind response.
- **`router` negotiates a repeated `initialize` across its versions**, as upstream (#388). A
  client that asked for v3, got v2 and then asked for v1 got `-32022` with `supported: [2]` from
  the v2 agent although v1 was configured. Until the client sends another request after an
  `initialize` succeeds, each repeat is routed like the first: a repeat for the other version goes
  to a new connection to that agent, which replaces the previous one only if it accepts. A repeat
  the router or the new agent rejects leaves the previous initialization in effect, and a router
  serving both versions lists `supported: [1, 2]`. A repeat sent before the previous response, or
  after another request, goes unchanged to the agent in use.
- `acp2` checks an `initialize`'s `protocolVersion` before validating its params, as upstream: a
  v1-shaped request, which has no v2 `info`, gets `-32022` instead of `-32602`.
- **`acphttp` orders client POSTs per session instead of per connection**, as upstream (#379).
  `ClientTransport` POSTed every message in turn, so a slow POST held back every session. Messages
  for one session, and those of no session, are still sent one at a time in write order, but
  different sessions no longer wait for each other, and a `$/cancel_request` stays behind the
  request it cancels. Apart from the first `initialize`, `WriteMessage` returns once the message is
  queued. A request refused with an HTTP error now gets a JSON-RPC error reply (`-32603`, with
  `{status, body}` as data) instead of ending the connection; 401, 403, 404 and 410, network errors
  and a failed notification or response still end it, and `ReadMessage` reports the failure.
  `Close` sends the queued notifications and responses first, for up to 10 seconds, drops queued
  requests, and returns an error if something was not delivered.
- `acphttp` carries a repeated `initialize`: the client POSTs it on the connection instead of
  failing, and the server sends its reply on the connection stream even when it reuses the first
  request's id.

### Breaking changes

- **v2 `UsageUpdate.Used` and `Size`** (and `SessionUpdateUsageUpdate`) are now
  `optional.Value[uint64]`: upstream made them patch fields, where omitted keeps the value, `null`
  clears it and a value replaces it. `SessionStream.SendUsage` keeps its signature.
- **`acpmcp` binding errors use ACP codes**, as upstream: an unknown server is `-32002`
  (`acp.ErrorCodeResourceNotFound`), a server that ends without an outcome or a failed admit check
  is `-32603` (`acp.ErrorCodeInternalError`), and a capacity limit is `-32004`
  (`acp.ErrorCodeOverloaded`). `ErrorCodeResourceLimit`, `ErrorCodeServerUnavailable` and
  `ErrorCodeBackendFailed` (`-33000`–`-33002`) are removed. `acpmcp` spells `-32004` out instead
  of naming `acp.ErrorCodeOverloaded`, so it still builds against `v0.8.0`.

### Changed

- `router`: a message the router rejects before initialization (a request other than
  `initialize`, a batch, an `initialize` with bad params or an unsupported version) no longer
  closes the connection, and notifications and responses before it are ignored instead of hanging
  up, as upstream: the client may send `initialize` again. `Serve` returns once the client hangs
  up.
- `acpmcp` requires `github.com/ironpark/acp-go v0.8.0` and is tagged `acpmcp/v0.2.0`, carrying the
  attribution (`WithAttribution`, `AttributionFrom`) and admission (`WithAdmit`) APIs listed under
  0.8.0.

## [0.8.0] - 2026-11-29

### Schema

- Pinned the TypeScript SDK at `6b84c6d` (2.12.0). The ACP schema moves to **v1.35.0**, and v2 to
  **2.0.0-beta.4**. Upstream moved v2 from draft to preview, and the documentation here follows.
  No method is added.
- **Stabilized upstream:** subagent sessions (`subagent_update`, `session_message`,
  `session_message_chunk`, `StateUpdate`, `SessionReference`, `SubagentCapabilities`) in v1, and
  plan operations (`plan_update`, `plan_removed`, `PlanCapabilities`) in both versions. Their Go
  types are unchanged and lose the `Experimental:` note.
- **MCP request attribution (unstable):** `MessageMCPRequest` gains optional `SessionID` and
  `ToolCallID`, naming the session and tool call an `mcp/message` request was sent for. Validated
  decoding rejects a `toolCallId` without a `sessionId`.
- **Stricter validated decoding**, following three new SDK helpers the generator and evaluator now
  support (`forbidKeys`, `untaggedFallback`, `requireCompanionKey`):
  - v1 `session/set_config_option` and the initial config options reject
    `{"type":"boolean","value":"<string>"}` instead of reading the string as a value id.
  - v1 `McpServer` takes the stdio variant only for an omitted `type` or `"stdio"`; an unknown
    `type` is rejected. Plain decoding still falls back to stdio.
  - v2 elicitation scopes reject the other scope's keys (`requestId` on a session scope,
    `sessionId`/`toolCallId` on a request scope), and titled multi-select items reject a `type`.
- Reference fixtures (`zod-v1.json`, `zod-v2.json`) gain cases for these rules, checked against
  Zod 4.6.7; the evaluator snapshots are rewritten.

### Added

- `acpmcp.WithAttribution`, `acpmcp.AttributionFrom` and `acpmcp.Attribution`: an agent names the
  session and tool call of an MCP request through the call's context, and the client's MCP server
  handler reads them. The host answers `-32602` for a `toolCallId` without a `sessionId`.
- `acpmcp.WithAdmit`, an option of `HostV1.Add` and `HostV2.Add`: a check that runs before the
  MCP server sees an `mcp/message` request and decides whether it is served, from the method, the
  tool name and the attribution (`acpmcp.Request`). Returning an `acpmcp.SessionError`, which
  `Request.RequireSession` and `Request.RejectSession` build, answers the agent `-32602` with
  `data.serverId` and `data.sessionId`; any other error answers `-33002`. Ported from the
  TypeScript SDK's `admit` (2.11.0).
- `acp2.CheckMCPServers` returns `-32602` for the first MCP server of a session setup request the
  agent cannot accept: a repeated `name`, a transport missing from `capabilities.session.mcp`, or
  a stdio `command` that is not an absolute path (POSIX or Windows syntax). Ported from the
  TypeScript SDK's `assertSupportedMcpServers`.

### Breaking changes

- **v2 `CompactionUpdate.Status`** is now `optional.Value[CompactionStatus]`: upstream made it a
  patch field, where omitted keeps the status, `null` resets it to `in_progress` and a value
  replaces it. Write `optional.Of(status)` where a plain status was assigned.
- **v2 `UsageUpdate.Meta`** is now `optional.Value[Meta]`, a metadata patch like the other
  updates' `_meta`.

## [0.7.0] - 2026-11-20

### Schema

- Pinned the TypeScript SDK at `97d748e` (2.8.0). The ACP schema moves to **v1.33.0**, and the v2
  draft to **2.0.0-alpha.17**. No method is added.
- **Session cursors (unstable):** the `cursor_update` session update (`SessionUpdateCursorUpdate`,
  `CursorID`, `CursorAnchor`, `CursorAnchorPosition`, `CursorCapabilities`,
  `CursorForkCapabilities`) announces named positions anchored before or after messages, tool calls,
  or compactions. `CursorUpdate.Capabilities` and `CursorUpdate.Meta` distinguish absent from `null`
  (`optional.Value`), matching the Rust schema. `ForkSessionRequest` gains `CursorID` to fork at a
  cursor, and v1 `ClientSessionCapabilities` gains `Cursors` (`SessionCursorsCapabilities`).
- **Prompt idempotency keys (v2):** `PromptRequest` gains an optional `IdempotencyKey` (1–255
  characters, validated by Zod), allowing clients to retry `session/prompt` without inserting the
  user message twice.
- **Diff changes (v2):** the protocol now requires at least one entry in `Diff.Changes` (documented
  on `acp2.ToolDiff`).
- Reference fixtures (`zod-v1.json`, `zod-v2.json`) gain cases for the new types and are checked
  against Zod 4.6.7.

### Added

- `SessionStream.SendCursor` and `GenerateCursorID` in both `acp1` and `acp2` for announcing and
  updating session cursors (unstable).
- `acp2.ClientSession.PromptWithKey` sends a v2 `session/prompt` with an `IdempotencyKey`.

### Breaking changes

- **v2 elicitation string `pattern` removed:** `ElicitationPropertySchemaString.Pattern` and
  `ElicitationPropertySchemaString.GetPattern` are removed in `schema/v2` and `acp2`, following
  upstream schema v2.0.0-alpha.17 (`#2864`). Incoming `pattern` keys are stripped during validated
  decoding.

### Fixed

- `acp2.SessionManager.CancelToolCall` and `CancelTerminal` now answer `-32002` with
  `data.sessionId` (`acp.SessionNotFound`) for an unknown session when the work is not tracked,
  rather than `-32602`, aligning with the updated v2 protocol specification.
- `acp2.SessionManager.ResumeSession` now rejects unsupported `ReplayFrom` cursor variants with
  `-32602` without sending `replay_complete`.
- `examples/dual-agent` (v2): reject unsupported `systemPrompt` on `session/new` and
  `session/resume` with `-32602` without creating or resuming a session, and send `replay_complete`
  after replayed history rather than before it.

## [0.6.0] - 2026-11-16

### Schema

- Pinned the TypeScript SDK at `b93e77b` (2.7.0). The ACP schema moves to **v1.32.0**, and the v2
  draft to **2.0.0-alpha.16**. No method is added.
- **Replay complete (v2):** an agent ends the history replay of every `session/resume` that
  carries a `replayFrom` with a `replay_complete` update, before it answers, for an empty history
  too. `SessionStream.ReplayComplete` sends it, and `SessionManager.ResumeSession`, which keeps
  no history, now sends it for such a request. An agent that overrides `ResumeSession` to replay
  history must send it itself.
- **Prompt suggestions (unstable):** the `prompt_suggestions_update` session update lists prompts
  the client may offer the user next, for clients that advertise `session.promptSuggestions`.
  `SessionStream.SendPromptSuggestions` and `TextSuggestion` build it in both façades, and the
  router carries the capability over when it downgrades a v2 client for a v1 agent.
- **Skills (v2):** `AvailableCommandSkill` command entries and `ContentBlockSkill` content blocks,
  with the `session.commands.skill` client capability and the `prompt.skill` agent capability.
  v2 clients now have a `session` capability object (`ClientSessionCapabilities`).
- `session/fork` takes initial config option values (`ForkSessionRequest.ConfigOptions`), and
  config options gain the `speed` category.
- v2 includes subagents without the unstable flag upstream; the Go types are unchanged.

### Breaking changes

- **The `file` plan type is gone (unstable):** `PlanUpdateContentFile` is removed from both
  versions. A markdown plan names its file with the new `PlanUpdateContentMarkdown.Path` instead.
  A `file` plan a peer still sends decodes as the union's unknown variant.

### Fixed

- **A prompt sent right behind `session/cancel` no longer runs beside the cancelled turn.**
  `TurnTracker.Cancel` freed the session at once, so the next prompt started its turn while the
  cancelled work was still winding down. A v2 client then heard of the two out of order — the new
  work's `running`, or even its `idle`, before the cancelled work's `idle` — and read the new work
  as ended; in both versions two pieces of work ran on one session. A cancelled turn now keeps
  its session until its `done` runs: `TurnTracker.Join` (v2 `StartTurn`/`JoinTurn`) and
  `TurnTracker.Begin` (v1 `RunTurn`/`BeginTurn`) wait for that, `Begin` giving up with its
  context. Work must return once its context is done, as before. `Settle` reports a cancelled
  turn settled even with a joined prompt unanswered.

### Tests

- Wire-order regression tests for `session/cancel`, after the scenarios `coder/acp-go-sdk` fixed
  in its #86, #88 and #89: a cancel queued behind a slow notification, or behind a handler that
  awaits the client, ends only the prompts sent before it; a prompt right behind a cancel is not
  cancelled; and `session/cancel` sent as a request is answered "method not found" and cancels
  nothing, as in the TypeScript SDK.

## [0.5.0] - 2026-11-13

### Schema

- Pinned the TypeScript SDK at `8649e0a` (2.6.0). The ACP schema moves to **v1.31.0**, and the v2
  draft to **2.0.0-alpha.15**. Every change is an addition.
- **`session/options` (unstable)** → `SessionOptionsReader` (`GetSessionOptions`), advertised as
  `sessionCapabilities.options` (v1) / `session.options` (v2). It reports the config options (and
  v1 modes, v2 commands) a session would start with, without creating or resuming one.
- **Initial config option values (unstable):** `session/new`, `session/resume` and v1
  `session/load` take `configOptions` (`[]InitialSessionConfigOption`), which an agent
  advertising the options capability applies when it sets the session up. Unknown or mismatched
  entries are ignored rather than rejected.
- **Session tool call content (unstable):** a tool call may show another session it works on, such
  as a subagent (`ToolCallContentSession`); `ToolSession(id)` builds it in both façades.
- `AuthAccount` gains an optional `Description`.
- The client system prompt (`systemPrompt` on session setup requests) is stable as of schema
  v1.30.0; the Go API is unchanged.
- Reference fixtures gain cases for the new types, checked against Zod 4.6.7.

### Fixed

- Streamable HTTP: a client may open a session's SSE stream, and send `session/load` or
  `session/resume` with `Acp-Session-Id`, before the session exists on the connection. This is
  the reconnect flow of the transport RFD, which the TypeScript SDK follows; its clients got
  `404 unknown session` and dropped the connection. Other session-scoped methods, such as
  `session/prompt`, still need the session established by a successful load or resume. A stream
  opened for a session that is never attached goes with its GET, and a connection holds at most
  64 of them (`409` beyond that).
- Streamable HTTP: `session/resume` attaches the session to the connection, on the server and in
  `ClientTransport`. A session resumed over HTTP had no session stream, so the prompts that
  followed were answered `404 unknown session`.

## [0.4.0] - 2026-11-09

### Schema

- Pinned the TypeScript SDK at `8d95327` (2.4.0). The ACP schema moves to **v1.29.1**, and the v2
  draft to **2.0.0-alpha.13**. The SDK now ships stable and unstable views; the snapshot takes the
  unstable views (`src/{v1,v2}/unstable/schema`), which hold every method, as before.
- **New methods (unstable), in both versions:**
  - `session/archive` / `session/unarchive` → `SessionArchiver`, advertised as
    `sessionCapabilities.archive` (v1) / `session.archive` (v2), with the `archived` filter on
    `session/list` (`SessionArchiveFilter`) and `SessionInfo.Archived`.
  - `session/status` → `SessionStatusReader` (`GetSessionStatus`), reporting `open` or `saved`.
  - `session/set_title` → `SessionTitleSetter`, advertised as `…title`.
  - `auth/status` → `AuthStatusReader` (`GetAuthStatus`), advertised as `auth.status`; the agent's
    `auth/status_update` notification reaches clients implementing `AuthStatusListener`.
  - `CapabilitiesOf` sets each capability from the interface the agent implements.
- **v2 cancellation of single tool calls and terminals:** `tool_call/cancel` → `ToolCallCanceller`
  and `terminal/cancel` → `TerminalCanceller`. Each tool call or terminal advertises
  `capabilities.cancel` itself, so these groups have no initialize capability.
  `acp2.WithCancellable(bool)` sets or clears it on the tool call updates `SessionStream` sends.
- v2 also gains background work reporting (`BackgroundWork`), the `paused` tool call status,
  terminal sizes, typed error data (`ErrorData`, `SessionNotFoundErrorData`,
  `UnsupportedProtocolVersionErrorData`), and error responses with a `null` id.
- The proxy-chain methods `proxy/initialize` and `proxy/successor` are generated as types and
  `ProxyMethods*` constants only; like the SDK, the façades do not route them.
- **64-bit integers:** the SDK marks every `i64`/`u64` field with `wideInt()`, so the generator
  takes their Go types from the Zod rules and `overrides.yaml` no longer lists any number.
  Validation accepts integers beyond 2^53 for them, as Rust peers send. v2 `TerminalExitStatus.ExitCode`
  becomes `*int64` and v2 `ResourceLink.size` `*uint64`, matching the Rust schema.
  `ElicitationContentValue` gains an `int64` alternative ahead of `float64`; `As[float64]` still
  reads integers.
- **Null lists:** `mcpServers`, `additionalDirectories`, terminal `args`/`env`, MCP `headers` and
  similar lists read an explicit `null` as empty, as Rust's `DefaultOnNull` does, while a missing
  required list is still rejected.
- v2 elicitation scopes require exactly one of `sessionId` or `requestId`; a request carrying both,
  or neither, fails validation.
- More members distinguish absent from `null` (`optional.Value`): v1/v2 `session_message`
  participant ids, subagent `cwd`/`additionalDirectories`, and in v2 `usage_update.cost`, tool call
  and terminal `capabilities`, and terminal `size`.

### Added

- `acp2.SlashCommand(name, description)` builds the common available command, and
  `acp2.CommandOf` reads one back.
- **Per-tool-call cancellation for v2 agents:** `acp2.SessionManager.TrackToolCall` and
  `TrackTerminal` return a context that `tool_call/cancel` / `terminal/cancel` cancel with
  `acp.ErrWorkCancelled` (`acp.WorkCancelled` checks it). The manager now serves both requests,
  refusing untracked ids with `-32602` as the protocol asks. The version-neutral
  `acp.WorkTracker[K]` is the building block.
- **Session-bound client calls:** `ClientSession.SetTitle`, `Archive`, `Unarchive` and `Status` in
  both versions, `CancelToolCall` and `CancelTerminal` in v2, and `Close` in v1. v2 `Archive`
  releases the session's update queue, as `Close` does, since archiving closes the session.
- `ClientSideConnection.AuthStatus()` (both versions) returns the agent's last reported auth
  status, from `GetAuthStatus` or an `auth/status_update`, whether or not the client implements
  `AuthStatusListener`.
- Error data the protocol defines: `acp.SessionNotFound(id)` / `acp.SessionNotFoundID(err)` for
  `-32002` with `data.sessionId`, and `acp.UnsupportedProtocolVersion(requested, supported...)` /
  `acp.SupportedProtocolVersions(err)` for the new `-32022` (`acp.ErrorCodeUnsupportedProtocolVersion`).
  `RequestError.DecodeData` reads any error's data, local or received.
- `acp.SessionListQuery.Archived` passes session/list's archived filter to a `SessionInfoLister`.

### Changed

- `SessionManager.List` (v1) / `ListSessions` (v2) apply session/list's `archived` filter: by default
  they leave out sessions whose `SessionInfo.Archived` is true, `include` and `only` select the
  rest, and an unknown value is refused with `-32602` instead of being read as `exclude`.
- `SessionManager.Lookup` answers an unknown session with `acp.SessionNotFound`, so the error now
  carries `data.sessionId`; the code and message are unchanged.
- The router answers an initialize below every version it serves with `-32022` and
  `{requested, supported}` data instead of `-32600`. An `acp2` agent refuses an initialize below
  v2 the same way before its `Initialize` runs.
- `router.ClientConnector` reads a `-32022` answer: it retries with v1 when the agent lists it, and
  otherwise fails with `ErrNoCommonVersion`.

### Breaking changes

- **v2 `AvailableCommand` is a tagged union** (`type: "command"`); build one with
  `acp2.SlashCommand` or `NewAvailableCommand(AvailableCommandCommand{…})`.
- **v2 `AuthHandler` no longer sets the `auth` capability**: a non-empty `authMethods` list
  advertises `auth/login` and `auth/logout`. v2 `AuthCapabilities` is renamed
  `ClientAuthCapabilities`.
- v2 `Error.Data` is `ErrorData` (read it with `As` or `RawJSON`); `AgentResponseError.ID` and
  `ClientResponseError.ID` are pointers, nil for a `null` id. `ProtocolLevelNotification` is removed.
- v2 `ElicitationSchema.Type` and `.Properties` are required (non-pointer).
- `session_message_chunk` no longer carries `senderSessionId`/`recipientSessionId`; they moved to
  `session_message`, as `optional.Value[SessionID]`.
- v2 `SessionUpdateUsageUpdate.Cost` is `optional.Value[Cost]`. `SessionStream.SendUsage` keeps its
  signature; a nil cost now leaves the client's cost unchanged instead of omitting it.
- v2 `Cost.Currency` accepts any unit (such as credits), not only three-letter ISO 4217 codes,
  as v1 already did.

### Generator

- The Zod reader and evaluator support the SDK's new helpers `wideInt`, `defaultOnNull` and
  `exactlyOneByRequiredKeys`. Reference fixtures were refreshed against Zod 4.6.7 and extended
  with cases for each helper.
- `schema/update.sh` follows the SDK's new source layout.
- A method in an optional façade group may use `Via`/`CallVia`; the dispatch then reaches the
  hand-written method whether or not the peer implements the interface.

## [0.3.0] - 2026-10-19

### Schema

- Pinned the TypeScript SDK at `1db4d43` (1.9.0). The ACP schema moves to **v1.26.0**, and the v2
  draft to **2.0.0-alpha.9**.
- **Client system prompt (unstable):** `session/new`, `session/load` (v1), `session/fork` and
  `session/resume` take an optional `systemPrompt` (`SystemPrompt`, with an open `SystemPromptMode`
  of `append` or `override`). Agents advertise it as `SessionCapabilities.SystemPrompt`.
- **Next Edit Suggestions are removed** from the protocol, with the `nes/*` and `document/did*`
  methods and the client's `positionEncodings` / agent's `positionEncoding`.
- v2 documents a concrete `_meta` in an update as a patch of the stored metadata by top-level key.
  The members already decode as `optional.Value[Meta]`, so absent, `null` and an object stay
  distinct.

### Breaking changes

- **NES is gone:** `NesHandler`, `DocumentHandler`, their `nes/*` and `document/did*` calls on
  `ClientSideConnection`, and the `Nes*`, `*DocumentNotification`, `Position`, `Range`,
  `PositionEncodingKind`, `TextDocument*` and `WorkspaceFolder` types are removed from `acp1`,
  `acp2` and both schema packages. `AgentCapabilities.Nes` / `PositionEncoding` and
  `ClientCapabilities.Nes` / `PositionEncodings` are removed as well.
- **The v2 client reads session updates apart from prompts** (TypeScript SDK #280). An idle update
  reports that the session's foreground work stopped, not that a prompt was processed, so a turn
  tied to a prompt could end on the idle of earlier work and drop the updates that followed.
  - `acp2.ClientSession.Prompt` returns `(MessageID, error)`: the insertion receipt. A rejection is
    reported there only and no longer ends a turn.
  - Each `ClientSession` queues its session's updates from the moment `Session` or `StartSession`
    creates it. `ClientSession.UntilIdle(ctx)` returns a `Turn` that reads them up to and including
    the next idle update; `Turn.Updates`, `Wait` and `Text` keep their meaning, and `Turn.Done` is
    removed. `ClientSession.NextUpdate(ctx)` reads one update.
  - `ClientSession.Close(ctx)` sends `session/close` and releases the queue.

### Fixed

- Requests with `"params": null` decode as an empty object, as omitted params already did, so
  all-optional requests such as `session/list` and `logout` are accepted. Requests with required
  fields still fail with `-32602`.

## [0.2.0] - 2026-10-12

### Schema

- Pinned the TypeScript SDK at `f4ea219` (1.8.0). The ACP schema moves to **v1.25.0**, and the v2
  draft to **2.0.0-alpha.8**.
- **Error stop reason (unstable):** work that fails after a v2 prompt was accepted ends idle with
  `stopReason: "error"` and a JSON-RPC error object, since the prompt response can no longer
  report it. The idle state's stop reason is now a union tagged by `stopReason`, flattened into the
  idle update. v1 subagent states get the same stop reason; the v1 prompt response is unchanged.
- **Stricter fields:** malformed values that a receiver acts on are rejected instead of being
  replaced by a fallback. Examples are `terminal/create` arguments, `fs/read_text_file` `line` and
  `limit`, `mcpServers`, `additionalDirectories`, `replayFrom` and `didChange` edits.
- Session notices and session compaction are stable.

### Breaking changes

- **Idle states are tagged unions:**
  - `StateUpdateIdle` in both schema versions wraps an `IdleStateUpdate`, with one variant per
    stop reason: `IdleStateUpdateEndTurn`, …, `IdleStateUpdateError`, `IdleStateUpdateCustom`, and
    `IdleStateUpdateUntagged` for none. It no longer has a `StopReason` field.
  - `schema/v2` no longer has a `StopReason` type. `acp2.StopReason` is now declared by `acp2`,
    with the same constants plus `StopReasonError`.
- **`acp2.SessionManager.StartTurn` work returns `(StopReason, error)`.** An error, or a panic,
  ends the turn with `StopReasonError`.
- **`acp2.StopReasonInternalError` (`_internal_error`) is removed**, replaced by the standard
  error stop reason.
- **The client's `Turn.Wait` and `Turn.Text` report the error stop reason** as
  `acp2.StopReasonError` together with the agent's error as an `*acp.RequestError`.

### Added

- `SessionStream.IdleError` and `SubagentStream.IdleError` in `acp2`, and
  `SubagentStream.IdleError` in `acp1`, report failed work with the error stop reason.
- The generator reads TypeScript template literal types, the `UnknownVariant<T>` brand and the
  `defaultOnErrorOptionalStringTag` Zod helper. It also narrows a member that an intersection
  declares twice, and treats a `tag?: null` alternative as a tagged union's untagged default.

### Changed

- `acpmcp` requires the released `github.com/ironpark/acp-go v0.1.0` instead of a `replace` of the
  root, so it can be fetched on its own. Its first tag is `acpmcp/v0.1.0`. A `go.work` at the
  repository root keeps local development on the working tree.

## [0.1.0] - 2026-10-02

First tagged release. It supports ACP schema v1.24.1 and the v2 draft 2.0.0-alpha.7. The entries
below cover the changes made since `c7b0f78`.

### Schema

- Pinned the TypeScript SDK at `a1a80ff` (1.6.0). The ACP schema moves from v1.23.0 to
  **v1.24.1**, and the v2 draft from 2.0.0-alpha.5 to **2.0.0-alpha.7** ([ce46ac9]).
- MCP-over-ACP is now request-scoped. `mcp/connect` and `mcp/disconnect` are gone. Each
  `mcp/message` request names its server and a `requestId`, and answers with an MCP result or an
  MCP error outcome ([ce46ac9]).
- New in both versions: unstable subagent updates (`subagent_update`, `StateUpdate`). In v2,
  session setup responses also carry the initial `availableCommands` ([ce46ac9]).

### Breaking changes

- **MCP-over-ACP interfaces** ([ce46ac9]):
  - `MCPConnector` is renamed `MCPProvider` and serves `mcp/message` requests only.
  - `MCPMessageHandler` on the agent receives only the notifications of the agent's own requests.
  - Removed: `ConnectMCP`, `DisconnectMCP`, `ConnectMCPRequest`/`Response`,
    `DisconnectMCPRequest`/`Response`, `MCPConnectionID`.
  - Added: `MCPRequestID`, `MCPError`, and the `MessageMCPResponse` result/error alternatives.
- **`acpmcp` targets MCP `2026-07-28` (stateless) only** ([904142a]):
  - The host serves each `mcp/message` request on an MCP session of its own.
  - The dialer turns each request of the agent's MCP session into an `mcp/message` request with
    a fresh `requestId`.
- **`acp2.Agent` requires the v2 session baseline** ([520699c]):
  - `ListSessions`, `ResumeSession` and `CloseSession` are now part of `Agent`, and the optional
    `SessionLister`, `SessionResumer` and `SessionCloser` interfaces are gone. An embedded
    `SessionManager` still provides all three.
  - `acp2.CapabilitiesOf` always advertises the `session` object.
- **Members where null and absence differ are `optional.Value[T]`** ([0849ffa]):
  - These are the members the protocol's Rust schema declares `MaybeUndefined`.
  - Examples: `SessionInfoUpdate.Title`/`UpdatedAt`, the `SubagentUpdate` fields,
    `CompactionUpdate`, `SessionMessage`, and in v2 `ToolCallUpdate`, `TerminalUpdate` and the
    message updates.
  - Write `Title: optional.Of("x")` instead of `Title: new("x")`. Clear a value with
    `optional.Null[T]()`. Getters such as `GetTitle()` still return the plain value.
- **Generated integer types follow the protocol's Rust definitions** ([ce46ac9], [ec16fe7]):

  | Type or member | Before | After |
  | --- | --- | --- |
  | `ErrorCode` | `int64` | `int32` |
  | `MCPError.Code` | `float64` | `int32` |
  | `RequestID` (number alternative) | `float64` | `int64` |
  | `ElicitationPropertySchemaInteger.Minimum`/`Maximum`/`Default` | `*float64` | `*int64` |
  | `ElicitationPropertySchemaArray.MinItems`/`MaxItems` | `*float64` | `*uint64` |

- **Stricter decoding without validation:** a tagged union object without its discriminator,
  where the union has no default variant, now fails to decode. It used to decode as the
  `Unknown` variant. Unknown discriminator values still decode as `Unknown` or the catch-all
  variant ([0849ffa]).
- **v1 `ClientCapabilitiesOf` sets only the flags that are true.** For example, `FileReader`
  alone gives `fs.readTextFile: true` and leaves `writeTextFile` out instead of sending `false`;
  the schema defaults it to false ([0849ffa]).

### Added

- **Subagents** ([cceb749], [00aebad]):
  - `SessionStream.StartSubagent` returns a `SubagentStream` in `acp1` and `acp2`. The stream
    reports the child session's own updates under its id, and its work state through `Running`,
    `RequiresAction`, `Idle` and `Unknown`.
  - In v1 the state goes on the parent's `subagent_update`, which needs the client's `subagents`
    capability. In v2 it goes on the child's stream and is mirrored to the parent.
  - `WithSubagentDescription` and `WithSubagentCancel` set optional fields on the announcement.
  - `acp2.SessionStream.Unknown` reports the new unknown work state.
- **`schema/optional`:** `optional.Value[T]` with `Of`, `Null`, `Get`, `Or`, `IsNull` and
  `IsZero` ([0849ffa]).
- **`acp.WithoutRequestTimeout(ctx)`:** exempts an extension request that waits for the user from
  `WithRequestTimeout` ([e204a53]).
- **`acp2.StopReasonInternalError` (`_internal_error`):** the stop reason of a turn whose work
  panicked ([8004096]).
- **`acpmcp` binding error codes:** `ErrorCodeResourceLimit` (-33000),
  `ErrorCodeServerUnavailable` (-33001) and `ErrorCodeBackendFailed` (-33002) ([904142a]).
- **v2 commands in setup responses:** `session/new`, `session/resume` and `session/fork` responses
  carry the initial `availableCommands`. `SessionManager` fills them from a
  `SessionCommandsReporter` instead of sending an `available_commands_update` after the response
  ([210a843]).
- **README:** a table of the supported schema versions ([af47f15]).

### Changed

- **A v1 prompt's context governs the whole turn** ([32b6e6b]):
  - Cancelling the context passed to `ClientSession.Prompt` now sends `session/cancel`, and the
    turn ends with the agent's cancelled answer, as `exec.CommandContext` stops its process.
  - Before, it sent `$/cancel_request` and abandoned a turn the agent kept running, so the next
    prompt was refused as in progress.
- **Requests that wait for the user are no longer cut off by `WithRequestTimeout`**
  ([32b6e6b], [e204a53]):
  - Affected: v1 `session/prompt`, `session/request_permission` and `elicitation/create`.
  - Their contexts bound them instead.
- **A v2 turn ends when its connection closes** ([0c86c9f]):
  - The turn's context now ends, with the connection's cause, when the connection that started
    it closes.
  - Before, the turn kept running and reported to no one. A reconnecting client resumes the
    session on a new connection.
- **Generated capability helpers** ([0849ffa]):
  - `CapabilitiesOf` and `ClientCapabilitiesOf` are generated from the method table, so every
    optional interface advertises exactly the capability its docs name.
  - Each interface's doc states that capability.
- **Client capabilities are recorded from the validated `initialize` request**, instead of
  decoding the params a second time ([ec16fe7]).

### Fixed

- **Panics in v2 turn work:** a panic in the work `SessionManager.StartTurn` runs took the agent
  down and left the client's turn waiting. The turn now ends idle with `_internal_error` and
  carries the panic under `_meta.error` ([8004096]).
- **`acpmcp` request hangs** ([e32d67c]):
  - A request whose MCP server session broke, for example from a keepalive ping the binding
    cannot carry, waited forever. It now ends with `ErrorCodeBackendFailed`.
  - Pings are answered locally and malformed notifications are dropped.
  - A cancelled request forwards no further notifications.
- **`StartSubagent` on a failed announcement:** it returned a usable-looking stream together with
  the error. It now returns no stream ([00aebad]).
- **v2 `SessionResumer` docs** said resume never replays history. v2 replays it when `ReplayFrom`
  asks ([00aebad]).
- **Zod validation of JSON-RPC errors:** validation accepted a JSON-RPC error response by
  dropping its `error`, because `z.unknown()`/`z.any()` properties did not have to be present. They
  now must be, as in Zod ([ce46ac9]).
- **`z.looseObject` schemas** were unsupported, and their undeclared properties are now kept
  ([ce46ac9]).
- **`McpError.code` was generated as `float64`:** the generator now infers integer types from the
  parsed Zod rules, including `looseObject`, array and record elements, and `int32` ranges
  ([ec16fe7]).
- **The `json:",inline"` tag on variant wire structs** had no effect under `encoding/json/v2`; the
  generator now emits `,embed` ([ec16fe7]).
- **Examples** ([32b5104]):
  - The example client rendered updates out of order with the agent's requests, showing an empty
    permission title and the diff after the prompt. It now renders in `SessionUpdate`.
  - It prints a terminal's output when its tool call ends.
  - The Zed settings snippet in the example READMEs gains its missing brace.

### Internal

- **Generator** ([ec16fe7], [0849ffa]):
  - **Integer hints:** read from the already parsed Zod tree instead of a second, lenient parser.
    An integer rule that matches no number fails generation.
  - **Overrides:**
    - A key may name a definition (`RequestId`).
    - An override the Zod schema already implies is rejected.
    - The new `tristate` lists are kept per version and cross-checked against the Rust schema
      when the reference checkout is present.
  - **Façade table validation:**
    - Each optional group names its `Capability` or sets `NoCapability`.
    - Contradictory `Untimed`/`Via`/`CallVia` combinations are rejected.
  - **Tagged unions:**
    - Variants share one generic wire type and decoder per discriminator name, which removes
      about 1,200 generated lines.
    - Union planning is separated from printing, and `form()` results are memoized.
  - **Tests:** the golden test checks every checked-in generated file through `-check`, which
    includes the getters.
- **Untimed calls** are marked on the request context (`jsonrpc.WithoutTimeout`). The table flags
  them and generates `acpconn.CallUntimed` ([e204a53]).
- **Request contexts carry their connection's context** (`jsonrpc.ConnectionContext`)
  ([0c86c9f], [e204a53]).

[Unreleased]: https://github.com/ironpark/acp-go/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/ironpark/acp-go/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/ironpark/acp-go/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/ironpark/acp-go/releases/tag/v0.1.0
[ce46ac9]: https://github.com/ironpark/acp-go/commit/ce46ac9
[904142a]: https://github.com/ironpark/acp-go/commit/904142a
[210a843]: https://github.com/ironpark/acp-go/commit/210a843
[af47f15]: https://github.com/ironpark/acp-go/commit/af47f15
[cceb749]: https://github.com/ironpark/acp-go/commit/cceb749
[e32d67c]: https://github.com/ironpark/acp-go/commit/e32d67c
[8004096]: https://github.com/ironpark/acp-go/commit/8004096
[00aebad]: https://github.com/ironpark/acp-go/commit/00aebad
[32b5104]: https://github.com/ironpark/acp-go/commit/32b5104
[0c86c9f]: https://github.com/ironpark/acp-go/commit/0c86c9f
[32b6e6b]: https://github.com/ironpark/acp-go/commit/32b6e6b
[520699c]: https://github.com/ironpark/acp-go/commit/520699c
[e204a53]: https://github.com/ironpark/acp-go/commit/e204a53
[ec16fe7]: https://github.com/ironpark/acp-go/commit/ec16fe7
[0849ffa]: https://github.com/ironpark/acp-go/commit/0849ffa
