# Argo Agent Executor Plugin · Deployment

[中文](deploy.md) | [English](deploy.en.md)

## 1. Prerequisites

The project follows an N-1 policy and currently requires Go 1.26.0 or later. Docker builds use `golang:1.26-alpine`. Local development can use Go 1.27.

Install Docker, kubectl, Kind, Helm and the Argo CLI. These examples target Argo Workflows v4.1.8 in the argo namespace. For an existing cluster, check that the controller enables executor plugins and the argo-workflow service account has Agent permissions. For a new installation use the following starting point.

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

Run from the repository root with kubectl targeting the intended Kind cluster. Set DASHSCOPE_KEY_FILE to a file outside the repository containing only the key without a trailing newline. Skip creation if the Secret exists.

```sh
kubectl -n argo create secret generic ai-dashscope-creds \
  --from-file=api-key="$DASHSCOPE_KEY_FILE" \
  --from-literal=base-url=https://dashscope.aliyuncs.com/compatible-mode/v1
make plugin-deploy KIND_CLUSTER=argo-plugin-test NAMESPACE=argo
```
For other clusters run make docker-build-push and make plugin-install with the same DOCKER_REPO and VERSION overrides. The default image is `ghcr.io/menglingwei/agent-executor-plugin:v0.3.1`.

### Publish the reusable template

Once the plugin is installed, confirm the target context and namespace. Review any existing template before applying changes. The sample expects the argo-workflow service account, its token Secret and WorkflowTaskSet permissions. The plugin image must be available to the nodes. A local Kind image does not imply a public registry release.

```sh
kubectl config current-context
kubectl -n argo apply -f examples/workflow-template-agent-executor.yaml
kubectl -n argo get workflowtemplate agent-executor
```

Give users the namespace, service account, model names and [user guide](docs/user-guide.en.md). Verify the first request returns `ARGO_OK` before handing over. Keep the API key in the cluster Secret.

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
kubectl -n argo logs deploy/argo-workflows-workflow-controller | grep 'Executor plugin added'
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
