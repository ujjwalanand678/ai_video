# --- Build Stage ---
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy dependency manifests
COPY backend/go.mod backend/go.sum ./
RUN go mod download

# Copy source code
COPY backend/cmd ./cmd
COPY backend/internal ./internal

# Build Go binaries
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/api-gateway ./cmd/api/main.go
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/worker ./cmd/worker/main.go
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/media-worker ./cmd/media-worker/main.go
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/watchdog ./cmd/watchdog/main.go

# --- Final Production Stage ---
FROM alpine:3.19

# Install FFmpeg, DejaVu fonts (used by local FFmpeg fallback text rendering), and CA certificates
RUN apk add --no-cache ffmpeg font-dejavu ca-certificates

WORKDIR /app

# Copy compiled binaries from builder
COPY --from=builder /app/api-gateway .
COPY --from=builder /app/worker .
COPY --from=builder /app/media-worker .
COPY --from=builder /app/watchdog .

# Expose API Gateway port
EXPOSE 8080

# Default cmd runs the API gateway
CMD ["./api-gateway"]