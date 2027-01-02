# Argo Workflows 兼容性矩阵 / Compatibility matrix

[部署指南](../deploy.md) · [Deployment](../deploy.en.md) · [上游发布版本 / Upstream releases](https://github.com/argoproj/argo-workflows/releases)

每个次版本抽取一个补丁版本，在隔离的本地 Kind 集群按版本顺序运行。表内为通过断言的真实 Workflow 名称及 UTC 完成时间。只覆盖列出的组合，不代表整个版本系列或上游维护承诺。

One patch per minor was exercised sequentially in an isolated local Kind cluster. Names and UTC completion times identify runs that passed the assertions. Coverage is limited to the exact combinations below.

| Controller + argoexec | WorkflowTemplate · `ARGO_OK` | DAG · LLM → SSE → Eino | 结果 / Result |
| --- | --- | --- | --- |
| [v3.5.15](https://github.com/argoproj/argo-workflows/releases/tag/v3.5.15) | `agent-executor-229vg` 2027-01-01T17:08:22Z | `agent-live-snlcc` 2027-01-01T17:09:04Z | 通过 / Pass |
| [v3.6.19](https://github.com/argoproj/argo-workflows/releases/tag/v3.6.19) | `agent-executor-z5cmp` 2027-01-01T17:09:47Z | `agent-live-zbn4z` 2027-01-01T17:10:29Z | 通过 / Pass |
| [v3.7.18](https://github.com/argoproj/argo-workflows/releases/tag/v3.7.18) | `agent-executor-hxcxp` 2027-01-01T17:11:12Z | `agent-live-54thp` 2027-01-01T17:11:52Z | 通过 / Pass |
| [v4.0.17](https://github.com/argoproj/argo-workflows/releases/tag/v4.0.17) | `agent-executor-mhpqn` 2027-01-01T17:12:51Z | `agent-live-j2pds` 2027-01-01T17:13:51Z | 通过 / Pass |
| [v4.1.8](https://github.com/argoproj/argo-workflows/releases/tag/v4.1.8) | `agent-executor-khc7p` 2027-01-01T17:14:46Z | `agent-live-6dwk6` 2027-01-01T17:15:47Z | 通过 / Pass |

## 测试条件 / Test profile

- Kind v0.32.0 · Kubernetes v1.36.1 · Linux ARM64 · Argo CLI v4.1.8 · namespace `argo`
- `ghcr.io/menglingwei/agent-executor-plugin:v0.3.1` · GHCR digest `sha256:b6ebe5df8098e3beca0b9990f7770902d089a739bfe21915d6bb4da3e0429982`
- DashScope · `deepseek-v4.1-flash` · [WorkflowTemplate](../examples/workflow-template-agent-executor.yaml) · [DAG](../examples/demo-result-handoff.yaml)

节点直接从 GHCR 拉取发布镜像。每轮使用对应版本发布清单中的 CRD、Controller 和同版本 argoexec。复用同一命名空间、账号、插件配置和模型 Secret，轮次之间删除测试工作流并替换控制器。通过 Kubernetes API 提交，未测试 Argo Server、UI、每个补丁版本或全部回归场景。

The node pulled the released image directly from GHCR. Each round used the selected release's CRDs, controller and matching argoexec. The namespace, accounts, plugin configuration and model Secret were shared across rounds. Test Workflows were removed and the controller replaced between runs. Submission used the Kubernetes API. This does not cover Argo Server, UI, every patch or the full regression suite.

## 权限条件 / RBAC profile

- [Workflow account](../deploy/agent-rbac.yaml) · `argo-workflow` · `watch workflowtasksets` · `patch workflowtasksets/status` · [token Secret](../deploy/agent-token.yaml)
- [Controller supplement](../deploy/controller-taskset-status.yaml) · `argo:argo` · `patch workflowtasksets/status` in `argo`

v3.5.15 首轮缺少令牌时出现 `FailedMount`。补齐令牌后单步成功，但控制器写任务集状态被拒绝。表中记录为补齐权限后的重跑。所有版本使用相同的补充授权，未逐版验证每条权限是否都必需。已有相应权限的安装无需重复绑定。

On v3.5.15 a missing token caused `FailedMount`. After provisioning it the single step succeeded but the controller was denied a task set status patch. The table shows the rerun after granting access. All versions used this same profile. Necessity of each individual grant was not tested per version. Skip redundant grants.

## 全新集群安装 / Fresh Helm installation

另在空白 Kind 集群按部署指南安装 Helm Chart `2.0.23`（Argo Workflows `v4.1.8`），沿用上述镜像和模型。只使用 Chart 创建的账号、令牌和 RBAC，未应用 `deploy/` 下的补充授权。三项权限检查均返回 `yes`。

A fresh Kind cluster used Helm chart `2.0.23` (Argo Workflows `v4.1.8`) with the same image and model. The chart supplied the account, token and RBAC. All three permission checks passed without applying supplemental manifests from `deploy/`.

| Workflow | 结果 / Result | UTC |
| --- | --- | --- |
| `agent-executor-bczcd` | Succeeded · `ARGO_OK` | 2027-01-01T17:20:26Z |
| `agent-live-zlkqb` | Succeeded · LLM → SSE → Eino | 2027-01-01T17:21:27Z |

## 复现 / Reproduce

按部署指南在专用 Kind 集群安装目标版本和插件。先按[客户指南](user-guide.zh-CN.md)第 1–3 步确认 `ARGO_OK`。再从仓库根目录执行以下命令，替换集群名和模型，确认没有已有的 `agent-input`。这会产生真实调用费用。

Follow the deployment guide in a dedicated Kind cluster, then verify `ARGO_OK` using [user guide](user-guide.en.md) steps 1–3. From the repository root, substitute your cluster and model below. Ensure there is no existing `agent-input`. Live calls consume quota.

```sh
export KIND_CLUSTER=compat-argo MODEL=deepseek-v4.1-flash
kubectl config current-context
kubectl -n argo get deploy -o wide
make kind-test KIND_CLUSTER="$KIND_CLUSTER" NAMESPACE=argo MODEL="$MODEL"
```

[验收脚本](../testdata/kind/test.sh)校验 `generate` 返回 `NOTE`、`stream` 返回 `note`、`read` 经 2 或 3 轮推理读回随机值，最后清理临时 ConfigMap。

The [check](../testdata/kind/test.sh) verifies `NOTE`, then `note`, then retrieval of the random value in two or three Eino turns. It removes its temporary ConfigMap on exit.

## Organization migration / 组织迁移复验

The new image `ghcr.io/agentinfralabs/agent-executor-plugin:v0.3.1` retains the index digest recorded above. After an anonymous pull, we repeated these live DashScope checks on Kind with Argo Workflows **v4.1.8**.

组织镜像沿用上表的索引摘要。匿名拉取后，本次仅在 Kind 的 Argo Workflows **v4.1.8** 上复验了以下真实百炼工作流。

| Workflow | Expected and observed / 预期与实测 |
| --- | --- |
| `agent-executor-btz4c` | Succeeded · `ARGO_OK` |
| `agent-live-jpzj6` | Succeeded · LLM → SSE → Eino tool call / 工具调用 |
| `agent-live-limits-t6vbx` | Failed as expected / 预期失败 · `deadline_exceeded`, `max_turns` |
