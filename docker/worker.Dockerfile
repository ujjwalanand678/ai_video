# worker.Dockerfile — Go background worker (Phase 3 queue consumer).
# Now building the real consumer and installing FFmpeg for generation.
FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/worker ./cmd/worker

FROM alpine:3.19
RUN apk --no-cache add ca-certificates ffmpeg font-dejavu
COPY --from=builder /out/worker /usr/local/bin/worker
COPY --from=builder /app/config /app/config
WORKDIR /data
ENTRYPOINT ["/usr/local/bin/worker"]
