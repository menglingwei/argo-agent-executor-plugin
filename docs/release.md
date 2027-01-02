# GHCR 镜像发布 / Publishing to GHCR

[中文首页](../README.zh-CN.md) · [English overview](../README.md) · [CI](../.github/workflows/ci.yaml) · [Release](../.github/workflows/release.yaml)

## 1. 本地检查 / Local checks

从干净的 main 分支开始。更新 Makefile 和 examples/plugin.yaml 的版本，运行 `make plugin-configmap` 同步生成清单。双架构加载需要支持多平台的 Docker 镜像存储。Kind 使用本机架构。完整回归会调用真实模型并消耗额度，环境要求见[部署指南](../deploy.md)。

Start on a clean main branch. Update the version in Makefile and examples/plugin.yaml and regenerate the ConfigMap. Loading both images locally requires a multi-platform image store. Kind uses the native architecture. Live tests consume model quota. See [deployment](../deploy.en.md) for prerequisites.

```sh
make plugin-configmap
make vet test build
make docker-multi VERSION=local-multi
kubectl config current-context
make plugin-deploy KIND_CLUSTER=argo-plugin-test
make kind-truncation-test MODEL=deepseek-v4.1-flash
make kind-regression MODEL=deepseek-v4.1-flash VISION_MODEL=qwen3.8-max
```

## 2. 发布 / Publish

将通过检查的改动合入 main。确认 GitHub CI 成功后，仅为未发布的新版本推送标签。以下以补丁发布为例。不要移动已发布的标签。

Merge reviewed changes into main and wait for CI. Tag only a new version. The commands below illustrate a patch release. Never move a published tag.

```sh
git switch main
git pull --ff-only
: "${NEW_VERSION:?Set NEW_VERSION to an unpublished vX.Y.Z}"
git tag "$NEW_VERSION"
git push origin "refs/tags/$NEW_VERSION"
gh run list --workflow release.yaml
```

GitHub 托管运行器会重新执行 Go 1.26 和 1.27 检查。发布任务只接受 main 历史中的稳定版本 vX.Y.Z。通过内置 GITHUB_TOKEN 登录 GHCR。只有发布任务需要 packages:write。无需向 GitHub 上传本地密钥或模型凭据。

GitHub-hosted runners repeat the Go 1.26 and 1.27 checks. Publication accepts stable vX.Y.Z tags on main history. Only the publish job gets packages:write and signs into GHCR with GITHUB_TOKEN. No personal token or model credentials are needed in Actions.

Buildx 为 linux/amd64 和 linux/arm64 生成同一镜像索引。每次发布写入版本和 sha-短提交号标签。只有最高稳定版本才更新 latest。请勿使用单架构 docker-push 覆盖这些标签。

Buildx publishes one index for linux/amd64 and linux/arm64 with version and short commit tags. Only the highest stable version updates latest. Avoid overwriting these tags with a single-platform push.

## 3. 验证与回退 / Verification and rollback

首次发布后检查 [Package 设置](https://github.com/orgs/AgentInfraLabs/packages/container/agent-executor-plugin/settings)。公开前检查镜像内容和元数据。公开后用空凭据验证拉取。生产部署建议固定索引摘要。回退时恢复上一个已验证摘要，为新工作流检查实际使用的镜像。

Check [package settings](https://github.com/orgs/AgentInfraLabs/packages/container/agent-executor-plugin/settings) after the initial push. Review image contents and metadata before enabling public access. Check anonymous pulls using an empty auth file. Pin production to the index digest. Roll back by restoring the previous verified digest and checking the image used by new workflows.

```sh
IMAGE=ghcr.io/agentinfralabs/agent-executor-plugin:v0.3.1
docker buildx imagetools inspect "$IMAGE"
auth=$(mktemp)
printf '{"auths":{}}\n' > "$auth"
podman pull --authfile "$auth" "$IMAGE"
rm -f "$auth"
```

Kind 本地镜像可能与远端同名。重新拉取后，将本机架构镜像以唯一标签导入 Kind，核对工作流 Pod 的 imageID，再跑真实工作流。发布任务不会访问或修改任何集群。

Local Kind images may share a tag with a remote image. Pull the release, load the native image into Kind under a unique tag and check the workflow Pod imageID during a live run. Publishing does not deploy to any cluster.
