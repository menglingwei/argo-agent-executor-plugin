# LLM runtime guide

[中文](llm-runtime.zh-CN.md) · English · [Deployment](../deploy.en.md) · [Example workflow](../examples/demo-long-task.yaml)

**Each step has one execution deadline.** Argo Agent waits only for a status response. The plugin runs the model request in the background and delivers its result on a later poll. Changing the poll interval from 5 to 30 seconds changes how often the Agent checks progress. The model gets the same time budget.

This guide covers the default LLM path. See the [system design](design.en.md) for in-process Eino.

## 1. Where a step runs

[![LLM runtime. Argo Agent polls the plugin, the executor tracks tasks in memory, and a background client calls the model API.](diagrams/current.en.svg)](diagrams/current.en.svg)

The dashed boxes group responsibilities. The HTTP handler, executor, task map and model client all run **inside one plugin process**. A goroutine handles each real request. The current implementation does not create a Pod per step.

| Component | Responsibilities and limits |
| --- | --- |
| Argo | Manages DAG dependencies, suspension and workflow retries. The Agent schedules the next plugin call using the returned `requeue` interval. |
| [HTTP handler](../internal/server/server.go) | Accepts `POST /api/v1/template.execute`. Handles only `plugin.agent` and returns an empty phase for other templates. |
| [Executor](../internal/plugin/executor.go) | Validates configuration, looks up or starts tasks, records terminal status and returns the `result` parameter. |
| [Model client](../internal/ai/provider.go) | Calls the OpenAI-compatible `/chat/completions` endpoint. It reads JSON or assembles SSE chunks in the plugin. Both modes deliver the full text upon completion. |

**Credentials and endpoints.** The [plugin manifest](../examples/plugin.yaml) injects the API key and API root from a Secret. An incomplete primary profile named by AI_DEFAULT_PROVIDER prevents startup. Each template must specify a provider to select its own uppercase environment variables. Omission yields Error before inference. Every profile requires an endpoint and a key.

**Access boundary.** Startup requires a nonempty token in `/var/run/argo/token`. Restrict port 4357 to trusted Argo callers. Images must use HTTP(S) or data URLs.

**Image input.** Every template requires an explicit, nonblank `model`. The LLM runner builds a text-only message when `image` is absent or empty. Otherwise it sends `image_url` alongside text regardless of model name. The provider determines support. The plugin never retries by dropping the image. Only send images approved for the selected service. Eino remains text-only.

## 2. Why polling preserves the deadline

[![The first request starts background work. Polls read progress. Expiry fails the task and the next poll collects the terminal result.](diagrams/poll.en.svg)](diagrams/poll.en.svg)

1. On the first match, the executor registers a task under a lock and starts a goroutine. It returns `Running` with the default `requeue: 5s`. The first HTTP reply and the background request can run concurrently.
2. The goroutine creates a Go context with its own deadline. Generation continues after the polling request ends. A poll that finds an active task only reads its status.
3. The goroutine stores the text or error and closes the completion channel. The next poll reads and removes the record, then returns the terminal phase without requesting another poll.

For example, a model may finish after 65 seconds with a 90-second deadline. If the poll at second 65 just misses the completion signal, a later poll still retrieves the result. Argo also needs time to update the workflow, so the UI may show a longer elapsed time than the inference itself.

| Timer | Default | Effect |
| --- | --- | --- |
| `plugin.agent.timeout` | Inherits `AI_TASK_TIMEOUT` (default `1h`), capped by `AI_MAX_TASK_TIMEOUT` (default `24h`) | Covers the request, reads and retry backoff for one background task. Supply a positive duration such as `90s` or `30m`. |
| `AI_REQUEUE_INTERVAL` | `5s` | Suggested interval between Agent polls, configured per plugin. |
| `AI_MAX_TASK_AGE` | `24h` | Starts at completion. Subsequent execution requests collect expired, unread terminal records. |
| Workflow deadline | Set by the workflow | Allow time in `spec.activeDeadlineSeconds` for the longest dependency chain, retries, pauses and status updates. An upstream gateway may disconnect earlier. |

**Polls and retries have separate costs.** The default non-streaming client retries transport or read failures, HTTP 429 and 5xx up to three times, waiting 1, 2 and 4 seconds. The streaming client has no equivalent retry loop. Each SSE response is limited to 4 MiB. Malformed data or a missing `[DONE]` fails the step to prevent partial delivery. An Argo step retry executes the step again. A provider that accepted a request but lost its response may charge for another attempt.

## 3. Templates and failures

To pass text between DAG tasks, declare the dependency and reference the upstream output explicitly. Setting `dependencies` alone controls order.

```yaml
- name: summarize
  dependencies: [code-review]
  template: agent-exec
  arguments:
    parameters:
    - name: model
      value: "{{workflow.parameters.summary-model}}"
    - name: task
      value: "Summarize the review {{=tasks['code-review'].outputs.parameters.result}}"
```

The [live DAG](../examples/demo-result-handoff.yaml) passes a generated word to a streaming step. The resulting filename is passed to Eino. For hyphenated names use the expression syntax above.

The [reusable template](../examples/workflow-template-agent-executor.yaml) and [DAG example](../examples/demo-long-task.yaml) use `plugin.agent`. These examples use the default `llm` runtime. Real requests require provider, model and task.

| Observation | Meaning and action |
| --- | --- |
| Empty phase | No match. Check the plugin key. The node may stay Pending if no other plugin handles it. |
| `Error` | Invalid configuration, such as `timeout: 0s` or an unknown runtime. Fix the template first. |
| `Running` | Background work continues. Check elapsed time in the node message and the configured polling interval. |
| `Failed` | A request failed, a response lacked choices or the deadline expired. Check the message and whether the provider accepted the request. |
| `Succeeded` | Read `outputs.parameters.result`. |

**The executor cannot guarantee one model call per node.** The task key combines the workflow namespace, name and UID with a digest of the agent configuration. Parallel nodes with identical parameters in a workflow may share a record. The first read removes a terminal record, so later calls may start inference again. Restarting the plugin also loses the map. Address these limits before allowing tools that modify external state.

## 4. Local Kind acceptance

Follow the [deployment guide](../deploy.en.md) and run `make kind-test` and `make kind-limits-test` with MODEL set. Verify NOTE, note and the random file contents in order. The second Workflow must report deadline_exceeded and max_turns in the corresponding branches. Both runs use a real endpoint and consume quota. They do not measure hour-long capacity or restart recovery.
