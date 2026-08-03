# Model Integration Guide

## `modelConfig.json`
```json
{
  "routing_rules": {
    "free_tier": { "text_to_video": {"provider": "self_hosted", "endpoint": "http://gpu-service:8000/v1/wan/generate"}, ... },
    "pro_tier": { ... },
    "premium_tier": { ... }
  }
}
```

- **Add a new self‑hosted model**: Deploy the model container, expose a `/v1/<model>/generate` endpoint, then reference it in the `free_tier` or `pro_tier` section.
- **Add a paid API model**: Obtain the API key, set it in `backend/.env`, and add an entry under `provider": "fal_ai"` with the appropriate `model_id`.
- **Testing**: Use `curl` or Postman to POST a payload to the endpoint and verify a `job_id` is returned.
