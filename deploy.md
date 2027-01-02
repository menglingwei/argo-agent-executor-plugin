# Argo Workflows Agent Executor Plugin · 部署指南

[中文](deploy.md) | [English](deploy.en.md)

先下载项目，再从仓库根目录执行下文的命令。

```sh
git clone https://github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin.git
cd argo-workflows-agent-executor-plugin
```

## 1. 接入 Argo Workflows

在仓库根目录操作，准备 kubectl、argo 和 jq。直接使用 GHCR 镜像无需 Go、Docker 或 Kind。先看[版本实测记录](docs/compatibility.md)。下文以工作流和控制器同在 `argo` 为例。分开部署时，确保控制器监听工作流命名空间，并将 RBAC、Secret、插件 ConfigMap 和模板放在工作流命名空间。只在可信命名空间启用插件，能提交任意 Pod 或 Workflow 的用户可能使用该命名空间的模型凭据。

### 已有集群

从上游 [Argo Workflows Releases](https://github.com/argoproj/argo-workflows/releases) 安装过 Argo 的用户可直接沿用现有安装。先找到实际的控制器 Deployment，再按实际值设置变量。官方安装清单通常使用 `workflow-controller`，下文 Helm 示例使用 `argo-workflows-workflow-controller`。

```sh
kubectl config current-context
kubectl get deploy -A -o custom-columns='NAMESPACE:.metadata.namespace,NAME:.metadata.name,IMAGES:.spec.template.spec.containers[*].image'
kubectl get crd workflows.argoproj.io workflowtemplates.argoproj.io workflowtasksets.argoproj.io
export NS=argo CTRL_NS=argo CTRL=workflow-controller
CTRL_SA=$(kubectl -n "$CTRL_NS" get deploy "$CTRL" -o jsonpath='{.spec.template.spec.serviceAccountName}')
echo "$CTRL_SA"
kubectl -n "$CTRL_NS" get deploy "$CTRL" -o json |
  jq '.spec.template.spec.containers[].env[]? | select(.name=="ARGO_EXECUTOR_PLUGINS")'
kubectl -n "$NS" get sa argo-workflow --ignore-not-found
kubectl -n "$NS" get secret argo-workflow.service-account-token --ignore-not-found
```

检查 [Executor Plugins](https://argo-workflows.readthedocs.io/en/latest/executor_plugins/) 开关。若未启用，Helm 或 GitOps 环境应合并到原配置，保留其他环境变量。直接管理 Deployment 时可执行以下命令，会滚动更新控制器。

```sh
kubectl -n "$CTRL_NS" set env deployment/"$CTRL" ARGO_EXECUTOR_PLUGINS=true
kubectl -n "$CTRL_NS" rollout status deployment/"$CTRL"
```

### 全新集群可选 Helm 安装

已有 Argo 请跳过。以下命令安装 Chart 2.0.23 和 Argo Workflows v4.1.8。安装后直接进入[权限检查](#权限检查)。该配置创建长期 Token Secret，使用前确认集群策略允许。

```sh
helm repo add argo https://argoproj.github.io/argo-helm
helm repo update argo
helm install argo-workflows argo/argo-workflows --version 2.0.23 \
  --namespace argo --create-namespace \
  --set 'controller.workflowNamespaces[0]=argo' \
  --set 'controller.extraEnv[0].name=ARGO_EXECUTOR_PLUGINS' \
  --set-string 'controller.extraEnv[0].value=true' \
  --set workflow.serviceAccount.create=true \
  --set workflow.serviceAccount.createSecret=true \
  --set workflow.rbac.create=true \
  --set workflow.rbac.agentPermissions=true

export NS=argo CTRL_NS=argo CTRL=argo-workflows-workflow-controller
kubectl -n "$CTRL_NS" rollout status deployment/"$CTRL"
CTRL_SA=$(kubectl -n "$CTRL_NS" get deploy "$CTRL" -o jsonpath='{.spec.template.spec.serviceAccountName}')
kubectl -n "$NS" get sa argo-workflow
kubectl -n "$NS" get secret argo-workflow.service-account-token
```

## 2. 权限与安装

插件容器禁用了 ServiceAccount Token 自动挂载，通过环境变量获取模型配置，无需给它读取 Secret、创建 Pod 或 Job 的权限。`plugin-install` 只发布插件配置。下面三种身份需要分开检查。

- **Argo Agent** 使用 Workflow 的 `spec.serviceAccountName`。示例指定 `argo-workflow`，从模板提交时必须传 `--serviceaccount argo-workflow`。仅含插件步骤时，实测授予任务集 watch 和任务集状态 patch 即可。混用普通容器步骤还应保留 [Executor 所需的 workflowtaskresults create/patch](https://argo-workflows.readthedocs.io/en/latest/workflow-rbac/)。
- **Workflow Controller** 保留 Argo 自带权限，另检查任务集状态写入。
- **提交人** 使用自己的凭据，按[客户操作指南](docs/user-guide.zh-CN.md)检查模板读取和工作流提交、查看权限。不要分发服务账号 Token。

### 工作流账号

上面的 Helm 配置已提供账号、Agent 权限和 Token，直接进入权限检查。手动安装时只补缺少的资源。复用已有账号请略过第一个文档并同步替换绑定、Secret 名和注解、Workflow 及 CLI 账号。Agent Pod 引用指定名称的 Secret 时才创建第二个文件中的[长期令牌](https://kubernetes.io/docs/concepts/configuration/secret/#serviceaccount-token-secrets)，由 Kubernetes 填入，禁止提交实际内容。若策略禁止，请先与管理员确认该版本的凭据方案。

```sh
kubectl -n "$NS" apply -f deploy/agent-rbac.yaml
kubectl -n "$NS" apply -f deploy/agent-token.yaml
```

### 权限检查

以下命令需要管理员具备模拟身份权限，三项都应返回 `yes`。请逐个文件按需安装，避免直接应用整个 `deploy/` 目录。

```sh
WF_USER="system:serviceaccount:$NS:argo-workflow"
CTRL_USER="system:serviceaccount:$CTRL_NS:$CTRL_SA"
kubectl -n "$NS" auth can-i watch workflowtasksets.argoproj.io --as="$WF_USER"
kubectl -n "$NS" auth can-i patch workflowtasksets.argoproj.io --subresource=status --as="$WF_USER"
kubectl -n "$NS" auth can-i patch workflowtasksets.argoproj.io --subresource=status --as="$CTRL_USER"
```

前两项如有缺失，请检查工作流账号及 [RoleBinding](deploy/agent-rbac.yaml)。第三项返回 `no` 时，核对 [Controller 补充授权](deploy/controller-taskset-status.yaml) 的 subjects 与 `CTRL_SA`、`CTRL_NS` 一致后执行，再复查。默认只针对 `argo` 命名空间的 `argo` 账号。

```sh
kubectl -n "$NS" apply -f deploy/controller-taskset-status.yaml
```

### 发布插件和模板

安装使用生成好的 ConfigMap。`examples/plugin.yaml` 是构建输入，请勿直接提交给 Kubernetes。

节点需能拉取 `ghcr.io/agentinfralabs/agent-executor-plugin:v0.3.1`，Pod 需能访问模型 API。先检查同名资源。已有模型 Secret 请跳过创建。否则设置 `DASHSCOPE_KEY_FILE` 为仓库外仅含密钥且无末尾换行的文件路径，按账号地域和套餐替换端点。

```sh
kubectl -n "$NS" create secret generic ai-dashscope-creds \
  --from-file=api-key="${DASHSCOPE_KEY_FILE:?Set DASHSCOPE_KEY_FILE}" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
kubectl -n "$NS" apply -f examples/agent-executor-plugin-configmap.yaml
kubectl -n "$NS" apply -f examples/workflow-template-agent-executor.yaml
kubectl -n "$NS" get cm agent-executor-plugin
kubectl -n "$NS" get workflowtemplate agent-executor
```

按[客户操作指南](docs/user-guide.zh-CN.md)确认返回 `ARGO_OK`，再跑[多步验收](docs/compatibility.md)。新建 Workflow 观察更新后的插件。若 Agent Pod 报 `FailedMount`，用 `kubectl -n "$NS" describe pod POD_NAME` 核对引用的 Secret 名。若第一步成功后卡住，检查控制器日志中的 `forbidden` 和上面第三项。若 Agent 主容器报权限不足，检查前两项和实际 Workflow 账号。

## 3. 验证

在专用 Kind 环境中执行完整回归，先确认命名空间内没有 `agent-input` 或 `agent-policy`。以下命令提交 16 个工作流，包含 11 个成功场景、1 个预期 Failed 和 4 个预期 Error。脚本核对具体原因，临时配置在结束后删除。真实推理会消耗额度。

```sh
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

使用当前 Kind 上下文中已安装的插件。验收命令会提交 Argo Workflow 并消耗模型额度。需要 jq、OpenSSL、argo 命名空间中的 ai-dashscope-creds 和百炼 DashScope 或 Token Plan HTTPS 端点。选择支持流式工具调用的模型。argo-workflow 服务账号需要对应的 Token Secret 和 WorkflowTaskSet 权限。

```sh
export MODEL=deepseek-v4.1-flash
make kind-examples-test
```

示例验收先对比清单生成结果和已安装的 ConfigMap，再运行两条四步流水线、结果传递、Eino 流水线、通用模板和限制测试。两次定时暂停从默认的 60 秒缩短为 5 秒。脚本用临时名称安装通用模板并在退出时清理。单独验证结果传递可用 `make kind-test`，单独验证限制可用 `make kind-limits-test`。

两条 LLM 流水线使用内置的 Go 示例作为 source，修复和测试步骤并行接收源码与审查结果，最后一步汇总两份输出。脚本检查 JSON 中的问题列表、函数名、测试名和摘要，未编译或执行生成的代码。若覆盖 source，请确认允许将输入发送到模型端点。

[传递结果的工作流](examples/demo-result-handoff.yaml)临时创建 agent-input，写入随机 note。若已有同名配置则停止，退出时仅清理本次输入。[限制测试工作流](examples/demo-limits.yaml)预期为 Failed，两个分支必须各记录一次对应原因。若模型在一秒内完成或未按要求调用工具，脚本会判定未通过。部分示例会在完成 600 秒后清理，可在过期前用 `argo get -n argo NAME` 查看。下列额外示例也会消耗额度。

先将 MODEL 设置为账号可用的模型名，查看日志前将 WORKFLOW 设置为提交返回的工作流名。最后一条命令用于可选的通用模板。

```sh
kubectl -n "$CTRL_NS" logs deploy/"$CTRL" | grep 'Executor plugin added'
argo submit -n argo examples/demo-long-task.yaml \
  -p review-model="$MODEL" -p fix-model="$MODEL" \
  -p test-model="$MODEL" -p summary-model="$MODEL"
kubectl -n argo get wf
kubectl -n argo logs -l "workflows.argoproj.io/workflow=$WORKFLOW" -c agent-executor
argo submit -n argo --serviceaccount argo-workflow --from workflowtemplate/agent-executor \
  -p model="$MODEL" -p systemPrompt="Respond in Chinese." -p task="List three Go review checks"
```

[通用模板](examples/workflow-template-agent-executor.yaml) 默认使用 LLM 并输出 JSON。需要普通文本时传 `-p outputFormat=text`。使用 Eino 时加 `--entrypoint eino-exec -p taskId=review`。两种入口都接受多行 systemPrompt 和 task，前者可选，后者必填。参数会出现在 Argo 工作流记录中，请勿放入密钥。用 `make kind-prompt-test MODEL="$MODEL"` 执行真实提示词专项验收。

## 4. 配置

插件启动前会校验 `AI_DEFAULT_PROVIDER` 指定的主配置。缺少名称或名称无效时进程退出。主配置还必须有有效的 API 根地址和非空密钥。LLM 和 Agent 模板都必须显式填写 `plugin.agent.provider`。缺少该字段时步骤返回 Error。实际推理必须同时提供同一配置的 `AI_<大写名称>_BASE_URL` 和 `AI_<大写名称>_API_KEY`。例如 `provider: custom` 对应 `AI_CUSTOM_BASE_URL` 和 `AI_CUSTOM_API_KEY`，在 examples/plugin.yaml 中从 Secret 注入这两个变量，再执行 make plugin-install。地址填写兼容 API 的根路径，不含 /chat/completions。Secret 引用上的 optional 只影响 Kubernetes 注入行为，不会跳过插件启动校验。附加配置在首次选择时校验。更新密钥后需要新建工作流 Pod 才能读取新环境变量。

LISTEN_ADDR 默认为 :4357。AI_REQUEUE_INTERVAL 默认为 5s，AI_MAX_TASK_AGE 默认为 24h。后者从任务完成时开始计算，清理已完成的内存记录。两项均可在 examples/plugin.yaml 的 env 中配置。任一值为空、非正或格式错误时插件拒绝启动。

### 步骤时限与推理轮数

插件从工作流命名空间的可选 ConfigMap `agent-policy` 读取四个环境变量。下方数值是对应键缺失时的内置默认值。仅授予部署管理员写权限。配置变更在新建 Agent Pod 时生效，运行中的任务沿用原值。

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: agent-policy
  namespace: argo
data:
  AI_TASK_TIMEOUT: "1h"
  AI_MAX_TASK_TIMEOUT: "24h"
  AGENT_DEFAULT_MAX_TURNS: "8"
  AGENT_MAX_TURNS: "100"
```

两种运行时均继承 AI_TASK_TIMEOUT。步骤可用正的 Go 时长覆盖，AI_MAX_TASK_TIMEOUT 限制单次尝试的总时间，包含工具、流式读取和重试。原来没有部署上限的 LLM 也受此限制。Argo 工作流总时限和网关超时仍然生效。

仅 Agent 使用 AGENT_DEFAULT_MAX_TURNS 和 AGENT_MAX_TURNS。步骤可传整数或十进制整数字符串。省略字段或参数为空字符串时继承部署默认值。部署值非法或默认值超过上限会阻止插件启动。步骤显式传零、负值、格式错误或超限值会在调用模型前返回 Error。运行中耗尽有效预算则返回 Failed。成功节点消息显示生效的 timeout，Agent 还显示 maxTurns。

可在没有 agent-input 和 agent-policy 的专用 Kind 命名空间执行 `make kind-policy-test MODEL=deepseek-v4.1-flash`。脚本临时设置命名空间策略，用真实工作流检查继承、等于上限和越界拒绝，最后清理临时配置。执行会消耗模型额度。

## 5. 在插件内运行 Eino

两种模式共用插件和供应商凭据。镜像标签用于本地构建。

执行 `make kind-eino-test MODEL=deepseek-v4.1-flash` 可单独验收。脚本创建临时输入，将暂停缩短为 5 秒，显式请求每步 10 分钟、6 轮，退出时清理本次 ConfigMap。若部署上限更低，应改用下方手动命令并指定允许的值。也可改用下方命令手动运行，需确保命名空间中没有同名 agent-input。两种方式均消耗模型额度。

四步各有独立的 taskId，每步继承部署轮数。审查步骤列出输入并读取 users.go。修复与测试生成步骤分别读取源码并接收审查结果。汇总步骤接收两份提案，从 note 读取发布编号。示例不会执行生成的代码。只提供可发送给模型的非敏感输入。每次暂停默认 60 秒，可用 pause-duration 调整。task-timeout 和 max-turns 在提交时覆盖每步预算，工作流总时限为 6000 秒。

自动验收从 [LLM 流水线](examples/demo-agent-pipeline.yaml) 读取合成的 `source` 参数，直接写入临时 ConfigMap 的 `users.go` 键。样例为审查练习刻意保留了不安全的 SQL 写法，请勿执行或部署。脚本不会读取本地输入文件。手动运行时，将 `GO_SOURCE_FILE` 指向仓库外允许发送给模型的非敏感样例。内容会写入 ConfigMap，并可能传给模型。

```sh
kubectl -n argo create configmap agent-input \
  --from-file=users.go="${GO_SOURCE_FILE:?Set GO_SOURCE_FILE}" --from-literal=note=release-001
argo submit -n argo examples/eino-review.yaml -p model="$MODEL" \
  -p task-timeout=30m -p max-turns=12 --watch
```

可选 ConfigMap `agent-input` 的每个键对应一个文件，Pod 启动时读取。可选 ConfigMap `agent-tools` 的 `allowed` 默认值为 `list_files,read_file`。接入 MCP 时先限制配置写权限、审查服务，再设置 `mcp-url` 和完整清单，例如 `list_files,read_file,mcp_verify`。详见[工具策略](docs/design.zh-CN.md)。

升级前先等待旧任务结束并归档结果。旧部署和权限需要单独退役，安装插件不会清除已有的集群资源。

## 6. 排查插件错误

在工作流命名空间查看 Argo Agent Pod 的插件容器。将 WORKFLOW 设置为工作流名，按需修改命名空间。请在 Pod 启动后、工作流结束前开始跟踪。Argo 可能在完成后删除 Agent Pod，需要事后检索时应使用集群日志采集服务。

```sh
kubectl -n argo logs -l "workflows.argoproj.io/workflow=$WORKFLOW" \
  -c agent-executor --prefix --tail=-1 -f | grep --line-buffered -E 'ERROR|WARN|provider configuration'
```

先按 workflow、uid 和 template 定位步骤。Agent 任务还可按 task_id 和 attempt 区分。模板或配置被拒绝时查看 task rejected。后台任务失败时立即记录一次 task failed，轮询读取终态不会重复打印。正常轮询不输出日志。

| 日志字段 | 排查方向 |
| --- | --- |
| reason=provider_http | 查 http_status，检查配置、访问权限、限流或上游服务 |
| reason=deadline_exceeded | 对照 elapsed 与 timeout，检查整次任务的耗时 |
| reason=tool_denied 或 tool_error | 检查工具清单、输入文件名和工具参数 |
| reason=max_turns | Argo 节点消息显示实际轮数上限，例如 `Agent reached maxTurns (1) before completing the task`。模型需要额外一轮推理来处理工具结果 |
| reason=mcp_setup | 检查服务地址及连接 |
| reason=output_limit | 模型报告输出被截断。检查 maxTokens 和模型限制，精简任务或适当提高预算 |
| reason=empty_response | 未返回可用的最终文本，检查模型及输出预算 |
| reason=invalid_json_output | LLM 的 JSON 模式收到无效 JSON，检查提示词与模型支持 |
| reason=incomplete_response | 模型未正常结束或流式传输中断 |
| reason=runtime_error | 未分类的运行时错误，结合 Argo 节点状态排查 |

日志省略请求正文、凭据、工具内容和供应商响应正文。工作流名、模板名、模型和任务标识会进入日志，请勿在这些字段中放置敏感内容。两种运行时的节点消息均省略上游响应正文，HTTP 失败会标明状态码，例如 `task failed: provider_http (HTTP 403)`。
