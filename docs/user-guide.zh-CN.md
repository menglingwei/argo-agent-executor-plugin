# 客户操作指南 · Argo Workflows Agent Executor Plugin

**简体中文** · [English](user-guide.en.md) · [项目首页](../README.zh-CN.md) · [管理员部署](../deploy.md)

本指南使用已安装的 [WorkflowTemplate](../examples/workflow-template-agent-executor.yaml)。先用一条固定回复确认模型可用，再用 Eino 统计输入文件。两个示例都会调用真实模型，可能产生费用。只需要文本生成时，完成第 3 步即可。

## 1. 检查环境和权限

准备好已连接目标集群的 `kubectl`、Argo CLI（`argo`）和 `jq`。在同一个终端中按顺序执行下列命令。将 `NS`、`MODEL` 和后续的服务账号 `argo-workflow` 换成管理员提供的值。Eino 需要支持工具调用的模型。

```sh
export NS=argo
export MODEL=deepseek-v4.1-flash
kubectl config current-context
kubectl -n "$NS" get workflowtemplate agent-executor
kubectl auth can-i create workflows.argoproj.io -n "$NS"
kubectl auth can-i get workflows.argoproj.io -n "$NS"
kubectl auth can-i watch workflows.argoproj.io -n "$NS"
```

确认集群上下文正确、模板名为 `agent-executor`、三次权限检查都返回 `yes`。若模板不存在，先请管理员完成[安装和模板发布](../deploy.md#2-权限与安装)。`argo wait` 还需要查看工作流状态变化的权限。

> 提示词和结果会出现在 Argo 记录中。不要输入密钥、客户隐私或未经授权的代码。工具读取的数据也可能发送给模型。

## 2. 提交第一次模型调用

```sh
WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p outputFormat=text -p task-timeout=2m \
  -p systemPrompt='只输出用户要求的内容。' \
  -p task='仅返回 ARGO_OK，不要添加标点。')
echo "$WF"
```

终端打印本次工作流名称，例如 `agent-executor-xxxxx`。这表示提交成功。保存这个名称，方便稍后查询。重复提交会新建工作流，可能再次计费。

## 3. 等待完成并提取结果

```sh
argo wait -n "$NS" "$WF"
argo get -n "$NS" "$WF"
kubectl -n "$NS" get workflow "$WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .outputs.parameters[] | select(.name=="result") | .value'
```

预期状态为 `Succeeded`，最后一行是 `ARGO_OK`。上面的查询读取单步骤模板根节点的 `result`。多步骤 DAG 请按任务名选择节点，参考[步骤间传参示例](../examples/demo-result-handoff.yaml)。

也可在 Argo UI 的 Workflows 页面选择目标命名空间，搜索刚才打印的工作流名，点击节点，在 Outputs 中查看参数 `result`。通用模板默认在完成 600 秒后清理工作流，需留存的结果请及时保存。

## 4. 可选：用 Eino 读取输入列表

此步骤只统计插件启动时获得的输入快照。它无法浏览你的电脑或代码仓库。仅在管理员确认输入适合发送给模型后运行。

```sh
AGENT_WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --entrypoint eino-exec --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p taskId=inventory -p task-timeout=2m -p max-turns=4 \
  -p systemPrompt='仅报告文件数量，不输出文件名或内容。' \
  -p task='调用 list_files 列出根目录 . 的输入，返回文件总数。')
echo "$AGENT_WF"
argo wait -n "$NS" "$AGENT_WF"
kubectl -n "$NS" get workflow "$AGENT_WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .message, (.outputs.parameters[] | select(.name=="result") | .value)'
```

预期状态为 `Succeeded`。输出包含模型、轮数和文件总数。无输入时返回 `0` 是正常结果。典型的 `turns=2` 表示先请求工具，再根据结果回答。

## 5. 改成自己的任务

复制第 2 步命令，替换两个提示词后重新执行第 3 步。下表列出通用模板的提交参数。

| 参数 | 用法 |
| --- | --- |
| `model` | 必填。使用账号已开通的模型名称。 |
| `systemPrompt` | 可选。定义角色、语言和格式，例如“用中文写三条摘要”。 |
| `task` | 必填。写明目标并提供允许发送的材料。 |
| `outputFormat` | 仅 LLM。默认 `json`，普通文本传 `text`。 |
| `image` | 仅 LLM。传入可访问的 HTTP(S) 或 data URL，选择支持图片的模型。 |
| `task-timeout` | 覆盖整个步骤的时限，包括重试和工具调用。内置默认 1h，上限 24h。 |
| `taskId` | Eino 必填。同一工作流中每个独立任务使用不同标识。 |
| `max-turns` | 仅 Eino。正整数。内置默认 8，上限 100。 |

时限和轮数以管理员配置为准。省略时继承部署默认值。

## 6. 排查问题

在同一终端查询出错的工作流。排查 Eino 时把第一行换成 `NAME="$AGENT_WF"`。

```sh
NAME="$WF"
kubectl -n "$NS" get workflow "$NAME" -o json |
  jq -r '.status.nodes[]? | [.displayName, .phase, .message] | @tsv'
```

| 现象 | 处理方法 |
| --- | --- |
| `Forbidden` / `NotFound` | 检查集群、命名空间、模板名和权限。旧工作流可能已过期。 |
| `Running` | 插件正在轮询。先检查耗时，避免重复提交。 |
| `Error` | 检查非空 task、模型名、taskId 和预算上限。 |
| `Failed` · `maxTurns` | 简化任务，或在上限内增加 `max-turns`，为工具返回后的回答留出一轮。 |
| `Failed` · `timed out` | 缩短输入，或在策略范围内增加 `task-timeout`。 |
| `provider_http` | 请管理员根据 HTTP 状态码检查模型授权、额度和服务状态。 |

求助时提供命名空间、工作流名、失败步骤、时间和脱敏后的错误信息。不要提交密钥或整份工作流记录。
