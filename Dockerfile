FROM golang:1.24-alpine AS builder
RUN apk --no-cache add ca-certificates
ENV GOTOOLCHAIN=local
WORKDIR /app
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /plugin ./cmd/agent-executor-plugin

FROM scratch
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /plugin /plugin
EXPOSE 4357
ENTRYPOINT ["/plugin"]