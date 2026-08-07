# backend.Dockerfile — Go API Gateway stub (Phase 1)
# Phase 7 will extend this into a multi-stage production image with FFmpeg.
FROM golang:1.26-alpine AS builder

WORKDIR /app

# Copy go.mod only first for layer caching (no external deps in Phase 1)
COPY backend/go.mod ./
RUN go mod download

COPY backend/ ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/api ./cmd/api

FROM alpine:3.19
RUN apk --no-cache add ca-certificates
COPY --from=builder /out/api /usr/local/bin/api
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]