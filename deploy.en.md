# Argo Workflows Agent Executor Plugin · Deployment

[中文](deploy.md) | [English](deploy.en.md)

Clone the project and run the commands below from its root directory.

```sh
git clone https://github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin.git
cd argo-workflows-agent-executor-plugin
```

## 1. Connect to Argo Workflows

Run from the repository root with kubectl, argo and jq. The GHCR image needs no local Go, Docker or Kind installation. See the [tested versions](docs/compatibility.md). These examples place the controller and Workflows in `argo`. For split installations, ensure the controller watches the Workflow namespace. Place the RBAC, Secrets, plugin ConfigMap and template in the Workflow namespace. Use a trusted namespace. Users who can submit arbitrary Pods or Workflows may be able to use its model credentials.

### Existing installation

If you installed from [Argo Workflows Releases](https://github.com/argoproj/argo-workflows/releases), keep that installation. Find your controller Deployment and adjust the variables before continuing. The release manifests use `workflow-controller`. The Helm example below uses `argo-workflows-workflow-controller`.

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

Check the [Executor Plugins](https://argo-workflows.readthedocs.io/en/latest/executor_plugins/) setting. If disabled, merge it into Helm or GitOps values without overwriting other environment variables. For directly managed Deployments the following commands roll the controller.

```sh
kubectl -n "$CTRL_NS" set env deployment/"$CTRL" ARGO_EXECUTOR_PLUGINS=true
kubectl -n "$CTRL_NS" rollout status deployment/"$CTRL"
```

### Optional Helm setup for a new cluster

Skip if Argo is already installed. This installs chart 2.0.23 with Argo Workflows v4.1.8. Continue to [permission checks](#permission-checks) after installation. Confirm that your policy permits the long-lived token Secret created here.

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

## 2. Permissions and installation

The plugin sidecar disables automatic ServiceAccount token mounting and gets its model configuration from environment variables. It needs no API permissions to read Secrets or create Pods or Jobs. The Make target `plugin-install` only publishes plugin configuration. Check these identities separately.

- **Argo Agent** uses the Workflow's `spec.serviceAccountName`. Examples use `argo-workflow`. Specify `--serviceaccount argo-workflow` for template submissions. Plugin-only steps were tested with watch on task sets and patch on their status. For ordinary container steps retain [create and patch on workflowtaskresults](https://argo-workflows.readthedocs.io/en/latest/workflow-rbac/).
- **Workflow Controller** retains its Argo permissions. Check task set status writes separately.
- **Submitters** use personal credentials. Check template read and Workflow submission and monitoring access in the [user guide](docs/user-guide.en.md). Never distribute the ServiceAccount token.

### Workflow account

The Helm example already provisions the account, Agent permissions and token. Skip to permission checks. For manual setup apply only missing resources. To reuse an account omit the first document and adjust the binding, Secret name and annotation, Workflow and CLI account together. Only create the [long-lived token](https://kubernetes.io/docs/concepts/configuration/secret/#serviceaccount-token-secrets) in the second file when the Agent Pod references that named Secret. Kubernetes populates it. Never commit its contents. If policy prohibits this, consult your administrator about credentials for your Argo version.

```sh
kubectl -n "$NS" apply -f deploy/agent-rbac.yaml
kubectl -n "$NS" apply -f deploy/agent-token.yaml
```

### Permission checks

These checks require impersonation privileges. Expect three `yes` responses. Apply individual files as needed. Avoid applying the whole `deploy/` directory.

```sh
WF_USER="system:serviceaccount:$NS:argo-workflow"
CTRL_USER="system:serviceaccount:$CTRL_NS:$CTRL_SA"
kubectl -n "$NS" auth can-i watch workflowtasksets.argoproj.io --as="$WF_USER"
kubectl -n "$NS" auth can-i patch workflowtasksets.argoproj.io --subresource=status --as="$WF_USER"
kubectl -n "$NS" auth can-i patch workflowtasksets.argoproj.io --subresource=status --as="$CTRL_USER"
```

If either of the first two checks fails, review the Workflow account and [RoleBinding](deploy/agent-rbac.yaml). Only if the last check returns `no`, match the [controller binding](deploy/controller-taskset-status.yaml) subject to `CTRL_SA` and `CTRL_NS` before applying, then recheck. It defaults to the `argo` account in namespace `argo`.

```sh
kubectl -n "$NS" apply -f deploy/controller-taskset-status.yaml
```

### Install the plugin and template

Use the generated ConfigMap. Keep `examples/plugin.yaml` as build input only.

Nodes must reach `ghcr.io/agentinfralabs/agent-executor-plugin:v0.3.1` and Pods must reach the model API. Review existing resources first. Skip creation if the model Secret exists. Otherwise set `DASHSCOPE_KEY_FILE` to a file outside the repository containing just the key without a trailing newline. Adjust the endpoint for your region and plan.

```sh
kubectl -n "$NS" create secret generic ai-dashscope-creds \
  --from-file=api-key="${DASHSCOPE_KEY_FILE:?Set DASHSCOPE_KEY_FILE}" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
kubectl -n "$NS" apply -f examples/agent-executor-plugin-configmap.yaml
kubectl -n "$NS" apply -f examples/workflow-template-agent-executor.yaml
kubectl -n "$NS" get cm agent-executor-plugin
kubectl -n "$NS" get workflowtemplate agent-executor
```

Verify `ARGO_OK` with the [user guide](docs/user-guide.en.md), then run the [multi-step check](docs/compatibility.md). Start a new Workflow to pick up plugin changes. For `FailedMount`, check the Secret name with `kubectl -n "$NS" describe pod POD_NAME`. If the DAG stalls after step one, look for `forbidden` in controller logs and repeat the third check. For permission errors in the Agent main container inspect the first two checks and actual Workflow account.

## 3. Verify

Use a dedicated Kind namespace without `agent-input` or `agent-policy`. The full regression runs 16 Workflows. Expect 11 successes, one Failed and four Error outcomes. The scripts check rejection reasons and remove temporary configuration. Live calls consume quota.

```sh
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

Use the installed plugin on the selected Kind context. The checks submit Argo Workflows and consume quota. Install jq and OpenSSL. The supplied profile uses ai-dashscope-creds in argo with a DashScope or Token Plan HTTPS endpoint. Select a model that supports streaming tool calls. The argo-workflow ServiceAccount needs its token Secret and WorkflowTaskSet permissions.

```sh
export MODEL=deepseek-v4.1-flash
make kind-examples-test
```

The suite compares the generated ConfigMap with the installed configuration, runs both four-step pipelines, checks the handoff and Eino examples, submits a uniquely named copy of the WorkflowTemplate and verifies the limits Workflow. The suite shortens each timed pause from 60s to 5s. The temporary template is removed on exit. For individual checks, use `make kind-test` for handoff or `make kind-limits-test` for limits.

Both LLM pipelines use the bundled Go example as source. The fix and test steps receive the source and review in parallel. The final step summarizes both outputs. Checks cover the JSON issue list, function names, test names and summary. Generated code is neither compiled nor executed. Share only approved input when overriding source.

The [handoff Workflow](examples/demo-result-handoff.yaml) uses a temporary agent-input ConfigMap with a random note. Existing data blocks the run. The script removes only the input it created. The [limits Workflow](examples/demo-limits.yaml) deliberately fails. Each branch must log its specific reason once. A very fast model or a model ignoring the tool request can fail this check. Inspect the runs before their TTL expires with `argo get -n argo NAME`. The following examples also consume quota.

Set MODEL to a model available to your account. Set WORKFLOW to the submitted workflow name before reading logs. The last command uses the installed template.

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

The [reusable template](examples/workflow-template-agent-executor.yaml) defaults to LLM with JSON output. Pass `-p outputFormat=text` for prose. For Eino, add `--entrypoint eino-exec -p taskId=review`. Both entries accept multiline `systemPrompt` and `task`. Only the latter is required alongside model and any entry-specific identifiers. Workflow parameters are visible in Argo. Keep secrets out of them. Run `make kind-prompt-test MODEL="$MODEL"` for the live prompt checks.

## 4. Configuration

The plugin validates the primary profile named by `AI_DEFAULT_PROVIDER` before listening. Missing or invalid names prevent startup. Primary profiles require a valid API root and a nonempty key. Both LLM and Agent templates must specify `plugin.agent.provider`. Omission returns Error for that step. Each profile requires both `AI_<UPPERCASE_NAME>_BASE_URL` and `AI_<UPPERCASE_NAME>_API_KEY`. For `provider: custom`, inject AI_CUSTOM_BASE_URL and AI_CUSTOM_API_KEY from a Secret in examples/plugin.yaml and rerun make plugin-install. Supply the API root without /chat/completions. Optional Secret references control Kubernetes injection only. The plugin still validates the primary profile at startup and additional profiles when selected. Start new workflow Pods after rotating environment credentials.

LISTEN_ADDR defaults to :4357. AI_REQUEUE_INTERVAL defaults to 5s and AI_MAX_TASK_AGE to 24h. The latter applies to completed in-memory records and starts at completion. Set either duration in the env list in examples/plugin.yaml. Empty, nonpositive or malformed values prevent startup.

### Step deadlines and turn budgets

The optional agent-policy ConfigMap in the workflow namespace supplies four environment variables. The values shown below are the built-in defaults for missing keys. Limit write access to deployment administrators. Changes apply when a new Agent Pod starts. Running tasks keep their original budgets.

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

Both runtimes inherit AI_TASK_TIMEOUT unless the step supplies a positive Go duration. AI_MAX_TASK_TIMEOUT caps the entire attempt including tools, streaming and retries. This also caps LLM tasks that previously had no deployment ceiling. Argo deadlines and gateway limits still apply.

Only Agent steps use AGENT_DEFAULT_MAX_TURNS and AGENT_MAX_TURNS. A numeric maxTurns or its decimal string overrides the default. Omitted fields and empty parameter strings inherit. Invalid deployment values or defaults above their ceilings prevent startup. Zero, negative, malformed and over-limit overrides return Error before dispatch. Hitting a valid budget during execution returns Failed. Successful node messages include the effective timeout and, for Agent, maxTurns.

Use `make kind-policy-test MODEL=deepseek-v4.1-flash` only in a dedicated Kind namespace without agent-input or agent-policy. It temporarily sets a namespace policy, runs live Workflows, checks inheritance, exact limits and rejected overrides, then removes its temporary inputs. Model charges apply.

## 5. Run Eino in the plugin

The same sidecar and provider credentials serve both modes. The image tag is for local builds.

Use `make kind-eino-test MODEL=deepseek-v4.1-flash` for a standalone live check. It creates temporary inputs, uses 5s pauses, requests 10 minutes and six turns per step, then removes its ConfigMap. For lower ceilings, submit manually with allowed values. For a manual run instead, use the commands below in a namespace without agent-input. Both paths consume quota.

Each of the four steps has its own task ID and inherits the deployment turn budget. The review lists the inputs and reads users.go. Fix and test generation each read the source and receive the review. The summary consumes both proposals and reads the release ID from note. Generated code is not executed. Only supply non-sensitive inputs. Each pause defaults to 60s. Override it with pause-duration. Pass task-timeout and max-turns at submission to override the per-step budgets. The workflow deadline is 6000s.

The live check reads the synthetic `source` parameter from [the LLM pipeline](examples/demo-agent-pipeline.yaml) and creates the `users.go` key directly in a temporary ConfigMap. The sample deliberately contains unsafe SQL for review. It must never be deployed or run. The script does not read local input files. For a manual run, set `GO_SOURCE_FILE` to an approved, non-sensitive sample outside the repository. Its content will be visible in the ConfigMap and may be sent to the model.

```sh
kubectl -n argo create configmap agent-input \
  --from-file=users.go="${GO_SOURCE_FILE:?Set GO_SOURCE_FILE}" --from-literal=note=release-001
argo submit -n argo examples/eino-review.yaml -p model="$MODEL" \
  -p task-timeout=30m -p max-turns=12 --watch
```

The optional `agent-input` ConfigMap supplies one file per key at Pod startup. The optional `agent-tools` ConfigMap sets `allowed` (default `list_files,read_file`) and `mcp-url`. For example, allow `list_files,read_file,mcp_verify` only after reviewing the server and restricting ConfigMap writes. See [tool policy](docs/design.en.md).

Before upgrading, drain old attempts and archive results. Retire legacy deployments and permissions separately. Installing this plugin leaves existing cluster resources intact.

## 6. Troubleshooting plugin errors

Set WORKFLOW to the workflow name and select its namespace. Start following the plugin logs once the Agent Pod is running. Argo may delete this Pod on completion. Use cluster log collection for later retrieval.

```sh
kubectl -n argo logs -l "workflows.argoproj.io/workflow=$WORKFLOW" \
  -c agent-executor --prefix --tail=-1 -f | grep --line-buffered -E 'ERROR|WARN|provider configuration'
```

Filter by workflow, uid and template. Agent attempts also include task_id and attempt. A validation failure emits task rejected. A background failure emits task failed immediately, once per execution. Normal polls and repeated reads of completed tasks are silent.

| Log field | What to check |
| --- | --- |
| reason=provider_http | Use http_status to check configuration, permissions, throttling or upstream service issues |
| reason=deadline_exceeded | Compare elapsed and timeout for the whole attempt |
| reason=tool_denied or tool_error | Check tool grants, input names and arguments |
| reason=max_turns | The Argo node shows the configured limit, e.g. `Agent reached maxTurns (1) before completing the task`. Allow another turn for the model to use the tool result |
| reason=mcp_setup | Check endpoint connectivity |
| reason=output_limit | The model reported truncation. Check maxTokens and the model limit. Shorten the task or adjust the budget |
| reason=empty_response | No usable final text. Check model behavior and the output budget |
| reason=invalid_json_output | Invalid JSON in LLM JSON mode. Check the prompt and model support |
| reason=incomplete_response | Abnormal completion or interrupted stream |
| reason=runtime_error | Check Argo node status for an unclassified runtime failure |

Logs omit request bodies, credentials, tool content and provider response bodies. Keep workflow, template, model and task identifiers free of sensitive data. Both runtimes omit provider response bodies from node errors. HTTP failures include the status code, for example `task failed: provider_http (HTTP 403)`.
