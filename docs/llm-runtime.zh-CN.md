# LLM 运行指南

中文 · [English](llm-runtime.en.md) · [部署指南](../deploy.md) · [示例工作流](../examples/demo-long-task.yaml)

**一个步骤有一个执行期限。** Argo Agent 每次只等插件返回当前状态。插件在后台完成模型请求，下一次轮询再交付结果。把轮询间隔从 5 秒改到 30 秒，只会改变状态查询频率，不会给模型增加执行时间。

本文只描述默认 LLM 路径。进程内 Eino 工具调用见[系统设计](design.zh-CN.md)。

## 1. 一个步骤在哪里执行

[![LLM 运行时。Argo Agent 轮询插件，执行器在进程内保存状态，后台客户端访问模型服务。](diagrams/current.zh-CN.svg)](diagrams/current.zh-CN.svg)

图中的虚线框按职责分组。HTTP 入口、执行器、任务表和模型客户端都在 **同一个插件进程** 内。每个真实请求使用后台 goroutine，当前不会为每个步骤创建独立的 Pod。

| 组件 | 职责和边界 |
| --- | --- |
| Argo | 管理 DAG、依赖、暂停和工作流重试。Agent 依据回复中的 `requeue` 再次调用插件。 |
| [HTTP 入口](../internal/server/server.go) | 接收 `POST /api/v1/template.execute`。只处理 `plugin.agent`，未匹配的模板返回空阶段。 |
| [执行器](../internal/plugin/executor.go) | 校验配置，查找或启动任务，保存终态，返回输出参数 `result`。 |
| [模型客户端](../internal/ai/provider.go) | 调用兼容 OpenAI 的 `/chat/completions`。普通模式读取 JSON，流式模式在插件内拼接 SSE 片段。两种模式都在完成后一次性交付文本。 |

**配置与凭据。** [插件清单](../examples/plugin.yaml) 从 Secret 注入 API Key 和 API 根地址。启动时校验 AI_DEFAULT_PROVIDER 指定的主配置，不完整则拒绝启动。模板必须填写 provider，只读取对应的大写环境变量。缺少 provider 时步骤返回 Error，不发起推理。所有配置均须提供端点和密钥。

**访问边界。** 启动时必须能读取非空的 `/var/run/argo/token`。端口 4357 仅供受信任的 Argo Agent 访问。图片仅接受 HTTP(S) 或 data URL。

**图片输入。** 所有模板必须显式提供非空的 `model`。LLM 按 `image` 组装请求，不推断模型能力。省略或传空字符串时仅发送文本。传入图片时将 `image_url` 与文本放入同一条消息。模型是否支持图片由上游服务决定，插件不会丢弃图片并改为纯文本重试。请确认图片允许发送给所选服务。Eino 仍只接受文本。

## 2. 轮询为什么不会重置超时

[![首次请求启动后台任务。轮询只查询状态，截止后任务失败，下一次查询取走终态。](diagrams/poll.zh-CN.svg)](diagrams/poll.zh-CN.svg)

1. 首次匹配时，执行器在锁内登记任务，再启动后台调用。它立即返回 `Running` 和默认的 `requeue: 5s`。后台调用和首次 HTTP 回复可并发发生。
2. 后台任务以独立的 Go Context 设置截止时间。HTTP 请求结束后模型仍可继续生成。每次轮询命中运行中的任务时只读取状态。
3. 后台调用保存文本或错误，再关闭完成通道。下一次轮询读取并删除记录，返回终态并停止请求重新排队。

例如，模型在第 65 秒完成，步骤时限为 90 秒。即使第 65 秒的轮询刚好错过完成信号，后续轮询仍能取回结果。Argo 将结果写回工作流还需时间，因此 UI 上的总耗时可以超过模型调用时长。

| 计时范围 | 默认值 | 影响 |
| --- | --- | --- |
| `plugin.agent.timeout` | 继承 `AI_TASK_TIMEOUT`，默认 `1h`，受 `AI_MAX_TASK_TIMEOUT` 限制（默认 `24h`） | 一个后台任务的总时限，包含请求、读取和退避。显式设置必须为正时长，如 `90s` 或 `30m`。 |
| `AI_REQUEUE_INTERVAL` | `5s` | Agent 再次查询的建议间隔，当前按插件配置。 |
| `AI_MAX_TASK_AGE` | `24h` | 从完成时刻起计算，后续执行请求触发清理。只回收已完成且尚未取走的记录。 |
| 工作流总时限 | 由工作流设置 | `spec.activeDeadlineSeconds` 需覆盖最长依赖链、重试、暂停和状态写回。上游网关也可能先断开连接。 |

**轮询与重试分开计数。** 默认非流式客户端在传输或读取错误、429 和 5xx 时最多重试 3 次，依次等待 1、2、4 秒。流式客户端没有这层自动重试。单次 SSE 响应上限为 4 MiB，缺少 `[DONE]` 或数据损坏会导致步骤失败，避免返回截断的内容。Argo 的步骤重试会再次执行步骤。若上游已经接收请求却未能返回响应，重发请求可能产生重复费用。

## 3. 模板与失败处理

以下片段演示如何把上一步的文本传给下一个 DAG 任务。调用方须在 DAG 中声明依赖，并显式引用输出。仅设置 `dependencies` 只决定顺序。

```yaml
- name: summarize
  dependencies: [code-review]
  template: agent-exec
  arguments:
    parameters:
    - name: model
      value: "{{workflow.parameters.summary-model}}"
    - name: task
      value: "总结审查结果 {{=tasks['code-review'].outputs.parameters.result}}"
```

[真实模型 DAG](../examples/demo-result-handoff.yaml) 将第一步生成的单词交给流式步骤，再把输出文件名传给 Eino。任务名含连字符时使用上面的表达式写法。

[通用模板](../examples/workflow-template-agent-executor.yaml) 和 [DAG 示例](../examples/demo-long-task.yaml) 都使用 `plugin.agent`。这些示例使用默认的 `llm` 运行时。真实请求需要 provider、model 和 task。

| 观察到的现象 | 含义和处理 |
| --- | --- |
| 空阶段 | 未匹配插件。检查模板键名。没有其他插件处理时，节点可能一直处于 Pending。 |
| `Error` | 配置无效，例如 `timeout: 0s` 或未知 runtime。先修正模板。 |
| `Running` | 后台任务仍在执行。检查节点消息中的耗时和插件轮询间隔。 |
| `Failed` | 请求失败、响应没有候选项或触发时限。先检查 message 和上游是否已处理请求。 |
| `Succeeded` | 从 `outputs.parameters.result` 读取文本。 |

**当前不能保证每个节点只调用模型一次。** 任务键由工作流命名空间、名称、UID和 agent 配置摘要组成。同一工作流中两个参数完全相同的并行节点可能共享记录。第一个读取终态的请求会删除记录，后续请求可能重新启动推理。插件重启也会丢失任务表。对于有写入副作用的工具，这些限制必须先解决。

## 4. 本地 Kind 验收

按[部署指南](../deploy.md)设置 MODEL，执行 `make kind-test` 和 `make kind-limits-test`。第一组依次核对 NOTE、note 和随机文件内容。第二组要求对应分支分别记录 deadline_exceeded 和 max_turns。两组均调用真实端点并消耗额度，不覆盖小时级负载和重启恢复。
