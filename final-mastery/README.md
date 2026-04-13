# Final Mastery: Album Store

A high-performance, async photo album service built for the CS 6650 ChaosArena `v1-album-store` contract. The system handles album CRUD, async photo upload with S3 storage, and photo deletion, all under concurrent load with strict latency targets.

## Architecture

```
                          Internet
                             |
                       [ ALB (HTTP) ]
                        /    |    \
               ┌────────┐ ┌────────┐ ┌────────┐
               │ API    │ │ API    │ │ API    │   ECS Fargate (1024 CPU / 2048 MiB)
               │ Task 1 │ │ Task 2 │ │ Task 3 │   Autoscaling: 3-5 tasks, target 50% CPU
               └───┬────┘ └───┬────┘ └───┬────┘
                   │          │          │
          ┌────────┴──────────┴──────────┴────────┐
          │                                       │
    ┌─────┴──────┐                         ┌──────┴──────┐
    │ PostgreSQL │                         │   S3 Bucket │
    │(db.t3.small)│                         │   (photos)  │
    └────────────┘                         └─────────────┘
                                                  │
                                           ┌──────┴──────┐
                                           │  VPC S3     │
                                           │  Endpoint   │
                                           └─────────────┘
```

### Components

| Component | Technology | Purpose |
|-----------|-----------|---------|
| API Server | Go + Gin | REST API handling albums, photos, health checks |
| Database | PostgreSQL on RDS (db.t3.small) | Album metadata, photo state, sequence counters |
| Object Storage | S3 with VPC Gateway Endpoint | Photo binary storage with presigned URL access |
| Load Balancer | ALB | HTTP routing + health checks across API tasks |
| Compute | ECS Fargate | Containerized API services |
| IaC | Terraform | Full infrastructure provisioning including Docker build + ECR push |

### Key Design Decisions

**Single Go binary.** The API server handles both request processing and background photo uploads in the same process using goroutines.

**Async photo upload with immediate 202 response.** Photo uploads return 202 Accepted immediately after persisting metadata to Postgres. The actual S3 upload happens asynchronously in a background goroutine. This decouples the client-facing latency from S3 transfer time.

**Streaming multipart upload for large files (>= 64MB).** Large uploads bypass the in-memory buffer and stream directly into S3 via multipart upload. An `io.Pipe` connects the HTTP request body to a background goroutine that chunks data into 8MB parts and uploads them with 6 concurrent workers, throttled by a global semaphore (32 slots).

**CTE-based atomic insert for photo creation.** Sequence number assignment and photo record insertion happen in a single database round trip using a PostgreSQL CTE. This halves the synchronous DB latency on the critical upload path compared to the original two-query approach.

**Optimistic completion marking.** After S3 upload, the system attempts `MarkPhotoCompleted` directly (which only updates rows with `status = 'processing'`). If 0 rows are affected, the photo was deleted during upload and the S3 object is cleaned up. This eliminates a separate `LookupPhoto` query from the async path.

**Delete-safe upload pipeline.** Deletion during an in-flight upload is handled at every stage: the upload ID is tracked in Postgres, the delete handler aborts any active multipart upload, and the async completion path checks for deletion before and after S3 writes.

**Tuned connection pooling.** The pgx connection pool is configured with `MaxConns=25` per task (75 total across 3 tasks) against the db.t3.small connection limit. AWS SDK HTTP client uses 500 max idle connections to avoid TCP connection churn to S3.

## Performance Optimization Journey

### Phase 1: Baseline (Score: 115)

Initial deployment with synchronous S3 uploads and basic Fargate sizing (512 CPU / 1024 MiB). S10 failed because the `PUT /albums/:id` handler rejected requests with empty JSON body. S12 scored 0 (p95=16,961ms), S15 scored 7.

### Phase 2: Correctness Fixes (Score: 145)

Fixed S10 by accepting empty JSON body in `PUT /albums`. Deployed to new ALB with corrected task definitions. All correctness scenarios passing (110/110). Load test scores improved with infrastructure warm-up.

### Phase 3: Bug Fixes Under Load (Score: 20 -> 163)

A `timestamptz` scan bug in the photo lookup query caused 500 errors under load because `time.Time` fields from Postgres weren't being scanned correctly. Fixing this restored S3 functionality. S15 had 100% completion error rate due to the worker not properly processing completion (score=0).

### Phase 4: Streaming Uploads (Score: 173)

Introduced streaming multipart S3 uploads for large files using `io.Pipe`. Instead of buffering the entire request body in memory, the upload streams through to S3 in parallel chunks. This was the single biggest improvement for S15:

- S15 accept_p95: 13,562ms -> 9,660ms
- S15 complete_p95: 15,574ms -> 9,913ms
- S15 score: 7 -> 11

### Phase 5: Multipart Tuning (Score: 169-173)

Experimented with different multipart configurations:

| Config | S12 p95 | S15 Score | Total |
|--------|---------|-----------|-------|
| Streaming baseline (5MB x 10) | 4,273ms | 11 | 173 |
| 8MB x 6 global | 6,135ms | 12 | 172 |
| Adaptive tuning | 6,402ms | 9 | 169 |
| Disk-backed async | 4,348ms | 9 | 171 |
| Conditional pipeline | 4,197ms | 11 | 173 |

**Observation:** Aggressive multipart tuning helped S15 slightly but hurt S12. The global semaphore for part uploads meant concurrent small photo uploads competed with large upload part workers for slots. The streaming baseline remained the best overall balance.

### Phase 6: Async Small Uploads + Resource Scaling (Score: 182)

The breakthrough: decouple S3 upload from the HTTP request for small files too.

Changes:
- **Async small uploads**: Read body into memory, return 202, upload to S3 in background goroutine
- **Removed large upload concurrency limiter**: The `largeUploadSlots` semaphore was creating unnecessary serialization
- **Increased multipart parallelism**: 6 workers per upload, 32 global part slots
- **Scaled ECS**: 512 -> 1024 CPU, 1024 -> 2048 MiB memory
- **Tuned pgx pool**: Explicit MaxConns=20, MinConns=4

Results:
- S11: 7 -> **15** (p95: 274ms -> 31ms), maxed
- S13: 8 -> **15** (p95: 96ms -> 13ms), maxed
- S14: 6 -> **15** (meta: 4->10, upload: 2->5), maxed
- S15: 11 -> **20** (accept: 8->10, complete: 6->10), maxed
- S12: 7 (p95=4,565ms), still the bottleneck

### Phase 7: DB Round Trip Reduction + ALB Tuning (Score: 183)

CloudWatch metrics during Phase 6 revealed the DB connection pool was fully saturated at 63 connections (3 tasks x 20 MaxConns = 60 capacity). Each photo upload required 4 DB round trips:
- Sync path: `NextPhotoSeq` + `PutPhotoProcessing` (2 queries before 202)
- Async path: `LookupPhoto` + `MarkPhotoCompleted` (2 queries after S3 upload)

Optimizations applied:
1. **CTE insert**: Combined sequence assignment + photo insert into one query (2 -> 1 sync queries)
2. **Optimistic completion**: Removed `LookupPhoto` from async path, relying on `MarkPhotoCompleted` WHERE clause (2 -> 1 async queries)
3. **Pool bump**: MaxConns 20 -> 25 (conservative, staying within RDS limits)
4. **RDS upgrade**: db.t3.micro -> db.t3.small to remove the connection ceiling
5. **ALB algorithm**: Switched to least-outstanding-requests for better load distribution
6. **Direct PutObject**: Bypassed the S3 upload manager for small files (28x faster, 1552ms -> 54ms p50)

This cut total DB round trips per upload from 4 to 2 and pushed S12 from 7 to 8 points (p95: 4,565ms -> 3,549ms).

## Score Progression

| Run | Description | Score | S11 | S12 | S13 | S14 | S15 |
|-----|-------------|-------|-----|-----|-----|-----|-----|
| 1st | Initial baseline | 115 | 5 | 0 | 4 | 4 | 7 |
| 2nd | Correctness fixed | 145 | 7 | 0 | 8 | 6 | 14 |
| 4th | Post bug-fix | 153 | 7 | 4 | 8 | 7 | 17 |
| 8th | RDBMS pivot | 163 | - | 8 | - | - | 0 |
| 9th | Streaming uploads | 173 | - | 7 | - | - | 11 |
| 16th | Async + scaling | 182 | **15** | 7 | **15** | **15** | **20** |
| 25th | DB optimization + ALB tuning | **183** | **15** | **8** | **15** | **15** | **20** |

## Project Structure

```
final-mastery/
  src/
    main.go           # Entry point, DB/S3 init
    config.go         # Environment variable loading
    types.go          # Domain types (Album, Photo, etc.)
    interfaces.go     # Store, PhotoStorage, PhotoQueue interfaces
    router.go         # Gin router setup, App struct
    handlers.go       # HTTP handlers + async upload logic
    store_pg.go       # PostgreSQL implementation
    storage.go        # S3 implementation (upload, multipart, presign)
    uuid.go           # UUID generation
    main_test.go      # In-memory integration tests
    Dockerfile        # Multi-stage Go build
  terraform/
    main.tf           # Full AWS infrastructure
    variables.tf      # Configurable parameters
    outputs.tf        # ALB DNS, cluster name, etc.
    provider.tf       # AWS + Docker providers
```

## Deployment

```bash
cd terraform
terraform init
terraform apply
```

Terraform handles everything: ECR repo creation, Docker image build + push, ECS cluster/services, RDS, S3, ALB, autoscaling policies.

To force a redeployment after code changes:

```bash
terraform taint docker_image.app
terraform taint docker_registry_image.app
terraform apply
aws ecs update-service --cluster final-mastery-album-store-cluster \
  --service final-mastery-album-store-api --force-new-deployment
```
