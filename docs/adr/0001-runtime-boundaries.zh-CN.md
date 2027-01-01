# ADR-0001 · Argo 执行插件的职责边界与托管优先策略

中文 · [English](0001-runtime-boundaries.en.md) · [现行系统设计](../design.zh-CN.md)

**历史记录。** 本地执行方案已由 [ADR-0003](0003-in-process.zh-CN.md) 取代。下文描述的旧后端已移除。

## 1. 决策与动机

项目定位为面向 Argo Workflows 的通用 AI 与 Agent 执行插件。**Argo 编排步骤，插件跟踪每次执行，Agent 运行时决定步骤内部如何完成任务。** 优先接入百炼 Managed Agents，保留单次模型调用和已有的本地 Eino 实现。插件不负责建设智能体管理平台。

以两小时的代码审查为例，工作流需要从短轮询中得到进度，在插件重启后找到原任务，最后把报告交给下一步。团队若已在百炼配置好工具和沙箱，就应能直接引用该智能体。只有需要私有工作区或本地执行控制的任务才需要部署本地后端。

| 优先级与目标模式 | 谁执行推理与工具 | 插件负责什么 | 当前可用性 |
| --- | --- | --- | --- |
| P0 · `llm` | 模型服务完成一次对话 | 保留 [ai.Provider](../../internal/ai/provider.go)、后台调用和轮询 | 已有，默认模式。任务表在内存中 |
| P1 · `managed` | 首选百炼 Managed Agents，平台维护会话、工具和沙箱 | 通过 Go REST 客户端创建会话、提交事件、查询和交付 | 下一阶段，尚未实现 |
| P2 · `local` | 自管 Worker 内的 Eino 执行循环，模型仍可在云端 | 保留现有 Job 隔离和结果回收，暂停扩建 | 现有名称为 `agent`，详见[示例](../../examples/eino-review.yaml) |

**独立部署是验收条件。** 仅启用托管模式时，无需安装 Eino、Agent Controller、Worker Job 或 AgentRun CRD，也无需提供无关的聊天模型凭据。现有[启动校验](../../internal/plugin/provider.go)按聊天模型配置检查主供应商，实施时需按启用的运行时校验。托管恢复仍需持久化执行记录，存储方案待定。

## 2. 接口边界

- **Argo** 决定 DAG、并行、步骤重试和工作流总时限。新的重试可以产生新的费用。
- **Executor Plugin** 校验模板，关联执行身份，管理截止时间，把运行时状态映射成 Argo 阶段并交付 `outputs.parameters.result`。Runtime Manager 是插件内部职责，无需单独部署服务。
- **Runtime** 定义执行方式。`engine` 仅指定本地循环实现。`provider` 标识由部署配置注册的服务，所有模板必须显式填写。禁止自动回退、模板内密钥和任意端点。
- **Provider** 按协议分工。LLM 和本地 Eino 继续共享聊天接口。托管客户端封装 Session 与 Event API，避免把会话管理塞进 `ChatCompletion`。新托管厂商应适配同一生命周期。

### 模板草案

[当前解析器](../../internal/plugin/executor.go) 只接受 `llm` 和 `agent`。下面第一段沿用现有语法，后两段用于评审，当前版本不可提交。`taskId` 用于区分相同参数的并行步骤。

```yaml
plugin:
  agent:
    runtime: llm
    provider: dashscope
    model: qwen-plus
    task: 总结提供的发布说明。
    timeout: 10m
```

```yaml
plugin:
  agent:
    runtime: managed
    provider: bailian
    taskId: review-api
    agentId: agent_xxxx
    task: 审查已配置仓库中的 API 变更。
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
    task: 阅读 note 并总结发现。
    tools: [list_files, read_file]
    workspace: /workspace
    maxTurns: 8
    timeout: 10m
```

百炼端预先配置模型、工具、Skills 和可访问的仓库。`agentId` 映射为 `agent.id`，创建会话必需的 `environment_id` 由部署侧按供应商绑定。任务文本不会自动上传本地代码。模板不得切换到未授权的 Agent 或环境。详见[创建 Session](https://docs.bailian.console.aliyun.com/zh/model-studio/session-create)。

## 3. 一次尝试的生命周期

以下为插件调度边界的概念接口。已有 [Runner.Run](../../internal/runtime/runtime.go) 可以继续承担单次执行，外层适配异步生命周期。

```go
type Runtime interface {
    Start(ctx context.Context, req *Request) (*Execution, error)
    Poll(ctx context.Context, execution *Execution) (*Status, error)
    Cancel(ctx context.Context, execution *Execution) error
}
```

| 操作 | LLM | Managed | Local |
| --- | --- | --- | --- |
| `Start` | 登记后台请求 | 为本次尝试创建独立 Session，保存 ID 后发送一次消息 | 复用 AgentRun 的提交逻辑 |
| `Poll` | 查询内存任务 | 查询会话和本次提交对应的事件 | 读取控制器回写的状态 |
| `Cancel` | 取消任务上下文 | 请求平台中断并核实结果 | 请求取消，由控制器删除 Job |

每次 RPC 的 Context 约束本次请求。任务的绝对截止时间从首次登记起计算，包含创建、等待和取结果。`pollInterval` 仅决定建议的 `requeue` 间隔，轮询不会延长期限。单次 HTTP 请求结束不代表任务取消。

### 托管执行与恢复

1. 按命名空间、Workflow UID、`taskId` 和 `attempt` 标识尝试，沿用现有执行键思路。循环任务包含迭代标识，重试可传 `attempt: "{{retries}}"`，默认 `"0"`。以原子操作登记身份、请求摘要和截止时间。同键异参返回 Error。
2. 创建前记录意图，创建后先保存 Session ID，再发送用户消息。保存提交阶段以及可用于关联本轮的事件标识或游标。并发轮询只能有一个提交者。重复请求读取已有进度或终态。
3. 创建或发送后若响应丢失，先核对远端记录。无法证明提交结果时返回 Error 并标记需核对，禁止盲目重发。不得把聊天客户端的自动重试策略直接用于有副作用的写请求。跨系统无法仅靠本地记录保证恰好一次。
4. 插件重启后根据已保存的身份和阶段继续查询。对照本次提交读取主线程最终回复，处理分页和重复事件，排除工具输出和旧消息。先持久化结果或引用，再报告成功。终态可重复读取。
5. 超时或收到取消信号后请求中断，记录本地决定和远端确认状态。中断请求送达不等于远端已停止。没有确认时保留待核对记录，迟到结果不能覆盖已提交的终态。

### Session 状态映射

平台字段以[获取 Session](https://docs.bailian.console.aliyun.com/zh/model-studio/session-get)、[发送 Event](https://docs.bailian.console.aliyun.com/zh/model-studio/event-post) 和[列出 Event](https://docs.bailian.console.aliyun.com/zh/model-studio/event-list) 为准。下表是建议的插件策略。**仅凭 `idle` 不能判定成功。**

| 平台状态 | 首版建议 |
| --- | --- |
| `running` | 返回 Running 和 requeue |
| `idle` 且 `stop_reason` 为空 | 对照提交阶段继续检查，不重复发送 |
| `idle / end_turn` | 取得本轮有效最终输出且持久化后返回 Succeeded。事件尚未可见时限时重查 |
| `idle / requires_action` | 可能等待工具审批或客户端工具结果。首版无人值守模式不自动批准或执行，尝试中断并返回 Failed，说明所需操作 |
| `idle / retries_exhausted` | 返回 Failed，是否重试由 Argo 决定 |
| `terminated` | 未交付成功的尝试返回 Failed，不依赖 stop_reason 推断成功 |
| 未知状态、身份冲突、无法核对的提交 | 返回 Error，保留脱敏诊断信息 |

## 4. 取舍与尚待决定的问题

选择[百炼托管 REST API](https://docs.bailian.console.aliyun.com/zh/model-studio/managed-agents-api-overview) 可复用现成智能体，减少集群组件。代价是平台依赖、外部数据传输与计费。私有代码无法出域时应评估本地工具及模型端点，`local` 本身不保证数据留在集群。

继续扩建本地控制器会让托管用户承担额外部署成本。直接删除本地路径则会破坏现有工作流。保留现状，并在后续单独决定 `agent` 到 `local` 的迁移与退役窗口。不得静默改写存量任务。

实施前需要明确三点。

- 谁持有执行记录，如何实现并发写入保护、租户隔离、结果保留和清理。不得记录密钥或未经授权的任务原文。
- 百炼是否支持创建和提交的幂等键、如何关联最终事件、如何验证中断。存储不可用时禁止启动新的远端任务。
- Argo 停止轮询或删除插件 Pod 后，谁还能触发超时与取消。没有独立触发机制时不能承诺自动清理远端任务。

## 5. 分阶段验收与回退

| 阶段 | 放行条件 |
| --- | --- |
| P0 现有路径 | 保留 `llm` 和 `agent`，变更后在本地 Kind 重跑既有回归 |
| P1 托管协议 | 先用 Kind 模拟服务覆盖状态表、错序与重复事件、并行同参、提交响应丢失、重启、超时和取消。验证无本地后端的独立部署 |
| P1 真实验证 | 模拟通过后，获得授权再用最小百炼任务核对身份、事件、结果、取消及费用。失败时停止新提交，核对在途会话后回退，保留执行记录 |
| P2 本地路径 | 单独评审命名迁移、隔离和工具权限。无需等待 P2 才能交付托管模式 |

**本次验收范围**为架构方向、现状边界与验证计划。托管链路、故障恢复和独立部署尚未实施或实测。
