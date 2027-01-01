# Argo Agent Executor Plugin · 部署指南

[中文](deploy.md) | [English](deploy.en.md)

## 1. 环境准备

项目采用 N-1 策略，当前最低版本为 Go 1.26.0。Docker 使用 `golang:1.26-alpine` 构建，本地开发可使用 Go 1.27。

准备 Docker、kubectl、Kind、Helm 和 Argo CLI。以下使用 Argo Workflows v4.1.8 和 argo 命名空间。已有集群请检查控制器已启用执行插件，并确认 argo-workflow 服务账号具备 Agent 所需权限。新安装可参考以下命令。

```sh
helm repo add argo https://argoproj.github.io/argo-helm
helm install argo-workflows argo/argo-workflows \
  --namespace argo --create-namespace \
  --set crds.install=true \
  --set controller.containerRuntimeExecutor=emissary \
  --set 'controller.extraEnv[0].name=ARGO_EXECUTOR_PLUGINS' \
  --set-string 'controller.extraEnv[0].value=true' \
  --set workflow.serviceAccount.create=true \
  --set workflow.rbac.create=true
```

## 2. 安装到 Kind

在仓库根目录执行。确认 kubectl 指向目标 Kind 集群。DASHSCOPE_KEY_FILE 应指向仓库外仅含密钥且无末尾换行的文件。已有同名 Secret 时跳过创建。

```sh
kubectl -n argo create secret generic ai-dashscope-creds \
  --from-file=api-key="$DASHSCOPE_KEY_FILE" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
make plugin-deploy KIND_CLUSTER=argo-plugin-test NAMESPACE=argo
```
其他集群可设置 DOCKER_REPO 和 VERSION，依次执行 make docker-build-push 和 make plugin-install（两次传入相同变量）。默认镜像为 `ghcr.io/menglingwei/agent-executor-plugin:v0.3.1`.

### 发布通用模板

安装插件后，核对当前集群和命名空间。如果已有同名模板，请先检查差异再更新。示例依赖 argo-workflow 服务账号、对应的 Token Secret 和 WorkflowTaskSet 权限。节点必须能取得插件镜像。Kind 本地加载的镜像不代表已在公共仓库发布。

```sh
kubectl config current-context
kubectl -n argo apply -f examples/workflow-template-agent-executor.yaml
kubectl -n argo get workflowtemplate agent-executor
```

交付时提供命名空间、服务账号、可用模型名和[客户操作指南](docs/user-guide.zh-CN.md)。先按指南确认首次调用返回 `ARGO_OK`。模型密钥保留在集群 Secret 中。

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
kubectl -n argo logs deploy/argo-workflows-workflow-controller | grep 'Executor plugin added'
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
