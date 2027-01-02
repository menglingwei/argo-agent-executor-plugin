# 安全问题反馈

**简体中文** · [English](SECURITY.md)

请使用 GitHub 的[私密漏洞报告](https://github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/security/advisories/new)。也可以在仓库的 **Security → Report a vulnerability** 进入。若入口不可用，请仅在公开 Issue 请求维护者提供私密联系方式，不要公开漏洞细节。

## 报告内容

- 受影响的插件版本或镜像摘要、Argo 和 Kubernetes 版本、运行时与必要配置。
- 触发条件、预期行为、实际影响，以及使用合成数据的最小复现步骤。
- 脱敏后的日志、时间和可行的缓解措施。请勿上传令牌、kubeconfig、Secret、私有提示词或客户数据。

请只在获授权的隔离环境验证。若凭据已泄露，请先撤销或轮换，并按所在组织的流程处置。

## 后续沟通

请在私密报告内与维护者确认影响、修复和披露安排。报告旧版本时请注明最新版本是否仍受影响，若未知请直接说明。不要在公开 PR、Issue 或 Actions 日志中提前披露。普通使用问题见[操作指南](docs/user-guide.zh-CN.md)。
