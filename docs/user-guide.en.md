# User guide · Argo Workflows Agent Executor Plugin

[简体中文](user-guide.zh-CN.md) · **English** · [Overview](../README.md) · [Administrator setup](../deploy.en.md)

Use the installed [WorkflowTemplate](../examples/workflow-template-agent-executor.yaml) to verify a model response, then count input files with Eino. Both examples use a live model and may incur charges. For text generation alone, stop after step 3.

## 1. Check access

Use a terminal with `kubectl` configured for your cluster, the Argo CLI (`argo`) and `jq`. Run the commands in order in the same shell. Substitute the namespace, model and service account (`argo-workflow`) supplied by your administrator. Eino requires a model that supports tool calling.

```sh
export NS=argo
export MODEL=deepseek-v4.1-flash
kubectl config current-context
kubectl -n "$NS" get workflowtemplate agent-executor
kubectl auth can-i create workflows.argoproj.io -n "$NS"
kubectl auth can-i get workflows.argoproj.io -n "$NS"
kubectl auth can-i watch workflows.argoproj.io -n "$NS"
```

Confirm the intended cluster, a template named `agent-executor` and three `yes` responses. If the template is missing, ask an administrator to [install the plugin and template](../deploy.en.md#2-permissions-and-installation). The wait command also requires permission to watch workflow status.

> Prompts and results appear in Argo records. Keep secrets, personal data and unapproved code out of workflows. Tool results may also reach the model.

## 2. Submit your first model request

```sh
WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p outputFormat=text -p task-timeout=2m \
  -p systemPrompt='Output only what the user requests.' \
  -p task='Return only ARGO_OK without punctuation.')
echo "$WF"
```

The command prints a workflow name such as `agent-executor-xxxxx`. Save it for later. Submission starts a new workflow each time and can incur additional charges.

## 3. Wait for completion and read the result

```sh
argo wait -n "$NS" "$WF"
argo get -n "$NS" "$WF"
kubectl -n "$NS" get workflow "$WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .outputs.parameters[] | select(.name=="result") | .value'
```

Expect `Succeeded` and a final line of `ARGO_OK`. This query reads the root node’s `result` in a single-step template. For a DAG, select the relevant task node. See the [handoff example](../examples/demo-result-handoff.yaml).

In the Argo UI, open Workflows, choose the namespace and search for the printed name. Select the node and inspect `result` under Outputs. The template sets a 600-second cleanup timer after completion. Save any required results promptly.

## 4. Optional Eino file inventory

This step counts the input snapshot provided when the plugin starts. It cannot browse your computer or repository. Run it only when the administrator has approved the inputs for model use.

```sh
AGENT_WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --entrypoint eino-exec --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p taskId=inventory -p task-timeout=2m -p max-turns=4 \
  -p systemPrompt='Report only the file count. Omit names and contents.' \
  -p task='Call list_files on the root directory . and return the total number of files.')
echo "$AGENT_WF"
argo wait -n "$NS" "$AGENT_WF"
kubectl -n "$NS" get workflow "$AGENT_WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .message, (.outputs.parameters[] | select(.name=="result") | .value)'
```

Expect `Succeeded`, a message with the model and turn count, and a file count. Zero is valid for an empty snapshot. A typical `turns=2` means the model requested a tool and then answered using the result.

## 5. Adapt the request

Copy the command in step 2, replace both prompts and repeat step 3. These are submission parameters for the supplied template.

| Parameter | Usage |
| --- | --- |
| `model` | Required. Choose a model enabled for your account. |
| `systemPrompt` | Optional. Set role, language or format, such as “Write three bullet points.” |
| `task` | Required. Give the objective and approved input. |
| `outputFormat` | LLM only. Defaults to `json`. Use `text` for prose. |
| `image` | LLM only. Provide an accessible HTTP(S) or data URL and select a vision-capable model. |
| `task-timeout` | Covers the entire step, including retries and tools. Built-in default 1h, ceiling 24h. |
| `taskId` | Required for Eino. Use a distinct ID per independent task in one workflow. |
| `max-turns` | Eino only. Positive integer. Built-in default 8, ceiling 100. |

Deployment policy sets the effective limits. Omit budgets to inherit the deployment defaults.

## 6. Troubleshoot

Inspect the affected workflow in the same shell. For Eino use `NAME="$AGENT_WF"` on the first line.

```sh
NAME="$WF"
kubectl -n "$NS" get workflow "$NAME" -o json |
  jq -r '.status.nodes[]? | [.displayName, .phase, .message] | @tsv'
```

| Symptom | Action |
| --- | --- |
| `Forbidden` / `NotFound` | Check the context, namespace, template and permissions. Older workflows may have expired. |
| `Running` | Inspect elapsed time while Argo polls. Avoid duplicate submissions. |
| `Error` | Check the task, model, task ID and budget ceilings. |
| `Failed` · `maxTurns` | Simplify the task or increase `max-turns` within policy. Allow a turn after the tool returns. |
| `Failed` · `timed out` | Shorten the input or increase `task-timeout` within policy. |
| `provider_http` | Ask an administrator to check model access, quota and service status using the HTTP code. |

For support, share the namespace, workflow name, failing step, time and redacted error. Omit credentials and full workflow records.
