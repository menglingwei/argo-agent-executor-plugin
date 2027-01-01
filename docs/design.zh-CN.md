# Argo Agent Executor Plugin 设计

中文 | [English](design.en.md)

## 第一阶段 · 统一入口

仓库和 Go 模块名为 `argo-agent-executor-plugin`，可执行文件和镜像名为 `agent-executor-plugin`。Argo 负责 DAG 依赖和步骤重试。插件负责解析模板和返回节点状态。当前唯一运行时 `llm` 通过 OpenAI 兼容接口执行一次对话请求，可流式接收。

- 新模板使用 `plugin.agent`。旧模板可继续使用 `plugin.ai`。两者同时出现或请求不支持的 runtime 时返回 Error。省略 runtime 使用 llm。其他插件的请求返回空结果。
- HTTP 入口和任务键选择同一份配置。真实请求在后台运行，首次返回 Running，Agent 按 requeue 再次调用。成功时输出参数 result，调用失败时返回 Failed。mock 和 echo 立即返回。
- 当前任务键取决于工作流名和配置内容。相同配置的并行步骤可能共享状态。结果读取后即删除，进程重启会丢失状态。默认每次模型 HTTP 请求上限 60 秒，状态按启动时间清理，默认 24 小时。轮询不能延长模型请求或保证任务恢复。

## 后续阶段 · 可靠执行与隔离

1. 先落实每次执行的身份。由调用方传入工作流 UID、唯一任务标识（含循环序号）和重试序号，组合成执行键。轮询复用该键。先验证目标 Argo 版本的变量替换。缺少必要标识时拒绝启动需持久化的任务。
2. 增加每步 timeout 和 pollInterval。后台上下文覆盖模型请求、工具和重试，独立于短 HTTP 请求。取消或超时终止执行，只按完成时间回收终态。工作流总时限要覆盖依赖链和重试。
3. 引入第二个运行时时再提取 Start、Status、Cancel、Result 接口。在独立 Kubernetes Job 中运行 Go Agent SDK，优先评估 Eino。CLI 作为可选适配器。工具执行和工作目录按任务隔离，凭据按需挂载。Job 增加启动成本和 RBAC 配置，换取独立的资源与权限边界。
4. 以执行键确定 Job 名，重复创建时校验归属并重新连接。将结果写入持久存储后再报告成功。重启后查询 Job 和结果，状态不明时报告错误，避免盲目重放。取消时删除对应 Job，保留终态供重复轮询。

## 验收与回退

第一阶段运行 make test、make vet、make build，检查新旧入口、非法配置、不同任务键及 Argo 示例。集群中还需验证真实请求的 Running 到终态。回退前将模板恢复为 plugin.ai，并恢复原 ConfigMap 和镜像。后续阶段须用同参并行、长时间运行、重复轮询、取消及进程重启场景验证任务隔离和恢复，再开放工具执行。
