# Argo Agent Executor Plugin

[中文设计](docs/design.zh-CN.md) · [中文部署](deploy.md) · [Design](docs/design.en.md) · [Deployment](deploy.en.md)

在 Argo Workflows 中调用兼容 OpenAI 的模型。当前支持单次对话请求和异步轮询。Agent SDK、多轮工具调用和独立 Worker 属于后续设计。

Run an OpenAI-compatible chat completion from Argo Workflows. The plugin supports asynchronous polling. Agent SDK integration, multi-turn tools and isolated workers are planned.

```yaml
- name: summarize
  plugin:
    agent:
      runtime: llm
      provider: dashscope
      model: "{{workflow.parameters.model}}"
      task: "Summarize the changes in this release."
```

上例需要定义工作流参数 model。旧模板可保留 `plugin.ai`。两个入口只能选一个，默认运行时为 `llm`。成功时读取输出参数 `result`。

Define the workflow parameter model for this example. Existing templates can keep `plugin.ai`. Choose one key per template. The runtime defaults to `llm`. Read the output parameter `result` on success.

## 本地验证 / Local checks

```sh
make build vet test
argo lint --offline examples/demo*.yaml examples/workflow-template*.yaml
```

[流水线 / Pipeline](examples/demo-agent-pipeline.yaml) · [轮询 / Polling](examples/demo-long-task.yaml) · [通用模板 / WorkflowTemplate](examples/workflow-template-agent-executor.yaml)
