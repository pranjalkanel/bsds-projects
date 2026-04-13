# Final Mastery Report: Album Store

**Nickname:** smallpux | **Final Score:** 183/190

---

### 1. Submissions before passing all critical scenarios, and most common failure

It took about 4 submissions to pass all critical (correctness) scenarios. The most common failure was **S10 (per-album sequence numbering)**: my `PUT /albums` handler was rejecting requests with an empty JSON body, returning 400 instead of 200/201. After fixing that, a `timestamptz` scan bug in `LookupPhoto` caused intermittent 500 errors under load (crashed run 3 and run 7).

### 2. Where photo files are stored and why

Photos are stored in **Amazon S3** (with a VPC Gateway Endpoint for direct, low-latency access without NAT). I picked S3 because it scales to any number of concurrent uploads without provisioning storage, handles durability/availability automatically, and the VPC endpoint avoids per-GB data transfer costs. Local disk on Fargate containers would be ephemeral and not shared across tasks.

### 3. Deployment setup

- **3 ECS Fargate tasks** (1024 CPU / 2048 MiB each) running the same Go binary, autoscaling between 3-5 tasks at 50% CPU target
- **ALB** (Application Load Balancer) routing HTTP traffic to the tasks
- **RDS PostgreSQL 16** (db.t3.small) for metadata
- **S3 bucket** with VPC Gateway Endpoint for photo storage
- All provisioned via **Terraform** (single `terraform apply` builds the Docker image, pushes to ECR, and stands up the full stack)

### 4. Reverse proxy / load balancer

Yes. I use an **AWS ALB** with the **least-outstanding-requests** routing algorithm. It distributes incoming HTTP requests across the 3+ Fargate tasks, preferring the task with the fewest in-flight requests. It also performs health checks (`GET /health` every 15s) and drains connections gracefully on task replacement (30s deregistration delay).

### 5. How the background worker gets notified

There is no external queue or polling. When a photo upload arrives, the POST handler reads the body (or starts streaming for large files), returns **202 Accepted**, and kicks off a **background goroutine** (tracked via `sync.WaitGroup`) that uploads to S3 and marks the photo as completed. For large files (>=64MB), an `io.Pipe` streams the request body into an S3 multipart upload with 6 concurrent part-upload workers, throttled by a global semaphore of 32 slots.

### 6. Why `seq` is assigned in the POST handler

If the background worker assigned `seq`, two concurrent uploads to the same album could race and produce duplicate or out-of-order sequence numbers, and the ordering wouldn't reflect arrival order. By assigning `seq` synchronously in the POST handler (before returning 202), we guarantee a strict, gap-free ordering that matches request arrival. I ensure correctness under concurrency using a **CTE-based atomic query**: a single SQL statement increments `photo_sequences.next_seq` and inserts the photo row in one round trip, so no two concurrent requests can get the same sequence number.

### 7. What happens if the worker crashes mid-processing

If the background goroutine fails (e.g., S3 error, OOM, or task termination), the photo record stays in `status = 'processing'` in Postgres forever and becomes a zombie. The S3 bucket has a lifecycle rule that auto-aborts incomplete multipart uploads after 1 day, so partial S3 data gets cleaned up. However, there is no retry mechanism or dead-letter recovery; a photo stuck in `processing` would need manual intervention or a sweep job (which I didn't implement).

### 8. Database schema

Three tables:

- **`albums`**: `album_id` (PK), `title`, `description`, `owner`, `updated_at`. Stores album metadata.
- **`photo_sequences`**: `album_id` (PK), `next_seq`. A dedicated counter table for atomic per-album sequence assignment.
- **`photos`**: `(album_id, photo_id)` composite PK, `seq`, `status` (processing/completed/failed/deleted), `s3_key`, `upload_id` (tracks in-flight multipart upload for abort-on-delete), `failure_reason`, `created_at`, `updated_at`. Tracks photo lifecycle and S3 location.

### 9. Indexes

The primary keys (`album_id` on albums and photo_sequences, `(album_id, photo_id)` on photos) act as indexes. I did not add additional secondary indexes because the query patterns (lookup by album_id, lookup by album_id+photo_id, list photos by album_id) are all covered by the primary keys, and the dataset is small enough that extra indexes weren't needed.

### 10. Hardest load testing scenario and bottleneck discovered

**S12 (concurrent photo uploads)** was by far the hardest. The bottleneck was twofold: (1) **DB connection pool saturation**, where each upload required 4 DB round trips, and 3 tasks x 20 connections = 60 total against a db.t3.micro limit of ~85 usable connections; and (2) **ChaosArena's poll interval** for checking upload completion adds ~3.5s of latency we can't control. Even after optimizing upload latency to ~135ms, S12 p95 never dropped below ~3.5s.

### 11. Single most impactful change

**Making small file uploads async** (Phase 6). Instead of waiting for S3 to finish before responding, I read the body into memory, return 202 immediately, and upload in a background goroutine. Combined with scaling ECS from 512 to 1024 CPU, this single change jumped the score from 173 to 182: S11, S13, S14, and S15 all maxed out in one shot.

### 12. Handling concurrent writes

- **Album creates:** PostgreSQL's `INSERT ... ON CONFLICT (album_id) DO UPDATE` (upsert) means concurrent creates for the same album_id are serialized by the row lock, preventing duplicates or errors.
- **Photo uploads to the same album:** The CTE atomically increments the per-album sequence counter and inserts the photo row in a single statement, so concurrent uploads get unique, sequential `seq` values without application-level locking.
- **Concurrent deletes:** The delete handler uses `UPDATE ... SET status='deleted' WHERE status != 'deleted' RETURNING ...` so only one concurrent delete "wins" and gets the row back; the others see 0 rows and return 404.

### 13. A specific bug diagnosed using ChaosArena logs

In run 7 (score=20), S3_PHOTO_UPLOAD_ASYNC failed with a 500 error on `GET /albums/:id/photos/:id`. The ChaosArena event log showed: `VIOLATION: GET photo returned 500`. I traced it to a **timestamptz scan bug** in `LookupPhoto` where the `pgx` driver was returning `time.Time` values that my struct wasn't scanning correctly (the `created_at` and `updated_at` fields). The fix was to scan into intermediate `time.Time` variables and format them to RFC3339Nano strings before building the response struct. This was validated in run 8 which jumped back to 163.

### 14. Local testing before submitting

I wrote **Go integration tests** (`main_test.go`) using `httptest` with in-memory store/storage mocks. These covered the health endpoint, album CRUD, photo upload lifecycle, concurrent uploads, deletion during processing, and per-album sequence numbering. I also ran the server locally with `go run .` against a local Postgres instance to manually test the API with curl before deploying to AWS.

### 15. One thing I would change with another week

I would implement a **photo-completion webhook or push notification** to eliminate the ChaosArena poll delay that caps S12 at ~3.5s p95. Alternatively, I'd add a **background sweeper** that retries stuck `processing` photos with a retry queue. This would improve both reliability and S12 scores.

### 16. How I added value over what Claude could do

I drove all the **architectural decisions, debugging, and performance analysis** myself. Claude generated boilerplate code and helped implement specific optimizations I described, but I was the one who read the ChaosArena logs, identified that S12's bottleneck was the poll interval (not my code), decided to make small uploads async, chose the CTE approach for atomic sequence assignment, and diagnosed the timestamptz scan bug by correlating CloudWatch metrics with error patterns. Claude doesn't have access to AWS consoles, ChaosArena results, or the ability to reason about production system behavior under load, so I provided that judgment throughout.
