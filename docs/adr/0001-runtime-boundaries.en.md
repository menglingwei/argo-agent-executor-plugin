# ADR-0001 · Argo executor boundaries and managed agent priority

[中文](0001-runtime-boundaries.zh-CN.md) · English · [Current design](../design.en.md)

**Historical decision.** [ADR-0003](0003-in-process.en.md) supersedes the local execution design below. The previous backend has been removed.

## 1. Decision and motivation

This project is a general AI and agent executor plugin for Argo Workflows. **Argo orchestrates steps, the plugin tracks each attempt, and the agent runtime decides how to complete a step.** Prioritize Bailian Managed Agents while preserving single model calls and the current local Eino implementation. Building an agent management platform is outside the plugin’s scope.

Consider a two-hour code review. The workflow needs short progress polls, recovery of the original attempt after a plugin restart and a report for the next step. Teams with tools and sandboxes already configured in Bailian should be able to reference that agent directly. Deploy the local backend when private workspaces or local execution controls are needed.

| Priority and target | Inference and tool execution | Plugin responsibilities | Availability |
| --- | --- | --- | --- |
| P0 · `llm` | A model service performs one chat completion | Keep [ai.Provider](../../internal/ai/provider.go), background execution and polling | Available by default with an in-memory task table |
| P1 · `managed` | Bailian Managed Agents first. The platform owns sessions, tools and sandboxes | Create sessions, submit events, poll and deliver results through a Go REST client | Next phase, unimplemented |
| P2 · `local` | Eino runs the loop in a self-hosted Worker. Model inference can remain remote | Preserve Job isolation and result collection. Pause expansion | Currently exposed as `agent`. See the [example](../../examples/eino-review.yaml) |

**Independent deployment is an acceptance criterion.** A managed-only installation must work without Eino, Agent Controller, Worker Jobs, AgentRun CRDs or unrelated chat credentials. The current [startup check](../../internal/plugin/provider.go) validates a primary chat profile. Future validation must follow the enabled runtimes. Managed recovery still requires durable records. Storage selection remains open.

## 2. Interface boundaries

- **Argo** owns the DAG, parallelism, step retries and workflow deadline. A new attempt may incur new charges.
- **Executor Plugin** validates templates, tracks identity and deadlines, translates runtime states and delivers `outputs.parameters.result`. Runtime Manager is an internal responsibility with no separate deployment.
- **Runtime** identifies the execution mode. `engine` selects the local loop implementation. Every template must explicitly select a deployment-registered `provider`. No automatic fallback, inline secrets or arbitrary endpoints.
- **Provider** follows the protocol. LLM and local Eino share the chat interface. A managed client implements Session and Event operations separately from `ChatCompletion`. Future managed providers adapt to the same lifecycle.

### Draft templates

The [current parser](../../internal/plugin/executor.go) accepts only `llm` and `agent`. The first example uses current syntax. The other two are proposals and cannot be submitted today. `taskId` distinguishes parallel steps with identical inputs.

```yaml
plugin:
  agent:
    runtime: llm
    provider: dashscope
    model: qwen-plus
    task: Summarize the supplied release notes.
    timeout: 10m
```

```yaml
plugin:
  agent:
    runtime: managed
    provider: bailian
    taskId: review-api
    agentId: agent_xxxx
    task: Review the API changes in the configured repository.
    timeout: 2h
    pollInterval: 10s
```

```yaml
plugin:
  agent:
    runtime: local
    engine: eino
    provider: dashscope
    taskId: inspect-note
    model: qwen-plus
    task: Read note and summarize the findings.
    tools: [list_files, read_file]
    workspace: /workspace
    maxTurns: 8
    timeout: 10m
```

Preconfigure the model, tools, Skills and repository access in Bailian. Map `agentId` to `agent.id`. Bind the required `environment_id` through the deployment profile. Task text alone cannot upload a local repository. Restrict templates to authorized agents and environments. See [Create Session](https://docs.bailian.console.aliyun.com/zh/model-studio/session-create).

## 3. Lifecycle of one attempt

This conceptual interface sits at the plugin scheduling boundary. Existing [Runner.Run](../../internal/runtime/runtime.go) implementations can continue executing individual attempts behind asynchronous adapters.

```go
type Runtime interface {
    Start(ctx context.Context, req *Request) (*Execution, error)
    Poll(ctx context.Context, execution *Execution) (*Status, error)
    Cancel(ctx context.Context, execution *Execution) error
}
```

| Operation | LLM | Managed | Local |
| --- | --- | --- | --- |
| `Start` | Register background work | Create a dedicated Session, persist its ID and send one message | Reuse AgentRun submission |
| `Poll` | Read the memory table | Check Session and events linked to this submission | Read controller status |
| `Cancel` | Cancel the task context | Request an interrupt and verify the outcome | Request cancellation so the controller removes the Job |

Each RPC context bounds one request. The attempt deadline starts at registration and covers creation, waiting and result retrieval. `pollInterval` only suggests the `requeue` delay. Polling cannot extend the deadline. Ending an HTTP request does not cancel the task.

### Managed execution and recovery

1. Identify attempts by namespace, Workflow UID, `taskId` and `attempt`, following the existing identity scheme. Include the iteration key in loops. For retries pass `attempt: "{{retries}}"`, default `"0"`. Atomically register the identity, request digest and deadline. Reject conflicting inputs with Error.
2. Record intent before creation. Persist the Session ID before sending the user message. Save the submission phase and event identifier or cursor needed for correlation. Only one concurrent caller may submit. Repeated requests read progress or the terminal record.
3. After a lost create or send response, reconcile against remote evidence first. If the outcome cannot be established, return Error and flag it for review. Never blindly replay a write or apply the chat client’s retry policy to side effects. A local record alone cannot guarantee exactly-once execution across systems.
4. Resume from the persisted identity and phase after restart. Retrieve the main thread’s final reply for this submission, handling pagination and duplicates while excluding tool outputs and previous messages. Persist the result or reference before reporting success. Terminal reads are repeatable.
5. On timeout or cancellation, request an interrupt and track the local decision separately from remote confirmation. Delivery of the interrupt does not prove execution stopped. Retain unresolved records for reconciliation. Late results cannot overwrite a committed outcome.

### Session state mapping

See [Get Session](https://docs.bailian.console.aliyun.com/zh/model-studio/session-get), [Send Event](https://docs.bailian.console.aliyun.com/zh/model-studio/event-post) and [List Events](https://docs.bailian.console.aliyun.com/zh/model-studio/event-list) for platform fields. The following mappings are proposed plugin policy. **An idle Session alone never proves success.**

| Platform state | Proposed initial behavior |
| --- | --- |
| `running` | Return Running and requeue |
| `idle` with null `stop_reason` | Check submission progress without resending |
| `idle / end_turn` | Return Succeeded after validating and saving this turn’s output. Recheck missing events within the deadline |
| `idle / requires_action` | Tool approval or client tool results may be pending. Unattended mode attempts an interrupt and returns Failed with the required action. No automatic approvals or execution |
| `idle / retries_exhausted` | Return Failed and leave retry decisions to Argo |
| `terminated` | Return Failed for attempts without recorded success. Do not infer success from stop_reason |
| Unknown state, identity conflict or unverifiable submission | Return Error and retain sanitized diagnostics |

## 4. Trade-offs and open decisions

The [Bailian Managed Agents REST API](https://docs.bailian.console.aliyun.com/zh/model-studio/managed-agents-api-overview) reuses existing agents and reduces cluster components. Trade-offs include platform dependence, outbound data transfers and charges. If code must stay private, evaluate both local tools and model endpoints. Choosing `local` alone cannot ensure data residency.

Expanding the controller for every managed workload adds deployment overhead. Removing the local path would break existing workflows. Preserve it and separately decide on migration from `agent` to `local` and any retirement window. Never silently rewrite active attempts.

Three decisions remain before implementation.

- Who owns records, concurrency controls, tenant isolation, retention and cleanup? Keep secrets and unauthorized raw task data out of records.
- Which idempotency keys, event correlation and interrupt confirmation mechanisms can Bailian provide? Block new remote work when storage is unavailable.
- Who triggers timeouts and cancellation once Argo stops polling or removes the plugin Pod? Automatic remote cleanup requires an independent trigger.

## 5. Phased acceptance and rollback

| Phase | Release condition |
| --- | --- |
| P0 existing paths | Preserve `llm` and `agent`. Rerun existing local Kind suites after changes |
| P1 managed protocol | First exercise the state table, reordered and duplicate events, identical parallel inputs, lost acknowledgments, restarts, timeout and cancellation with Kind fixtures. Verify independent deployment without the local backend |
| P1 live validation | After simulations pass, obtain authorization for a minimal Bailian run to verify identity, events, results, interruption and costs. On failure, stop new submissions, reconcile active sessions and roll back while preserving records |
| P2 local path | Review naming migration, isolation and tool permissions separately. Managed delivery can proceed independently |

**This review covers** architectural direction, current boundaries and the validation plan. Managed execution, recovery and independent deployment remain unimplemented and untested.
