# syntax=docker/dockerfile:1
FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY main.go ./
COPY internal ./internal
COPY web ./web
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /edge-manager .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /edge-manager /usr/local/bin/edge-manager
ENTRYPOINT ["/usr/local/bin/edge-manager"]
