# Argo Agent Executor Plugin · 部署指南

[中文](deploy.md) | [English](deploy.en.md)

## 1. 环境准备

准备 Go 1.24、Docker、kubectl、Kind、Helm 和 Argo CLI。以下使用 Argo Workflows v4.1.8 和 argo 命名空间。已有集群请检查控制器已启用执行插件，并确认 argo-workflow 服务账号具备 Agent 所需权限。新安装可参考以下命令。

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

在仓库根目录执行。确认 kubectl 指向目标 Kind 集群。DASHSCOPE_KEY_FILE 应指向仓库外仅含密钥且无末尾换行的文件。已有同名 Secret 时跳过创建。部署会重启控制器。

```sh
kubectl -n argo create secret generic ai-dashscope-creds \
  --from-file=api-key="$DASHSCOPE_KEY_FILE" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
make plugin-deploy KIND_CLUSTER=argo-plugin-test NAMESPACE=argo
```
其他集群可设置 DOCKER_REPO 和 VERSION，依次执行 make docker-build-push 和 make plugin-install（两次传入相同变量），然后重启控制器。默认镜像为 `ghcr.io/menglingwei/agent-executor-plugin:v0.1.0`.

迁移时先等待旧工作流结束，备份并移除旧的 ai-executor-plugin ConfigMap，避免两个 sidecar 占用同一端口。旧 plugin.ai 可继续使用。引用新 WorkflowTemplate 时将 ai-executor/ai-exec 改为 agent-executor/agent-exec。

## 3. 验证

先将 MODEL 设置为账号可用的模型名，查看日志前将 WORKFLOW 设置为提交返回的工作流名。最后两条命令用于可选的通用模板。

```sh
kubectl -n argo logs deploy/argo-workflows-workflow-controller | grep 'Executor plugin added'
argo submit -n argo examples/demo-long-task.yaml \
  -p review-model="$MODEL" -p fix-model="$MODEL" \
  -p test-model="$MODEL" -p summary-model="$MODEL"
kubectl -n argo get wf
kubectl -n argo logs -l "workflows.argoproj.io/workflow=$WORKFLOW" -c agent-executor
kubectl -n argo apply -f examples/workflow-template-agent-executor.yaml
argo submit -n argo --serviceaccount argo-workflow --from workflowtemplate/agent-executor \
  -p model="$MODEL" -p task="List three Go review checks"
```
## 4. 配置

示例设置 AI_DEFAULT_PROVIDER=dashscope，通过 Secret 注入 AI_DASHSCOPE_API_KEY 和可选的 AI_DASHSCOPE_BASE_URL。缺少默认提供商或凭据时默认客户端会回退到 mock，验证时检查日志。LISTEN_ADDR 默认为 :4357。AI_REQUEUE_INTERVAL 默认为 5s，AI_MAX_TASK_AGE 默认为 24h。二者不改变单次模型请求的 60 秒上限。
