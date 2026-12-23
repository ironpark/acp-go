# 프로토콜 지원

[README](README.ko.md) | [SDK 가이드](guide.ko.md) | [English](protocol-support.md)

ACP v1과 프리뷰 v2의 메서드 및 동작 차이를 정리합니다.
지원 기준은 [`schema/typescript/REVISION`](../schema/typescript/REVISION)입니다.
각 표의 인터페이스는 해당 버전의 `acp1` 또는 `acp2` 패키지에 있습니다.
`필수`는 기본 인터페이스의 메서드이며, `unstable` 표시는 변경될 수 있는 기능입니다.

[버전 비교](#버전-비교) · [v1 에이전트](#에이전트-메서드-클라이언트--에이전트) · [v1 클라이언트](#클라이언트-메서드-에이전트--클라이언트) · [v2](#acp-v2-acp2-프리뷰)

## 버전 비교

| 항목 | ACP v1 | ACP v2 (프리뷰) |
| --- | --- | --- |
| 패키지 | `acp1` | `acp2` |
| 파일·셸 접근 | `fs/*`, `terminal/*` | MCP 경유 |
| 프롬프트 응답 | 턴의 결과 반환 | 메시지 접수 확인 |
| 턴 완료 | 프롬프트 응답 시점 | 에이전트의 idle 상태 보고 |
| 진행 중 추가 프롬프트 | `acp.ErrTurnInProgress`로 거절 | 진행 중인 작업에 합류 |

다음 두 표는 **ACP v1** 기준입니다.

## 에이전트 메서드 (클라이언트 → 에이전트)

| 메서드 | Go 인터페이스 |
| --- | --- |
| `initialize`, `session/new`, `session/prompt`, `session/cancel` | `Agent` (필수) |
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
| `mcp/message` (알림) | `MCPMessageHandler` (unstable) |

## 클라이언트 메서드 (에이전트 → 클라이언트)

| 메서드 | Go 인터페이스 |
| --- | --- |
| `session/update`, `session/request_permission` | `Client` (필수) |
| `fs/read_text_file` | `FileReader` |
| `fs/write_text_file` | `FileWriter` |
| `terminal/*` | `TerminalHandler` |
| `elicitation/create`, `elicitation/complete` | `ElicitationHandler` |
| `mcp/message` (요청) | `MCPProvider` (unstable) |
| `auth/status_update` | `AuthStatusListener` |
| `quota/status_update` | `QuotaStatusListener` (unstable) |

`$/cancel_request`는 연결이 직접 처리합니다.

## ACP v2 (`acp2`, 프리뷰)

### 에이전트 메서드 (클라이언트 → 에이전트)

| 메서드 | Go 인터페이스 |
| --- | --- |
| `initialize`, `session/new`, `session/list`, `session/resume`, `session/close`, `session/prompt`, `session/cancel` | `Agent` (필수) |
| `auth/login`, `auth/logout` | `AuthHandler` |
| `session/delete` | `SessionDeleter` |
| `session/fork` | `SessionForker` (unstable) |
| `session/rewind` | `SessionRewinder` (unstable) |
| `session/archive`, `session/unarchive` | `SessionArchiver` (unstable) |
| `session/status` | `SessionStatusReader` (unstable) |
| `session/set_title` | `SessionTitleSetter` |
| `session/options` | `SessionOptionsReader` |
| `tool_call/cancel` | `ToolCallCanceller` (`SessionManager` 제공) |
| `terminal/cancel` | `TerminalCanceller` (`SessionManager` 제공) |
| `session/set_config_option` | `SessionConfigOptionSetter` |
| `providers/*` | `ProviderManager` (unstable) |
| `auth/status` | `AuthStatusReader` |
| `quota/status` | `QuotaStatusReader` (unstable) |
| `mcp/message` (알림) | `MCPMessageHandler` (unstable) |

### 클라이언트 메서드 (에이전트 → 클라이언트)

| 메서드 | Go 인터페이스 |
| --- | --- |
| `session/update`, `session/request_permission` | `Client` (필수) |
| `mcp/message` (요청) | `MCPProvider` (unstable) |
| `elicitation/create`, `elicitation/complete` | `ElicitationHandler` |
| `auth/status_update` | `AuthStatusListener` |
| `quota/status_update` | `QuotaStatusListener` (unstable) |

### 턴 처리

v2에는 클라이언트 측 `fs/*`·`terminal/*` 메서드가 없으므로(파일·셸 접근은 MCP 경유) `TerminalHandle`은 v1 패키지에만
있습니다. 에이전트는 자신이 실행하는 터미널을 `terminal_update`로 보고하며, 해당 터미널이나 도구 호출이
`capabilities.cancel`을 알리면 클라이언트는 `terminal/cancel`·`tool_call/cancel`로 중단할 수 있습니다
(도구 호출에는 `acp2.WithCancellable`로 설정). `ToolCallCanceller`나 `TerminalCanceller`를 구현하지 않은 에이전트는
이 요청에 `-32601`(method not found)로 응답하며, `SessionManager`는 둘 다 구현해 알 수 없는 세션에는 `-32002`,
추적 중이지 않거나 이미 끝났거나 취소할 수 없는 ID에는 `-32602`로 응답합니다. v2에서 prompt 응답은 메시지 접수만 뜻하며,
`Turn`은 에이전트가 idle 상태를 보고할 때까지 세션의 업데이트를 읽습니다. 클라이언트는 `ClientSession.PromptWithKey`로
`idempotencyKey`를 전달해 프롬프트를 재시도할 때 사용자 메시지가 중복 삽입되지 않게 할 수 있습니다.

턴이 겹치는 프롬프트는 버전별 규칙을 양쪽이 똑같이 따릅니다. v1 세션은 한 번에 한 턴만 돌리므로
`ClientSession.Prompt`와 `SessionManager.RunTurn`(또는 `BeginTurn`) 모두 두 번째 프롬프트를
`acp.ErrTurnInProgress`(`-32600`)로 거절합니다. v2에서는 프롬프트가 진행 중인 작업에 합류할 수 있으며,
`SessionManager.StartTurn`(또는 `JoinTurn`)은 에이전트에게 진행 중인 턴의 context를 넘겨주며 작업 앞뒤로
running과 idle을 보고합니다. 클라이언트의 `ClientSession.Prompt`는 메시지가 삽입되면 `(MessageID, error)`를
돌려주고, 거절은 이 반환값으로만 알립니다. idle 업데이트는 특정 프롬프트의 처리가 아니라 세션의 foreground 작업이
멈췄음을 뜻하므로, 세션의 업데이트는 `ClientSession`이 만들어진 시점부터 프롬프트와 무관하게 큐에 쌓입니다.
`ClientSession.UntilIdle`은 다음 idle 업데이트까지, `NextUpdate`는 하나씩 읽습니다.
`ClientSession.Close`는 세션을 닫고 큐를 해제합니다.

v2 프롬프트는 접수된 뒤에는 응답으로 이후의 실패를 알릴 수 없습니다. 실패한 작업은 `error` stop reason과
JSON-RPC 오류 객체를 담은 idle로 턴을 끝냅니다. `SessionStream.IdleError`가 이를 보내고, `StartTurn`은
작업이 오류를 반환하거나 panic하면 이를 보냅니다. 클라이언트의 `Turn.Wait`(`UntilIdle`이 돌려줌)는 v1 프롬프트의 오류 응답처럼
`acp2.StopReasonError`와 그 오류를 `*acp.RequestError`로 돌려줍니다.

### 취소 순서

프롬프트 뒤에 보낸 `session/cancel`은 항상 그 프롬프트의 턴에 닿습니다. `ClientSession.Prompt`는 프롬프트를
전송 대기열에 넣은 뒤에야 돌아오므로 그 뒤의 `Cancel`은 프롬프트 다음에 전송되고, 에이전트 핸들러가
턴을 시작하기 전에 도착한 cancel도 그 턴을 `acp.ErrTurnCancelled`로 취소된 채 시작하게
합니다.
