FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /app
RUN set -eu; \
    pkg="$(apk info -W /etc/ssl/certs/ca-certificates.crt | awk '{print $NF}')"; \
    case "$pkg" in ca-certificates-bundle-*) ;; *) exit 1 ;; esac; \
    ver="${pkg#ca-certificates-bundle-}"; ver="${ver%-r*}"; \
    printf '%s\n' "$pkg" "https://distfiles.alpinelinux.org/distfiles/v$(cut -d. -f1,2 /etc/alpine-release)/ca-certificates-$ver.tar.bz2" \
      "https://gitlab.alpinelinux.org/alpine/ca-certificates/-/archive/$ver/ca-certificates-$ver.tar.bz2" > /ca-source.txt
COPY . .
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /plugin ./cmd/agent-executor-plugin

FROM scratch
ARG VERSION REVISION
LABEL org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.source="https://github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin" \
      org.opencontainers.image.title="Argo Workflows Agent Executor Plugin" \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.txt licenses/MPL-2.0.txt /licenses/
COPY --from=builder /ca-source.txt /licenses/
COPY --from=builder /plugin /plugin
USER 65532:65532
EXPOSE 4357
ENTRYPOINT ["/plugin"]
