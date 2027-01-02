# Security reporting

[简体中文](SECURITY.zh-CN.md) · **English**

Use GitHub’s [private vulnerability form](https://github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/security/advisories/new) or open **Security → Report a vulnerability** in the repository. If unavailable, ask for a private contact in a public issue without posting vulnerability details.

## What to include

- Affected plugin version or image digest, Argo and Kubernetes versions, runtime and relevant configuration.
- Preconditions, expected behavior, observed impact and minimal reproduction steps using synthetic data.
- Redacted logs, timestamps and possible mitigations. Omit tokens, kubeconfig files, Secrets, private prompts and customer data.

Test only in authorized, isolated environments. Revoke or rotate exposed credentials promptly and follow your organization’s incident process.

## Follow-up

Coordinate impact assessment, fixes and disclosure with maintainers in the private report. For an older release, indicate whether the latest version is affected or still untested. Keep details out of public pull requests, issues and Actions logs until disclosure. For routine support see the [user guide](docs/user-guide.en.md).
