# Argo Workflows Agent Executor Plugin

[简体中文](README.zh-CN.md) · **English**　|　[User guide](docs/user-guide.en.md) · [Deployment](deploy.en.md) · [Compatibility](docs/compatibility.md) · [Design](docs/design.en.md) · [Publishing to GHCR](docs/release.md)

[![Apache License 2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE) · [Contributing](CONTRIBUTING.md) · [Report a vulnerability](SECURITY.md)

Run a model call or an Eino agent as an Argo Workflows step. Argo handles dependencies, parallelism and retries. The plugin runs the step and returns its final text in the `result` output parameter.

**Tested with Argo Workflows** · `v3.5.15`, `v3.6.19`, `v3.7.18`, `v4.0.17` and `v4.1.8` using plugin `v0.3.1`. See the [test matrix](docs/compatibility.md) for the exact environment and results.

## Quick start

- **Using an existing installation**　Follow the [user guide](docs/user-guide.en.md) to submit a task, verify the response `ARGO_OK` and try a read-only tool. You do not need a local model API key.
- **Installing the plugin**　Follow the [deployment guide](deploy.en.md) to configure credentials, install the plugin and publish the reusable template. Share the namespace, service account and model names with users.

| Task | Template entry point | Runtime |
| --- | --- | --- |
| Summarization, classification, image understanding | `agent-exec` | `llm` · One model call with optional SSE aggregation |
| Reading inputs and reasoning across turns | `eino-exec` | `agent` · Eino loop with read-only tools |

With the `agent-executor` WorkflowTemplate installed, use the Argo CLI, `kubectl` and `jq` against the same cluster. Substitute your namespace, enabled model and service account. This sends one prompt to a live model and may incur charges.

```sh
export NS=argo MODEL=deepseek-v4.1-flash
WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p outputFormat=text -p task-timeout=2m \
  -p task='Return only ARGO_OK without punctuation.')
argo wait -n "$NS" "$WF"
kubectl -n "$NS" get workflow "$WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .outputs.parameters[] | select(.name=="result") | .value'
```

Look for `Succeeded` followed by `ARGO_OK`. In the [three-step example](examples/demo-result-handoff.yaml), each output becomes the next step’s input. Eino uses the streamed text as a filename. The [test procedure](docs/compatibility.md) creates a random note and checks that the tool returns its contents.

```mermaid
flowchart LR
    A["generate · LLM"] -->|NOTE| B["stream · SSE"]
    B -->|note| C["read · Eino"]
    C --> D["read_file → result"]
```

Observed on Kind · Argo Workflows `v4.1.8` · `agent-live-vkrlz`

```text
generate  Succeeded  NOTE
stream    Succeeded  note
read      Succeeded  2 turns, file contents verified
```

## Author a workflow

This step belongs in `spec.templates`. Define the workflow parameter `model` first. See the [handoff example](examples/demo-result-handoff.yaml) for a complete workflow.

```yaml
- name: summarize
  plugin:
    agent:
      runtime: llm
      provider: dashscope
      model: "{{workflow.parameters.model}}"
      systemPrompt: "Summarize the change in one sentence."
      task: "Added system prompts and fixed timeout logging."
      timeout: 10m
```

Both runtimes require `provider`, `model` and `task`. The `systemPrompt` is optional. A custom Agent step also needs a unique `taskId` and a list of `tools`. The [reusable template](examples/workflow-template-agent-executor.yaml) selects `dashscope` and supplies tools for the Eino entry point.

## Architecture

![LLM and Eino in one process](docs/diagrams/agent.en.svg)

Polling does not reset the deadline. The plugin keeps task state in memory. A restart may repeat inference and incur additional charges. Only send approved data to the model.

[Polling sequence](docs/diagrams/poll.en.svg) · [Timeouts and failures](docs/llm-runtime.en.md) · [Architecture decision](docs/adr/0003-in-process.en.md) · [Diagram sources](docs/diagrams/README.md)

## Examples and verification

| Example | What it demonstrates |
| --- | --- |
| [demo-agent-pipeline](examples/demo-agent-pipeline.yaml) | Four LLM steps and two timed pauses |
| [demo-long-task](examples/demo-long-task.yaml) | Parallel requests and result aggregation |
| [demo-result-handoff](examples/demo-result-handoff.yaml) | Generation, streaming and file lookup |
| [eino-review](examples/eino-review.yaml) | Four multi-turn Agent steps. [Prepare inputs](deploy.en.md#5-run-eino-in-the-plugin) first. |
| [demo-limits](examples/demo-limits.yaml) | Intentionally reaches both limits. Expect Failed. |

Development requires Go 1.26 or later.

```sh
make build vet test
argo lint --offline examples/demo*.yaml examples/workflow-template*.yaml examples/eino-review.yaml
```

Run the full suite in a dedicated Kind namespace without `agent-input` or `agent-policy`. It submits 16 Workflows and consumes model quota. See [deployment checks](deploy.en.md#3-verify) for individual suites.

```sh
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

## License

Copyright 2027 Menglingwei and contributors. Original project code and documentation are licensed under the [Apache License 2.0](LICENSE). See [NOTICE](NOTICE), [third-party texts](THIRD_PARTY_NOTICES.txt) and [distribution notes](licenses/README.md) for separate terms covering dependencies, the certificate bundle and diagrams.
