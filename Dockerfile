FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /app
COPY . .
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /plugin ./cmd/agent-executor-plugin

FROM scratch
ARG VERSION REVISION
LABEL org.opencontainers.image.source="https://github.com/menglingwei/argo-agent-executor-plugin" \
      org.opencontainers.image.title="Argo Agent Executor Plugin" \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /plugin /plugin
USER 65532:65532
EXPOSE 4357
ENTRYPOINT ["/plugin"]
