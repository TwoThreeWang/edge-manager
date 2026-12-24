FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
COPY web ./web
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /edge-manager .
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /edge-manager /usr/local/bin/edge-manager
ENTRYPOINT ["/usr/local/bin/edge-manager"]
