# 贡献指南

**简体中文** · [English](CONTRIBUTING.md) · [项目首页](README.zh-CN.md)

欢迎提交问题、文档改进和代码。疑似漏洞请走[私密报告渠道](SECURITY.zh-CN.md)，不要公开提交复现细节。

## 开始修改

1. 从最新的 `main` 创建分支。外部贡献者可以先 fork 仓库。涉及工作流接口、工具权限或执行边界的改动，请先在 Issue 说明目标和兼容性影响。
2. 使用 Go 1.26 或更高版本。改动聚焦一个问题，补上对应测试。新 Go 文件沿用现有的版权和 SPDX 格式，保留已有作者声明。
3. 同步中英文说明和示例。修改 `examples/plugin.yaml` 后执行 `make plugin-configmap`，一起提交生成的 ConfigMap。

## 提交前验证

```sh
make fmt vet test build
go mod tidy -diff
git diff --check
```

依赖变更时用 Python 3 和 Go 1.26 执行 `make notices`。检查上游许可、NOTICE、嵌套组件和新增限制，提交更新后的 [第三方清单](THIRD_PARTY_NOTICES.txt) 及必要的[说明](licenses/README.md)。清单生成器不会替你做兼容性判断。

功能验收使用专用 Kind 集群中的 Argo Workflow 和真实模型。按[部署指南](deploy.md)准备凭据。测试会消耗模型额度，先确认输入可发送。没有环境时请在 PR 中说明，由维护者在合入前补验。

```sh
make kind-test MODEL=deepseek-v4.1-flash
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

第一条是快速检查，第二条包含第一条。涉及截断处理时，另执行 `make kind-truncation-test MODEL=deepseek-v4.1-flash`，核对预期失败原因。

## 提交 Pull Request

说明问题、行为变化、验证命令和结果。若提供工作流记录，请删除凭据、模型输入输出和私有地址。不要提交本地配置或二进制。

请只提交有权贡献的内容。按 [Apache License 2.0 第 5 条](LICENSE)，除非明确另有声明，有意提交并用于纳入项目的贡献适用该许可。引用第三方材料时请附来源及许可。
