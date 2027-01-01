# Argo Agent Executor Plugin design

[中文](design.zh-CN.md) | English

## Phase 1 · A shared entry point

The repository and Go module use `argo-agent-executor-plugin`. The binary and image use `agent-executor-plugin`. Argo manages DAG dependencies and step retries. The plugin parses templates and reports node status. The only current runtime, `llm`, runs one chat completion through an OpenAI-compatible API with optional streaming.

- New templates use `plugin.agent`. Existing templates can keep `plugin.ai`. Specifying both keys or an unsupported runtime returns Error. The runtime defaults to llm. Requests for unrelated plugins receive an empty reply.
- HTTP routing and task lookup use the same configuration. Real calls run in the background and return Running immediately. The Agent polls after the requeue interval. Success returns the result parameter. Provider failures return Failed. Mock and echo complete immediately.
- The workflow name and configuration determine the task key. Identical parallel steps can share state. Reading a result removes it. A restart loses in-memory state. Each model HTTP request defaults to a 60-second limit. Cleanup uses age since start, defaulting to 24 hours. Polling cannot extend model requests or guarantee recovery.

## Next phases · Reliable and isolated execution

1. Establish execution identity. Have callers pass the workflow UID, a unique task identifier including the loop index, and the retry number. Combine them into a stable execution key across polls. Verify variable substitution on the target Argo version. Reject durable tasks with missing identifiers.
2. Add per-step timeout and pollInterval. A background context independent of the short HTTP request covers model calls, tools and retries. Stop work on cancellation or expiry. Collect terminal records by completion time only. Budget the workflow deadline for dependencies and retries.
3. Extract Start, Status, Cancel and Result when adding a second runtime. Run a Go Agent SDK in an isolated Kubernetes Job. Evaluate Eino first and keep CLI adapters optional. Isolate tools and workspaces per task and mount only required credentials. Jobs trade startup time and RBAC setup for resource and permission boundaries.
4. Derive the Job name from the execution key. On duplicate creation verify ownership and reconnect. Persist results before reporting success. After restart, reconcile Jobs and results and report unknown state without replaying work. Delete the corresponding Job on cancellation and retain terminal status for repeated polls.

## Acceptance and rollback

Run make test, make vet and make build for phase 1. Check both keys, invalid configurations, distinct task keys and Argo examples. Verify a real Running-to-terminal transition in a cluster separately. To roll back, revert templates to plugin.ai and restore the previous ConfigMap and image. Before enabling tools, verify isolation and recovery under identical parallel inputs, long execution, repeated polls, cancellation and process restart.
