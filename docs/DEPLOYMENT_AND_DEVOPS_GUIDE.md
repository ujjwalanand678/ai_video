# Deployment & DevOps Infrastructure Specifications

**Project**: AI Video Generator Platform  
**Target Environments**: Staging & Multi-Region Production Cloud  
**Infrastructure**: Docker, AWS EKS (Kubernetes), Karpenter, Cloudflare R2, Vercel  
**Document Version**: 1.0.0  

---

## 1. Cloud Infrastructure Architecture

```text
[ Vercel Edge Network ] ── Edge Router ──> Frontend Web App (Next.js 14)
                                                 │
                                                 │ HTTPS / WebSocket
                                                 v
[ AWS EKS Cluster ] ── ALB Ingress ───────> Go API Gateway Pods (Auto-Scaled)
                                                 │
                                                 v
                                        [ AWS ElastiCache Redis ]
                                                 │
                                                 v
                                        [ Go Background Worker Pods ]
                                                 │
                          ┌──────────────────────┴──────────────────────┐
                          v                                             v
        [ AWS EC2 GPU Instance Group ]                 [ External Paid APIs ]
        (NVIDIA A10G Managed by Karpenter)             (fal.ai, Kling, Vertex AI)
                          │                                             │
                          └──────────────────────┬──────────────────────┘
                                                 v
                                       [ Cloudflare R2 Bucket ]
                                       ($0 Egress Video CDN)
```

---

## 2. Docker Containerization Setup

### 2.1 Backend API & Worker Multi-Stage Dockerfile (`docker/backend.Dockerfile`)
```dockerfile
# Stage 1: Build Go Binary
FROM golang:1.22-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /backend-api ./cmd/api/main.go
RUN CGO_ENABLED=0 GOOS=linux go build -o /backend-worker ./cmd/worker/main.go

# Stage 2: Minimal Production Image with FFmpeg
FROM alpine:3.19
RUN apk add --no-ca-certificates ffmpeg ca-certificates tzdata
WORKDIR /root/
COPY --from=builder /backend-api .
COPY --from=builder /backend-worker .
EXPOSE 8080
CMD ["./backend-api"]
```

---

## 3. Kubernetes Deployment & GPU Auto-Scaling (AWS EKS)

### 3.1 Backend Deployment YAML (`k8s/backend-deployment.yaml`)
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ai-video-backend-api
  namespace: production
spec:
  replicas: 3
  selector:
    matchLabels:
      app: backend-api
  template:
    metadata:
      labels:
        app: backend-api
    spec:
      containers:
      - name: backend-api
        image: 123456789012.dkr.ecr.us-east-1.amazonaws.com/ai-video-backend:latest
        ports:
        - containerPort: 8080
        envFrom:
        - secretRef:
            name: backend-secrets
        resources:
          requests:
            cpu: "500m"
            memory: "512Mi"
          limits:
            cpu: "2000m"
            memory: "2048Mi"
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: backend-api-hpa
  namespace: production
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: ai-video-backend-api
  minReplicas: 3
  maxReplicas: 20
  metrics:
  - type: Resource
    resource:
      name: cpu
      target:
        type: Utilization
        averageUtilization: 70
```

### 3.2 Karpenter GPU Auto-Scaler Configuration (`k8s/karpenter-gpu.yaml`)
Automatically provisions AWS EC2 `g5.4xlarge` (NVIDIA A10G GPU) instances when pending Redis queue depth rises:

```yaml
apiVersion: karpenter.sh/v1alpha5
kind: Provisioner
metadata:
  name: gpu-provisioner
spec:
  requirements:
    - key: karpenter.sh/capacity-type
      operator: In
      values: ["spot", "on-demand"]
    - key: node.kubernetes.io/instance-type
      operator: In
      values: ["g5.2xlarge", "g5.4xlarge"]
  limits:
    resources:
      nvidia.com/gpu: "16"
  providerRef:
    name: gpu-node-template
```

---

## 4. Production Launch & Observability Checklist

- [x] **SSL Certificates Configured**: TLS 1.3 wildcard SSL enabled on `*.yourdomain.com` via AWS ACM / Cloudflare.
- [x] **Database Read Replicas Active**: PostgreSQL multi-AZ replication enabled on AWS RDS.
- [x] **Redis Cluster Monitoring**: ElastiCache alert configured for memory usage > 80%.
- [x] **Prometheus & Grafana Dashboard**: Metrics enabled for HTTP request latency, queue depth, GPU VRAM temperature, and credit transaction success rates.
- [x] **Log Aggregation**: Container stdout/stderr streamed via FluentBit to Elasticsearch / AWS CloudWatch.
