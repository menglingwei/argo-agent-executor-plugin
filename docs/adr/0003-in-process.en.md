# ADR-0003 · Run Eino inside the executor plugin

**Accepted and implemented.** Supersedes the local execution decisions in [ADR-0002](0002-argo-container.en.md) and [ADR-0001](0001-runtime-boundaries.en.md). [中文](0003-in-process.zh-CN.md)

## Problem

Argo orchestrates steps. Eino uses tool results to plan subsequent turns within a step. Long tasks need prompt responses to Argo polls. Another scheduler and state reconciliation loop add operational overhead.

## Decision

Build only `agent-executor-plugin`. Reuse `plugin.agent`, the in-memory task table and `Running + requeue`. LLM and Eino implement `Runner.Run` and share the model protocol. Remove the custom controller, worker, AgentRun manifests, Job submission logic and Kubernetes SDK. Argo retains its own controller and agent.

## Consequences

| Option | Trade-off |
| --- | --- |
| In process, selected | One entry point and deployment. Tasks share resources and credentials, so tools are restricted to controlled reads. |
| Native container template, optional workflow step | Use a separate Argo container step for test execution, repository writes or dedicated resource limits. |
| Job and custom controller, retired | Durable attempt records require extra permissions, cleanup and state reconciliation. |

A restart can repeat inference. Revisit persistence, idempotency and isolation before supporting durable resumption or tools with side effects. Managed sessions remain a proposal. Only [two runtimes](../design.en.md) are implemented.
