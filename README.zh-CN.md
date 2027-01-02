# Argo Workflows Agent Executor Plugin

**简体中文** · [English](README.md)　|　[客户操作指南](docs/user-guide.zh-CN.md) · [管理员部署](deploy.md) · [兼容性矩阵](docs/compatibility.md) · [系统设计](docs/design.zh-CN.md) · [镜像发布](docs/release.md)

[![Apache License 2.0](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE) · [贡献指南](CONTRIBUTING.zh-CN.md) · [私密漏洞报告](SECURITY.zh-CN.md)

在 Argo Workflows 中把模型调用或 Eino 智能体作为一个步骤运行。Argo 编排依赖、并行和重试，插件负责执行步骤并把最终文本写入输出参数 `result`。

**兼容性**　插件 `v0.3.1` 已通过 Argo Workflows `v3.5.15`、`v3.6.19`、`v3.7.18`、`v4.0.17` 和 `v4.1.8` 的[真实工作流验证](docs/compatibility.md)。

## 快速开始

- **已有可用环境**　按[客户操作指南](docs/user-guide.zh-CN.md)提交第一个任务，确认返回 `ARGO_OK`，再尝试只读工具。无需在本机配置模型密钥。
- **首次部署**　管理员按[部署指南](deploy.md)配置凭据、安装插件并发布通用模板，再把命名空间、服务账号和可用模型名交给用户。

| 任务 | 模板入口 | 执行方式 |
| --- | --- | --- |
| 摘要、分类、图片理解 | `agent-exec` | `llm` · 一次模型请求，可聚合 SSE 文本 |
| 读取输入、分步推理 | `eino-exec` | `agent` · Eino 多轮推理，工具只读 |

安装完成后，使用已配置的 `argo`、`kubectl` 和 `jq` 运行以下命令。请按实际环境替换命名空间、模型和服务账号。此示例通过 `agent-executor` 模板调用真实模型，可能产生费用。

```sh
export NS=argo MODEL=deepseek-v4.1-flash
WF=$(argo submit -n "$NS" --from workflowtemplate/agent-executor \
  --serviceaccount argo-workflow -o name \
  -p model="$MODEL" -p outputFormat=text -p task-timeout=2m \
  -p task='Return only ARGO_OK without punctuation.')
argo wait -n "$NS" "$WF"
kubectl -n "$NS" get workflow "$WF" -o json |
  jq -er '.status.nodes[.metadata.name] | select(.phase=="Succeeded")
    | .outputs.parameters[] | select(.name=="result") | .value'
```

成功时会显示 `Succeeded`，最后一行是 `ARGO_OK`。下面是[三步示例](examples/demo-result-handoff.yaml)的执行流程。前两步将结果传给下一步，最后由 Eino 读取名为 `note` 的输入文件。按[验收步骤](docs/compatibility.md)运行时，脚本会自动创建和清理随机测试输入。

```mermaid
flowchart LR
    A["generate · LLM"] -->|NOTE| B["stream · SSE"]
    B -->|note| C["read · Eino"]
    C --> D["read_file → result"]
```

Kind 实测结果 · Argo Workflows `v4.1.8` · `agent-live-vkrlz`

```text
generate  Succeeded  NOTE
stream    Succeeded  note
read      Succeeded  2 turns, file contents verified
```

## 编写工作流

下方是 `spec.templates` 中的一个步骤。先在工作流参数中定义 `model`。完整示例见[步骤间传参](examples/demo-result-handoff.yaml)。

```yaml
- name: summarize
  plugin:
    agent:
      runtime: llm
      provider: dashscope
      model: "{{workflow.parameters.model}}"
      systemPrompt: "用一句话概括变更。"
      task: "新增系统提示词支持，修复超时日志。"
      timeout: 10m
```

两种运行时都要求 `provider`、`model`、`task`。`systemPrompt` 可选。直接编写 Agent 步骤时还要设置唯一的 `taskId` 和 `tools`。内置[通用模板](examples/workflow-template-agent-executor.yaml)已指定 `dashscope`，在 Eino 入口也已选定工具。

## 运行架构

![单进程中的 LLM 与 Eino](docs/diagrams/agent.zh-CN.svg)

轮询不会重置时限。任务状态保存在插件内存中，重启可能重复推理和计费。只向模型发送获准的数据。

[轮询时序](docs/diagrams/poll.zh-CN.svg) · [超时与失败处理](docs/llm-runtime.zh-CN.md) · [架构决策](docs/adr/0003-in-process.zh-CN.md) · [图与源码](docs/diagrams/README.md)

## 示例与验证

| 示例 | 用途 |
| --- | --- |
| [demo-agent-pipeline](examples/demo-agent-pipeline.yaml) | 四步 LLM 流水线，两次定时暂停 |
| [demo-long-task](examples/demo-long-task.yaml) | 并行调用与结果汇总 |
| [demo-result-handoff](examples/demo-result-handoff.yaml) | 文本生成、流式处理、工具读取 |
| [eino-review](examples/eino-review.yaml) | 四个多轮 Agent 步骤，需先[准备输入](deploy.md#5-在插件内运行-eino) |
| [demo-limits](examples/demo-limits.yaml) | 故意触发超时和轮数耗尽，预期 Failed |

开发环境需要 Go 1.26 或更高版本。

```sh
make build vet test
argo lint --offline examples/demo*.yaml examples/workflow-template*.yaml examples/eino-review.yaml
```

完整回归在专用 Kind 命名空间执行，要求不存在 `agent-input` 和 `agent-policy`。它会提交 16 个工作流并消耗模型额度。分项命令见[部署指南](deploy.md#3-验证)。

```sh
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

## 开源协议

Copyright 2027 Menglingwei and contributors. 项目原创代码和文档采用 [Apache License 2.0](LICENSE)。依赖、证书包和架构图中的第三方材料保留各自的许可，详见[项目声明](NOTICE)、[第三方许可原文](THIRD_PARTY_NOTICES.txt)和[分发说明](licenses/README.md)。
