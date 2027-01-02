# Argo Workflows Agent Executor Plugin design

[中文](design.zh-CN.md) · [ADR-0003](adr/0003-in-process.en.md) · [Deployment](../deploy.en.md) · [LLM timing and failures](llm-runtime.en.md)

## 1. Execution boundary

Argo schedules steps, retries them and routes outputs. The plugin validates each attempt, enforces its deadline and reports status. Eino decides which tools to call within the step and when to return a report.

![Two runtimes share an executor and model protocol](diagrams/agent.en.svg)

The [plugin entry point](../cmd/agent-executor-plugin/main.go) runs as a sidecar in the Argo Agent Pod. The executor, runtimes, provider and local tools share one process. Only model and MCP endpoints are external services. The plugin requires no Kubernetes client or Job creation permissions. Argo Agent still needs WorkflowTaskSet access.

## 2. Template and model protocol

| `plugin.agent` field | Default `runtime: llm` | `runtime: agent` |
| --- | --- | --- |
| `provider` | Explicit real model profile | Explicit real model profile |
| `model`, `task` | Both required | Required with a tool-capable model |
| `systemPrompt` | Optional leading system message | Optional instructions appended to the built-in tool policy |
| `image` | A nonempty value sends image and text regardless of model name | Text only |
| `stream` | Aggregates SSE text | Also assembles interleaved tool arguments by index |
| `timeout` | Default 1h, default ceiling 24h | Same as LLM |
| `taskId`, `attempt` | Uses workflow metadata and configuration digest | Required task ID and attempt number defaulting to `"0"` |
| `tools`, `maxTurns` | No tool execution | Select 1–16 entries, default 8 turns, default ceiling 100 |

Both paths use [Runner](../internal/runtime/runtime.go) and [ai.Provider](../internal/ai/provider.go). Startup validates `AI_DEFAULT_PROVIDER`. Each template must specify the profile used to resolve `AI_<NAME>_BASE_URL` and `AI_<NAME>_API_KEY`. The [Eino adapter](../internal/runtime/agent/model.go) translates tool definitions, history and call IDs. Each turn permits up to eight serial tool calls. A tool request on the last turn fails. Protocol retries consume time within the same turn.

[Execution policy](../internal/plugin/policy.go) is validated at startup. The executor resolves empty fields against deployment defaults and rejects overrides above the configured ceilings before task registration. See [deployment settings](../deploy.en.md). The runner receives a normalized turn budget and one deadline through its context.

The executor treats omitted or whitespace-only system prompts as absent. The task must contain non-whitespace text and stays in the user message, including for images and SSE. Eino keeps the tool policy across turns. Its system prompt and task each allow up to 32 KiB. Changing the system prompt changes the attempt fingerprint. Keep untrusted upstream data in the user task and reserve system instructions for trusted workflow authors. Tool grants are checked independently.

## 3. Attempt lifecycle

![Submission, polling and the execution deadline](diagrams/poll.en.svg)

The [Eino pipeline](../examples/eino-review.yaml) shares the gated LLM DAG. The review lists inputs and reads users.go. Independent fix and test steps receive the review via `{{=tasks['code-review'].outputs.parameters.result}}` and reread the source. The summary combines both outputs and reads a release ID from note. Argo carries step outputs. Eino keeps tool calls and conversation history local to each attempt.

1. The [executor](../internal/plugin/executor.go) validates and registers the task under a lock. It returns `Running` with `requeue` defaulting to five seconds. Polls check for completion.
2. One deadline covers model calls, tools and backoff. Closing the HTTP request or discontinuing polls leaves the task running. Process shutdown cancels the root context.
3. Configuration or identity errors produce `Error`. Execution failures, timeouts and turn exhaustion produce `Failed`. When the turn budget runs out, the node message includes the effective `maxTurns` value and the log records `reason=max_turns`. Consume `result` only on `Succeeded`.
4. Agent records use Workflow UID, `taskId` and `attempt`. Conflicting inputs produce `Error`. Include an iteration identifier in `taskId` for loops and set `attempt: "{{retries}}"` on Argo retries to avoid reusing a failed result.
5. LLM results are removed on first retrieval. Identical parallel steps may share a task. Agent results remain until `AI_MAX_TASK_AGE` after completion (default 24h). Later requests trigger cleanup. A restart or eviction can repeat inference and billing. There is no durable resumption.

## 4. Shared process permissions

- [Local tools](../internal/runtime/agent/tools.go) read only the `AGENT_INPUT_*` startup snapshot. `/workspace` is a logical name. `filesystem` expands to `list_files` and `read_file`. Only flat file names are supported, with up to 256 entries and 16 KiB per result. Writes, shell, Git and plugin paths are unavailable. LLM images require HTTP(S) or data URLs.
- [MCP](../internal/runtime/agent/mcp.go) requires a configured endpoint, an explicit `mcp_<name>` grant and a server declaration of `readOnlyHint`. This hint cannot enforce remote behavior. Trust the server and restrict configuration writes. Inputs and tool results may reach the model.
- Tasks share resources and configuration. Keep sensitive data from other trust domains out of shared inputs. Use separate Argo container steps for code execution or dedicated resource limits.

## 5. Acceptance

Run `make kind-examples-test MODEL=<model>` for the [full example suite](../README.md) on local Kind with a real model. The [positive check](../testdata/kind/test.sh) verifies a regular completion, SSE, DAG handoff and an Eino file read. The [negative check](../testdata/kind/limits.sh) verifies a one-second deadline and an exhausted turn budget against node states and sidecar logs. A simulated response or a direct API request cannot establish acceptance. MCP requires a separate live server and Workflow.

Both runtimes report a controlled failure reason and the HTTP status when available. Provider error bodies stay out of node messages and logs. See the [deployment guide](../deploy.en.md#3-verify) for the full regression suite.
