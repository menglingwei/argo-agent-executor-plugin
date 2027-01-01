# ADR-0002 · 本地 Agent 直接使用 Argo 容器模板

中文 · [English](0002-argo-container.en.md) · [当前实现](../design.zh-CN.md) · [前序决策](0001-runtime-boundaries.zh-CN.md)

**历史记录。** 本地执行方案已由 [ADR-0003](0003-in-process.zh-CN.md) 取代。下文描述的旧后端已移除。

## 1. 决策

**一个本地 Agent 步骤直接运行一个普通 Argo 容器模板。** Argo 调度 Pod 并跟踪步骤，容器的主进程 `/worker` 执行一次任务，Eino 在进程内完成多轮推理和工具调用，然后进程写入报告并退出。调用百炼模型仍由 [ai.Provider](../../internal/ai/provider.go) 负责。

| 使用场景 | 工作流作者使用的入口 | 生命周期归属 |
| --- | --- | --- |
| 单次模型调用 | 沿用 `plugin.agent` 和 `runtime: llm` | 插件后台调用，Argo 按 requeue 轮询 |
| 本地 Eino Agent | 目标入口为 `container`，可封装成共享 WorkflowTemplate | Argo 观察 Pod，Worker 运行到完成 |
| 百炼 Managed Agents | 保留 ADR-0001 的远程会话方案，尚未实现 | 平台持有会话，远程提交和恢复另行验证 |

新本地路径不经过 Executor Plugin，不创建 AgentRun 或额外的 Kubernetes Job，不部署自定义控制器。模板已经选择了执行位置，因此无需再填写 `runtime: local`、`engine`、`execution`、`taskId` 或 `pollInterval`。工作流作者只需理解 [Argo 原生模板](https://argo-workflows.readthedocs.io/en/latest/workflow-concepts/)。重复的镜像、权限和挂载配置可以放进 WorkflowTemplate。

## 2. 为什么这样选

直接在插件内运行会让多个任务共享进程和凭据。独立 Job 可以隔离任务，但还需要维护提交、状态同步和清理逻辑。原生容器路径保留每次尝试的 Pod 边界，并让 Argo 管理调度、资源、超时、重试和结果收集。代价是本地 Agent 与 LLM 的 YAML 入口不同。

**保留 Worker 的执行能力，去掉中间调度层。** 现有 Worker 依赖 `REQUEST`、`DEADLINE`、`/input` 和 Pod 终止消息。它尚不支持下方命令参数或输出文件。现有 [Agent 示例](../../examples/eino-review.yaml) 仍依赖 Controller、Job 和 CRD，不能先删除这些资源。

## 3. 最小工作流草案

仅供接口评审。镜像为占位符，示例假定 `agent-input` 中有 `note`，`agent-model` 对应显式指定的供应商。端点与密钥来自部署配置，缺项应在调用前失败。示例只授权列目录和读取文件。

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Workflow
metadata:
  generateName: review-
spec:
  entrypoint: review
  serviceAccountName: argo-workflow
  volumes:
    - name: source
      configMap:
        name: agent-input
    - name: output
      emptyDir: {}
  templates:
    - name: review
      activeDeadlineSeconds: 7200
      container:
        image: example.invalid/agent-worker:proposal
        command: ["/worker"]
        args: ["--provider=dashscope", "--model=qwen-plus", "--task=Review note in /workspace"]
        env:
          - name: MODEL_BASE_URL
            valueFrom:
              secretKeyRef: {name: agent-model, key: base-url}
          - name: MODEL_API_KEY
            valueFrom:
              secretKeyRef: {name: agent-model, key: api-key}
          - name: AGENT_TOOLS
            value: list_files,read_file
        volumeMounts:
          - {name: source, mountPath: /workspace, readOnly: true}
          - {name: output, mountPath: /out}
        resources:
          limits: {cpu: "1", memory: 512Mi}
      outputs:
        parameters:
          - name: result
            valueFrom:
              path: /out/result.txt
```

- Worker 启动后校验参数，复用 [Eino Runner](../../internal/runtime/agent/runtime.go)。多轮工具调用留在同一进程中，每轮无需创建新 Pod。
- 成功前写入非空报告并以 0 退出。故障以非零状态退出，诊断写到标准错误，不输出凭据。下游 DAG 通过 `{{tasks.review.outputs.parameters.result}}` 读取报告，保留现有命名参数。大报告和补丁使用 Artifact。[Argo 输出参数](https://argo-workflows.readthedocs.io/en/latest/walk-through/output-parameters/)
- `activeDeadlineSeconds` 限制步骤执行时长，Worker 收到终止信号后取消模型请求和工具。退出清理只能尽力执行。重试由 Argo 的 `retryStrategy` 显式配置，每次重新开始，可能重复计费或产生副作用。首版不默认重试，不承诺断点恢复。[Argo 超时](https://argo-workflows.readthedocs.io/en/latest/walk-through/timeouts/)
- Worker 无需管理 Job 或 AgentRun 的权限。只读挂载不限制网络外发，模型可能接收文件内容。首版不开放任意 Shell。需单独评估不受信任代码的隔离。

## 4. 迁移和验收

1. 为现有 Worker 增加原生容器入口和文件输出，保留旧调用方式直到迁移完成。不要让工作流作者手动构造控制器内部的 JSON。
2. 先在仅安装 Argo 的本地 Kind 环境使用模拟模型，验证无插件、无自定义控制器、无 AgentRun CRD 时能完成多轮读文件，下游能读取同名结果。检查没有派生 Job，缺少 provider 不发送请求，取消、超时和失败能传递到工作流。再回归现有 LLM。
3. 验证通过后迁移本地示例和共享模板。迁移期间可切回旧模板。存量工作流和执行记录处理完毕后，再决定旧组件的退役时间。不得通过删除 CRD 清理测试数据。

本次仅记录决策。离线检查只能验证工作流结构，Worker 参数、真实推理和运行行为仍待验证。
