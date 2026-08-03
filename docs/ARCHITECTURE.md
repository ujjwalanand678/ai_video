# Architecture Overview

```mermaid
flowchart LR
    subgraph Client[Client Layer]
        Web[Web Studio (Next.js)]
        Android[Android App (Kotlin)]
    end
    subgraph API[API Gateway (Go Gin)]
        Auth[Auth & JWT]
        Router[Dynamic Model Router]
        Queue[Redis Queue]
    end
    subgraph Workers[Background Workers]
        Video[Video Generation Workers]
        Media[Media Processing (FFmpeg) Queue]
    end
    subgraph Infra[Infrastructure]
        K8s[Kubernetes (EKS)]
        GPU[GPU Nodes (A10G)]
        DB[PostgreSQL]
        Cache[Redis]
        CDN[Cloudflare R2 & CDN]
    end
    Client -->|REST / WS| API
    API -->|Enqueue jobs| Queue
    Queue --> Workers
    Workers -->|Store results| DB
    Workers -->|Upload media| CDN
    Infra --> API & Workers
```

The diagram shows the high‑level data flow: clients call the Go API Gateway, which routes requests, enqueues jobs in Redis, workers process video generation and media processing, and results are stored in PostgreSQL and delivered via Cloudflare R2.
