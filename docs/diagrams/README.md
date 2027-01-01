# 架构图与源码 / Architecture diagrams and source

每张图都有中英文 SVG 和同名的 Archify JSON 源文件。下表使用仓库相对路径，查看历史版本时可直接打开同一版本的实现。

Each SVG has a matching Archify JSON file. Relative links below open the implementation in the same revision as the diagram.

| 视图 / View | 中文 | English | 实现 / Implementation |
| --- | --- | --- | --- |
| 单进程架构 / In-process execution | [双运行时](agent.zh-CN.svg) | [Two runtimes](agent.en.svg) | [Executor](../../internal/plugin/executor.go) · [LLM](../../internal/runtime/llm/runtime.go) · [Eino](../../internal/runtime/agent/runtime.go) · [Chat model](../../internal/runtime/agent/model.go) |
| 工具权限 / Tool access | [授权边界](../design.zh-CN.md) | [Permissions](../design.en.md) | [Local tools](../../internal/runtime/agent/tools.go) · [MCP](../../internal/runtime/agent/mcp.go) · [Sidecar](../../examples/plugin.yaml) |
| 单次推理 / Chat completion | [LLM 路径](current.zh-CN.svg) | [LLM path](current.en.svg) | [HTTP](../../internal/server/server.go) · [Profile](../../internal/plugin/provider.go) · [Provider](../../internal/ai/provider.go) · [SSE](../../internal/ai/stream.go) |
| 任务生命周期 / Task lifecycle | [轮询与超时](poll.zh-CN.svg) | [Polling and timeouts](poll.en.svg) | [Policy](../../internal/plugin/policy.go) · [Task state](../../internal/plugin/executor.go) · [Failures](../../internal/plugin/log.go) |

轮询图中的 5 秒为默认间隔。每次尝试共用一个时限，进程重启会丢失任务状态。工具和模型调用的耗时都计入时限。

The polling interval defaults to five seconds. One deadline covers all model and tool calls in an attempt. Restarting the process loses task state.
