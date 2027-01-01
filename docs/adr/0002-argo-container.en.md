# ADR-0002 · Run local agents in native Argo container templates

[中文](0002-argo-container.zh-CN.md) · English · [Current implementation](../design.en.md) · [Previous decision](0001-runtime-boundaries.en.md)

**Historical decision.** [ADR-0003](0003-in-process.en.md) supersedes the local execution design below. The previous backend has been removed.

## 1. Decision

**Use a regular Argo container template for each local agent step.** Argo schedules the Pod and tracks the step. Its main process, `/worker`, runs one task. Eino performs multiple inference and tool rounds in that process. The Worker writes a report and exits. [ai.Provider](../../internal/ai/provider.go) continues to handle Bailian model requests.

| Scenario | Workflow entry point | Lifecycle owner |
| --- | --- | --- |
| Single model call | Keep `plugin.agent` with `runtime: llm` | Background plugin request with Argo requeue |
| Local Eino agent | Target a `container` template, optionally shared through a WorkflowTemplate | Argo watches the Pod. The Worker runs to completion |
| Bailian Managed Agents | Retain the remote session proposal in ADR-0001, still unimplemented | The platform owns sessions. Validate remote submission and recovery separately |

The new local path bypasses the Executor Plugin, creates no AgentRun or additional Kubernetes Job and needs no custom controller. The template already selects execution placement. Omit `runtime: local`, `engine`, `execution`, `taskId` and `pollInterval`. Authors use [native Argo templates](https://argo-workflows.readthedocs.io/en/latest/workflow-concepts/). Shared image, permission and mount settings can live in a WorkflowTemplate.

## 2. Rationale

Running inside the plugin shares the process and credentials across tasks. Separate Jobs isolate tasks but add submission, status synchronization and cleanup logic. Native containers retain a Pod boundary per attempt while Argo manages scheduling, resources, deadlines, retries and output collection. Local agents and LLM steps will use different YAML entry points.

**Keep the Worker and remove the intermediate scheduling layer from the new path.** The current Worker depends on `REQUEST`, `DEADLINE`, `/input` and Pod termination messages. It does not yet support the arguments or file output below. The existing [Agent example](../../examples/eino-review.yaml) still depends on the controller, Job and CRD. Keep these resources until migration.

## 3. Minimal workflow proposal

For interface review only. The image is a placeholder. Assume `agent-input` contains `note` and `agent-model` belongs to the explicit provider. Deployment configuration supplies the endpoint and key. Missing settings must fail before inference. Only directory listing and file reads are authorized.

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

- Validate arguments at startup and reuse the [Eino Runner](../../internal/runtime/agent/runtime.go). All tool rounds run in the same process without additional Pods.
- Write a nonempty report before exiting with code 0. Failures exit nonzero with sanitized diagnostics on standard error. A downstream DAG task reads `{{tasks.review.outputs.parameters.result}}`, preserving the named output. Use artifacts for large reports and patches. [Argo output parameters](https://argo-workflows.readthedocs.io/en/latest/walk-through/output-parameters/)
- Bound step duration with `activeDeadlineSeconds`. On termination signals the Worker cancels model requests and tools. Cleanup is best effort. An explicit Argo `retryStrategy` starts a new attempt and may repeat charges or side effects. The first version does not retry by default or guarantee checkpoint recovery. [Argo timeouts](https://argo-workflows.readthedocs.io/en/latest/walk-through/timeouts/)
- The Worker requires no Job or AgentRun management permissions. A read-only mount does not restrict egress. Models may receive file contents. Do not enable arbitrary shell execution initially. Evaluate isolation for untrusted code separately.

## 4. Migration and acceptance

1. Add native container arguments and file output to the existing Worker. Preserve its legacy invocation until migration is complete. Keep internal controller JSON out of workflow templates.
2. Use a local Kind installation with Argo alone and a mock model. Verify multi-turn file reads and downstream result delivery without the plugin, custom controller or AgentRun CRD. Check that no Job is created, a missing provider sends no request, and cancellation, timeout and failure propagate to the workflow. Then rerun LLM regressions.
3. Migrate examples and shared templates after validation. Allow rollback to the previous templates during migration. Decide when to retire legacy components after handling active workflows and retained records. Never delete a CRD to clean up test data.

This change records the decision only. Offline checks cover workflow structure. Worker arguments, live inference and runtime behavior remain unverified.
