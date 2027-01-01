# Argo Agent Executor Plugin · Deployment

[中文](deploy.md) | [English](deploy.en.md)

## 1. Prerequisites

Install Go 1.24, Docker, kubectl, Kind, Helm and the Argo CLI. These examples target Argo Workflows v4.1.8 in the argo namespace. For an existing cluster, check that the controller enables executor plugins and the argo-workflow service account has Agent permissions. For a new installation use the following starting point.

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

## 2. Install on Kind

Run from the repository root with kubectl targeting the intended Kind cluster. Set DASHSCOPE_KEY_FILE to a file outside the repository containing only the key without a trailing newline. Skip creation if the Secret exists. Deployment restarts the controller.

```sh
kubectl -n argo create secret generic ai-dashscope-creds \
  --from-file=api-key="$DASHSCOPE_KEY_FILE" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
make plugin-deploy KIND_CLUSTER=argo-plugin-test NAMESPACE=argo
```
For other clusters run make docker-build-push and make plugin-install with the same DOCKER_REPO and VERSION overrides, then restart the controller. The default image is `ghcr.io/menglingwei/agent-executor-plugin:v0.1.0`.

For migration, drain old workflows and back up and remove the old ai-executor-plugin ConfigMap to avoid two sidecars binding the same port. Existing plugin.ai templates still work. When adopting the new WorkflowTemplate change references from ai-executor/ai-exec to agent-executor/agent-exec.

## 3. Verify

Set MODEL to a model available to your account. Set WORKFLOW to the submitted workflow name before reading logs. The final two commands demonstrate the optional reusable template.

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
## 4. Configuration

Examples set AI_DEFAULT_PROVIDER=dashscope and inject AI_DASHSCOPE_API_KEY and optional AI_DASHSCOPE_BASE_URL from a Secret. Check logs because the default client falls back to mock when its provider or credentials are missing. LISTEN_ADDR defaults to :4357. AI_REQUEUE_INTERVAL defaults to 5s and AI_MAX_TASK_AGE to 24h. Neither changes the 60-second model request limit.
