# Contributing

[简体中文](CONTRIBUTING.md) · **English** · [Overview](README.en.md)

We welcome bug reports, documentation and code. Use [private reporting](SECURITY.en.md) for suspected vulnerabilities. Keep reproduction details out of public issues.

## Make a change

1. Branch from the latest `main`, using a fork if needed. Discuss workflow interface changes, tool access or execution boundaries in an issue first. Explain the intended behavior and compatibility impact.
2. Use Go 1.26 or later. Keep each change focused and add regression tests. Follow the existing copyright and SPDX format for new Go files. Preserve existing author notices.
3. Update both languages and relevant examples. After editing `examples/plugin.yaml`, run `make plugin-configmap` and commit the generated ConfigMap.

## Verify the change

```sh
make fmt vet test build
go mod tidy -diff
git diff --check
```

For dependency changes, run `make notices` with Python 3 and Go 1.26. Review upstream terms, notices, nested components and new restrictions. Commit the [inventory](THIRD_PARTY_NOTICES.txt) and update [distribution notes](licenses/README.md) as needed. The generator cannot decide license compatibility.

Functional acceptance uses Argo Workflows on dedicated Kind with live models. Follow the [deployment guide](deploy.en.md) for credentials. Calls consume quota. Use approved inputs only. If you lack access, say so in the PR so a maintainer can verify before merge.

```sh
make kind-test MODEL=deepseek-v4.1-flash
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

The second command includes the first smoke test. For truncation changes, also run `make kind-truncation-test MODEL=deepseek-v4.1-flash` and check the expected failure reason.

## Open a pull request

Describe the problem, behavior change, commands and results. Redact credentials, model inputs and outputs, and private endpoints from workflow records. Exclude local settings and binaries.

Submit only material you have the right to contribute. Under section 5 of the [Apache License 2.0](LICENSE), contributions intentionally submitted for inclusion are licensed under those terms unless explicitly stated otherwise. Include sources and license terms for third-party material.
