# watchdog.Dockerfile — Go job-stuck guardian (Phase 4).
FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/watchdog ./cmd/watchdog

FROM alpine:3.19
RUN apk --no-cache add ca-certificates
COPY --from=builder /out/watchdog /usr/local/bin/watchdog
WORKDIR /app
ENTRYPOINT ["/usr/local/bin/watchdog"]