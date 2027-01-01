# Argo Agent Executor Plugin

[中文设计](docs/design.zh-CN.md) · [中文部署](deploy.md) · [Design](docs/design.en.md) · [Deployment](deploy.en.md)

[ADR-0003 · 单进程执行](docs/adr/0003-in-process.zh-CN.md) · [In-process execution](docs/adr/0003-in-process.en.md)

Argo 编排步骤。插件在同一进程内执行单次模型调用和 [Eino 多轮任务](examples/eino-review.yaml)。工具仅能读取显式输入或调用获准的只读 MCP 工具。任务状态随进程退出而丢失。

Argo orchestrates steps. One executor runs both chat completions and Eino loops with explicit inputs and approved read-only MCP tools. Task state lives in memory.

[![插件内的两种运行时](docs/diagrams/agent.zh-CN.svg)](docs/design.zh-CN.md)

[图与源码 / Diagram sources](docs/diagrams/README.md) · [中文执行时序](docs/diagrams/poll.zh-CN.svg) · [Architecture](docs/diagrams/agent.en.svg) · [Polling sequence](docs/diagrams/poll.en.svg)

一次轮询只读取已有任务的进度。步骤时限覆盖整个模型请求和重试，详见[超时与失败处理](docs/llm-runtime.zh-CN.md)。

A poll reads the active task’s progress. One deadline covers the model call and retries. See [timeouts and failure handling](docs/llm-runtime.en.md).

```yaml
- name: summarize
  plugin:
    agent:
      runtime: llm
      timeout: 30m
      provider: dashscope
      model: "{{workflow.parameters.model}}"
      systemPrompt: "Write concise release notes in Chinese."
      task: "Summarize the changes in this release."
```

上例需要定义工作流参数 model。插件只处理 `plugin.agent`，默认运行时为 `llm`。两种运行时均须填写 `provider`、`model` 和 `task`。每个 Provider 必须配置端点和密钥。成功时读取输出参数 `result`。

Define the workflow parameter model for this example. The executor only handles `plugin.agent`. The runtime defaults to `llm`. Both runtimes require `provider`, `model` and `task`. Configure an endpoint and key for every provider. Read the output parameter `result` on success.

## 提示词 / Prompts

[通用模板](examples/workflow-template-agent-executor.yaml) 的两个入口都支持可选的 `systemPrompt` 和必填的 `task`。默认入口 `agent-exec` 调用 LLM，`eino-exec` 运行只读工具并要求独立的 `taskId`。请勿把密钥放进工作流参数。

Both entry points accept optional `systemPrompt` and required `task`. The default `agent-exec` calls an LLM. Select `eino-exec` for read-only tools and supply a unique `taskId`. Keep secrets out of workflow parameters.

```sh
kubectl -n argo apply -f examples/workflow-template-agent-executor.yaml
argo submit -n argo --from workflowtemplate/agent-executor --serviceaccount argo-workflow \
  -p model="$MODEL" -p outputFormat=text \
  -p systemPrompt="你是 Go 代码审查员。请用中文给出三条建议。" \
  -p task="如何改进 HTTP 客户端的超时处理？"

argo submit -n argo --from workflowtemplate/agent-executor --serviceaccount argo-workflow \
  --entrypoint eino-exec -p model="$MODEL" -p taskId=inventory \
  -p systemPrompt="用中文简要汇报，无文件时说明输入为空。" \
  -p task="调用 list_files 查看根目录 . 并列出可用文件。"
```

## 本地验证 / Local checks

```sh
make build vet
argo lint --offline examples/demo*.yaml examples/workflow-template*.yaml examples/eino-review.yaml
```

[流水线 / Pipeline](examples/demo-agent-pipeline.yaml) · [轮询 / Polling](examples/demo-long-task.yaml) · [通用模板 / WorkflowTemplate](examples/workflow-template-agent-executor.yaml)

## Kind 回归测试 / Kind regression tests

完整回归需要专用 Kind 命名空间，且不能已有 `agent-input` 或 `agent-policy`。下面的命令依次运行示例、提示词、图片和策略测试，会消耗真实模型额度。详见[部署指南](deploy.md#3-验证)。

Use a dedicated Kind namespace without `agent-input` or `agent-policy`. The command runs the example, prompt, image and policy suites and consumes model quota. See [deployment](deploy.en.md#3-verify).

```sh
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

### 示例验收 / Example suite

在本地 Kind 安装[插件及凭据](deploy.md)后，用以下命令验证 [examples](examples/) 下的全部示例。脚本会提交 6 个 Argo Workflow，调用真实模型并消耗额度。限制测试预期为 Failed，其余 5 个应为 Succeeded。

Install the [plugin and credentials](deploy.en.md) on local Kind. This command verifies all examples through six live Workflows and consumes model quota. Only the limits Workflow should fail.

```sh
make kind-examples-test MODEL=deepseek-v4.1-flash
```

提示词专项验收另行执行 `make kind-prompt-test MODEL=deepseek-v4.1-flash`。两条真实推理需同时返回两个独立校验值，空任务应被拒绝。

Run `make kind-prompt-test MODEL=deepseek-v4.1-flash` separately to check independent markers from both messages and rejection of a blank task.

| 示例 / Example | 验收内容 / Check |
| --- | --- |
| [demo-agent-pipeline](examples/demo-agent-pipeline.yaml) | 两次定时暂停、四个推理步骤 / Two timed gates and four model steps |
| [demo-long-task](examples/demo-long-task.yaml) | 异步并行步骤与结果 / Async parallel steps and outputs |
| [demo-result-handoff](examples/demo-result-handoff.yaml) | 普通推理、流式输出、工具读取 / Chat, streaming and file read |
| [eino-review](examples/eino-review.yaml) | 四个 Eino 步骤与两次暂停 / Four Eino agents and two timed gates |
| [workflow-template-agent-executor](examples/workflow-template-agent-executor.yaml) | 临时模板和 JSON 输出 / Temporary template and JSON output |
| [demo-limits](examples/demo-limits.yaml) | 超时和轮数上限的节点消息与日志 / Deadline and turn-limit messages and logs |

### 图片输入 / Image input

通用模板要求显式指定 `model`。传入 `image` 时发送图文消息，省略时仅发送文本。使用支持图片的模型单独验证两条路径。

The reusable template requires an explicit `model`. Supply `image` for multimodal input or omit it for text only. Check both paths with a vision-capable model.

```sh
make kind-image-test MODEL="$MODEL"
```

### Eino 流水线 / Eino pipeline

与 LLM 示例共用相同的 DAG 结构。四个推理步骤各自运行 Eino，使用只读工具。单独验证时执行以下命令。

This follows the same DAG as the gated LLM example. Each model step runs its own Eino loop with read-only tools. To run just this example, use

```sh
make kind-eino-test MODEL=deepseek-v4.1-flash
```

```text
code-review → pause-after-review ┬→ fix-code  ─┬→ pause-after-fix → summary
                                 └→ gen-tests ─┘
```

[输入与参数](deploy.md#5-在插件内运行-eino) · [Inputs and parameters](deploy.en.md#5-run-eino-in-the-plugin)

### 提交时设置预算 / Per-run budgets

准备好 [Eino 输入](deploy.md#5-在插件内运行-eino) 后，可以在提交时调整每个步骤的时限和轮数。省略参数时继承部署配置。

After preparing the [Eino inputs](deploy.en.md#5-run-eino-in-the-plugin), override the per-step budgets when submitting. Omitted values inherit deployment settings.

```sh
argo submit -n argo examples/eino-review.yaml -p model="$MODEL" \
  -p task-timeout=30m -p max-turns=12
```

| 参数 / Parameter | 默认值 / Default | 上限 / Ceiling |
| --- | --- | --- |
| `task-timeout` → `timeout` | `AI_TASK_TIMEOUT` (1h) | `AI_MAX_TASK_TIMEOUT` (24h) |
| `max-turns` → `maxTurns` (Agent) | `AGENT_DEFAULT_MAX_TURNS` (8) | `AGENT_MAX_TURNS` (100) |

在工作流命名空间配置 `agent-policy`。参数超过上限时，节点直接返回 Error。部署配置更新后，新建的 Agent Pod 会采用新值。

Configure `agent-policy` in the workflow namespace. Requests above a ceiling return Error. Updated settings apply to new Agent Pods.
