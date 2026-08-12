# media-worker.Dockerfile — Go post-processing consumer (Phase 3).
# Consumes the media_jobs stream and runs FFmpeg filter pipelines.
FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY backend/go.mod ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/media-worker ./cmd/media-worker

FROM alpine:3.19
RUN apk --no-cache add ca-certificates ffmpeg font-dejavu
COPY --from=builder /out/media-worker /usr/local/bin/media-worker
WORKDIR /data
ENTRYPOINT ["/usr/local/bin/media-worker"]
