# Argo Workflows Agent Executor Plugin 系统设计

[English](design.en.md) · [ADR-0003](adr/0003-in-process.zh-CN.md) · [部署指南](../deploy.md) · [LLM 时序与失败处理](llm-runtime.zh-CN.md)

## 1. 执行边界

Argo 决定哪个步骤可以开始、何时重试和如何消费输出。插件负责一次尝试的输入校验、截止时间和状态交付。Eino 在步骤内决定下一轮调用哪个工具、何时提交最终报告。

![两个运行时共用执行器与模型协议](diagrams/agent.zh-CN.svg)

[插件入口](../cmd/agent-executor-plugin/main.go)在 Argo Agent Pod 内作为 sidecar 运行。图中执行器、运行时、Provider 和本地工具都在此进程中。MCP 服务和模型端点在进程外。插件自身无需 Kubernetes 客户端或创建 Job 的权限。Argo Agent 仍需访问 WorkflowTaskSet。

## 2. 模板与模型协议

| `plugin.agent` 字段 | 默认 `runtime: llm` | `runtime: agent` |
| --- | --- | --- |
| `provider` | 显式指定真实模型配置 | 显式指定真实模型配置 |
| `model`、`task` | 两项均必填 | 必填，模型需支持工具调用 |
| `systemPrompt` | 可选，作为首条 system 消息 | 可选，与内置工具安全指令合成一条 system 消息 |
| `image` | 有值即发送图片和文本，模型名称不参与判断 | 仅支持文本 |
| `stream` | 聚合 SSE 文本 | 同时按索引合并交错的工具参数 |
| `timeout` | 默认 1h，上限默认 24h | 同 LLM |
| `taskId`、`attempt` | 使用工作流信息与配置摘要 | 必填任务标识和默认值为 `"0"` 的尝试序号 |
| `tools`、`maxTurns` | 不执行工具 | 选择 1 到 16 项，默认 8 轮，上限默认 100 |

两条路径都使用 [Runner](../internal/runtime/runtime.go) 和 [ai.Provider](../internal/ai/provider.go)。启动时校验 `AI_DEFAULT_PROVIDER`，执行时按模板名称读取 `AI_<NAME>_BASE_URL` 和 `AI_<NAME>_API_KEY`。主配置不会填补缺失的模板字段。[Eino 适配器](../internal/runtime/agent/model.go)转换工具定义、对话历史与调用 ID。每轮最多 8 次工具调用，顺序执行。最后一轮仍要求工具则失败。协议层重试占用时间预算，不增加推理轮数。

[执行策略](../internal/plugin/policy.go)在启动时校验。登记任务前，执行器将空字段替换为部署默认值，拒绝超过[部署上限](../deploy.md)的参数。Runner 接收已解析的轮数预算，时限由 Context 统一管理。

未传或仅含空白的系统提示词视为省略。task 必须包含非空白文本，始终作为 user 消息，图文和流式请求也遵循此规则。Eino 在各轮保留工具安全指令，systemPrompt 与 task 各自最多 32 KiB。更改系统提示词会改变尝试的输入摘要。系统指令由可信工作流作者设置，上游输出放入 task 作为数据。工具权限独立校验。

## 3. 一次尝试如何完成

![提交、轮询与截止时间](diagrams/poll.zh-CN.svg)

示例 [Eino 流水线](../examples/eino-review.yaml) 与带暂停的 LLM 流水线共用相同的 DAG 结构。审查步骤列出输入并读取 users.go。修复和测试生成步骤通过 `{{=tasks['code-review'].outputs.parameters.result}}` 接收审查结果，并分别读取源码。汇总步骤整合两份输出，从 note 读取发布编号。Argo 传递步骤输出，Eino 在每次尝试内管理工具调用与对话历史。

1. [执行器](../internal/plugin/executor.go)校验输入，在锁内登记任务。首次回复 `Running` 和 `requeue`，默认 5 秒。轮询只检查完成信号。
2. 后台调用的截止时间覆盖全部模型请求、工具和退避。结束一次 HTTP 请求不会取消任务。进程收到终止信号时取消根 Context。停止轮询本身不会中止执行。
3. 完成后发布终态。配置或身份错误返回 `Error`。执行错误、超时、轮数耗尽返回 `Failed`。达到轮数上限时，节点消息包含生效的 `maxTurns` 值，日志记录 `reason=max_turns`。仅在 `Succeeded` 时消费 `result`。
4. Agent 以 Workflow UID、`taskId`、`attempt` 定位记录。同键异参返回 `Error`。并行循环须把迭代标识写入 `taskId`，Argo 重试须传 `attempt: "{{retries}}"`，否则可能复用失败结果。
5. LLM 终态首次读取后移除，同参并行节点可能共用任务。Agent 终态保留至完成后 `AI_MAX_TASK_AGE`（默认 24h），由后续请求清理。进程退出或记录过期后再次请求可能重新计费。没有断点续跑保证。

## 4. 共享进程的权限边界

- [本地工具](../internal/runtime/agent/tools.go)只读启动时注入的 `AGENT_INPUT_*` 快照。`/workspace` 是逻辑名称。`filesystem` 展开为 `list_files` 和 `read_file`，只允许单层文件名，最多列出 256 项，单次结果上限 16 KiB。禁止写文件、Shell、Git 和读取插件路径。LLM 图片仅接受 HTTP(S) 或 data URL。
- [MCP](../internal/runtime/agent/mcp.go) 要求部署端配置地址、明确授权 `mcp_<name>`，服务端还须声明 `readOnlyHint`。该声明无法强制远端行为。只接入可信服务并限制配置写权限。输入和工具结果可能传给模型。
- 同一进程中的任务共享资源与配置。禁止将不同信任域的敏感数据放入公共输入。需要执行代码或独立资源边界的工作使用单独的 Argo 容器步骤。

## 5. 验收

在本地 Kind 执行 `make kind-examples-test MODEL=<模型名>`，通过 Argo Workflow 验证[全部示例](../README.zh-CN.md)。[正向验收](../testdata/kind/test.sh)检查普通推理、SSE、DAG 参数传递和 Eino 文件读取。[负向验收](../testdata/kind/limits.sh)核对一秒超时与轮数耗尽的节点状态及插件日志。模拟响应和直接调用模型 API 均不能替代验收。MCP 需要另行接入真实服务并通过工作流验证。

两种运行时都只在节点错误中报告受控的失败原因和可用的 HTTP 状态码。供应商响应正文不会写入节点错误或日志。完整回归见[部署指南](../deploy.md#3-验证)。
