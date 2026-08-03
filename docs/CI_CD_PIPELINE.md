# CI/CD Pipeline

## Continuous Integration
- Run `go test ./...` for Go backend.
- Run `npm test` and `eslint` for frontend.
- Run `pytest` for Python inference server.
- Lint all files with `golangci-lint`, `eslint`, and `flake8`.

## Continuous Deployment (GitHub Actions)
```yaml
name: CI/CD
on:
  push:
    branches: [ main ]
jobs:
  build:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - name: Set up Go
        uses: actions/setup-go@v4
        with:
          go-version: '1.22'
      - name: Test Backend
        run: go test ./...
      - name: Set up Node
        uses: actions/setup-node@v3
        with:
          node-version: '20'
      - name: Install Frontend
        run: npm ci
        working-directory: ./frontend
      - name: Lint Frontend
        run: npm run lint
        working-directory: ./frontend
      - name: Build Docker Images
        run: docker compose -f docker/docker-compose.yml build
      - name: Deploy to Staging
        if: github.ref == 'refs/heads/main'
        run: ./scripts/deploy.sh staging
```

The workflow runs tests, builds Docker images, and triggers a deployment script.
