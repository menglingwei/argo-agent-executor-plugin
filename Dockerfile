FROM golang:1.26-alpine AS builder
ENV GOTOOLCHAIN=local CGO_ENABLED=0
WORKDIR /app
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build go build -ldflags="-s -w" -o /plugin ./cmd/agent-executor-plugin

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /plugin /plugin
USER 65532:65532
EXPOSE 4357
ENTRYPOINT ["/plugin"]
