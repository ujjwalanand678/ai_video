# Media Processing Service

## Goal
Offload all FFmpeg‑based video compositing, cropping, and watermarking from the core worker processes to a dedicated, auto‑scaling media‑processing queue.

## Architecture
- **Queue**: Redis stream `media_jobs`.
- **Worker**: Separate Go service (`media-worker`) that pulls jobs, runs FFmpeg commands, stores the output in Cloudflare R2, and publishes a `media.completed` event to `jobs_events`.
- **Autoscaling**: Deploy the worker as a Kubernetes Deployment with a Horizontal Pod Autoscaler based on the length of the `media_jobs` stream.

## Job Payload Example
```json
{
  "job_id": "123e4567-e89b-12d3-a456-426614174000",
  "source_url": "r2://raw/input.mp4",
  "operations": [
    {"type": "watermark", "params": {"image": "r2://assets/watermark.png"}},
    {"type": "crop", "params": {"aspect": "9:16"}},
    {"type": "thumbnail", "params": {"time": "00:00:01"}}
  ]
}
```

## Implementation Notes
- Use the Go `exec.CommandContext` with a timeout to avoid runaway FFmpeg processes.
- Validate all input URLs and parameters before invoking FFmpeg.
- Emit `media.failed` events on error for retry logic.

## Deployment (Kubernetes Example)
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: media-worker
spec:
  replicas: 2
  selector:
    matchLabels:
      app: media-worker
  template:
    metadata:
      labels:
        app: media-worker
    spec:
      containers:
      - name: worker
        image: myrepo/media-worker:latest
        envFrom:
        - secretRef:
            name: media-worker-secrets
        resources:
          requests:
            cpu: "250m"
            memory: "256Mi"
          limits:
            cpu: "500m"
            memory: "512Mi"
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: media-worker-hpa
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: media-worker
  minReplicas: 2
  maxReplicas: 20
  metrics:
  - type: External
    external:
      metric:
        name: redis_stream_length
        selector:
          matchLabels:
            stream: media_jobs
      target:
        type: AverageValue
        averageValue: "10"
```
