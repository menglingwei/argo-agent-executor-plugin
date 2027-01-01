# ADR-0003 · 在 Executor Plugin 内执行 Eino

**已采纳并实施。** 取代 [ADR-0002](0002-argo-container.zh-CN.md) 和 [ADR-0001](0001-runtime-boundaries.zh-CN.md) 中的本地执行方案。[English](0003-in-process.en.md)

## 问题

目标是让 Argo 编排多个步骤，让 Eino 在一个步骤内根据工具结果继续推理。长任务需要及时回复 Argo 的轮询。为此引入第二套调度和状态同步机制会增加部署与故障排查成本。

## 决策

只构建 `agent-executor-plugin`。沿用 `plugin.agent`、内存任务表和 `Running + requeue`。LLM 与 Eino 共同实现 `Runner.Run`，共用模型协议。移除自定义 Controller、Worker、AgentRun 清单、Job 提交逻辑及 Kubernetes SDK。Argo 自身的控制器与 Agent 继续承担编排和轮询。

## 取舍与复审条件

| 选择 | 后果 |
| --- | --- |
| 进程内执行，当前采用 | 同一入口、一次部署。任务共享进程、资源和凭据边界，只开放受控读取。 |
| 原生容器模板，保留为独立工作流选项 | 当任务需要运行测试、写仓库或独立资源限制时，可单独定义 Argo 容器步骤。 |
| 独立 Job 和自建控制器，已撤回 | 可以保留跨进程记录，但需要集群权限、资源清理与状态协调。 |

插件重启后可能重复推理。当业务必须跨重启续跑或调用具有副作用的工具时，先重新评审持久化、幂等与隔离。托管会话仍是设计选项。当前只支持 [两种运行时](../design.zh-CN.md)。
