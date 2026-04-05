# HW9 — Distributed Databases using Replication

In-memory Key-Value store implementing **Leader-Follower** and **Leaderless** distributed databases with configurable replication quorums (N, R, W).

## Repository Layout

```
HW9/
├── src/                          Go service (single binary, mode-driven)
│   ├── main.go                   Entry point & config
│   ├── store.go                  Versioned in-memory KV store
│   ├── handlers.go               Public + internal HTTP handlers
│   ├── replication.go            Peer replication & fan-out reads
│   ├── main_test.go              Consistency / inconsistency tests
│   ├── Dockerfile
│   ├── go.mod / go.sum
├── terraform/                    AWS infrastructure (ECS Fargate + CloudWatch)
│   ├── main.tf                   Nodes, ALB, internal NLB (peer URLs), ECS cluster
│   ├── dashboard.tf              CloudWatch dashboard
│   ├── variables.tf / outputs.tf
│   ├── provider.tf
│   └── modules/                  network, ecr, logging
├── locust/                       Load testing
│   ├── locust_kv.py              Configurable load test with stale-read tracking
│   ├── docker-compose.yaml
│   └── .env
├── docker-compose.leader.yaml    Local leader-follower cluster (N=5)
├── docker-compose.leaderless.yaml Local leaderless cluster (N=5)
└── README.md
```

## API

| Endpoint | Method | Description |
|---|---|---|
| `/set` | POST | `{"key":"…","value":"…"}` → 201 with version |
| `/get/:key` | GET | 200 with value + version, or 404 |
| `/local_read/:key` | GET | Returns value from this node only (testing) |
| `/health` | GET | Node health + identity |
| `/internal/replicate` | POST | Peer replication (called between nodes) |
| `/internal/read/:key` | GET | Peer read (called between nodes for R>1) |

## How It Works

### Single Binary, Config-Driven

Every node runs the same Go binary. Behavior is controlled by environment variables:

| Variable | Values | Purpose |
|---|---|---|
| `MODE` | `leader`, `follower`, `leaderless` | Node role |
| `NODE_ID` | any string | Unique node identifier |
| `PEERS` | comma-separated URLs | All other nodes in the cluster |
| `W` | integer | Write quorum |
| `R` | integer | Read quorum |
| `PORT` | integer | Listen port (default 8080) |

### Leader-Follower (N=5)

One leader + four followers. All writes go to the leader.

**Write flow (`/set`):**
1. Leader stores the value locally and increments the version.
2. Leader replicates to followers **sequentially**, sleeping **200ms** after each message.
3. Each follower sleeps **100ms** before storing (simulating disk delay).
4. Leader responds to the client based on W:
   - **W=5**: blocks until all 4 followers ack.
   - **W=3**: blocks until 2 followers ack (quorum), replicates to remaining in background.
   - **W=1**: responds immediately, replicates entirely in background.

**Read flow (`/get`):**
- **R=1**: returns the local value from whichever node receives the request.
- **R=3 / R=5**: fans out reads to R−1 peers in parallel (each peer sleeps **50ms** before responding), includes local value, and returns the entry with the highest version.

Followers reject direct `/set` requests with 400.

### Leaderless (N=5, W=N, R=1)

All nodes are equal. Any node that receives a write becomes the **Write Coordinator**.

**Write flow:**
1. Coordinator stores locally, increments version.
2. Coordinator replicates to all 4 peers sequentially with the same delays.
3. Coordinator responds 201 only after **all** peers ack (W=N).

**Read flow:**
- R=1: returns the local value. During a concurrent write's replication window, a non-coordinator node may return stale data.

### Artificial Delays (per assignment spec)

| Event | Delay |
|---|---|
| Leader/coordinator sleeps after each peer replicate message | 200 ms |
| Follower/peer sleeps on receiving a replicate | 100 ms |
| Follower/peer sleeps on receiving an internal read | 50 ms |

## Running Locally

### Leader-Follower

```bash
# Default W=5, R=1
docker compose -f docker-compose.leader.yaml up --build

# Override quorum:
W=3 R=3 docker compose -f docker-compose.leader.yaml up --build
W=1 R=5 docker compose -f docker-compose.leader.yaml up --build
```

Ports: leader=8080, follower1=8081, follower2=8082, follower3=8083, follower4=8084.

### Leaderless

```bash
docker compose -f docker-compose.leaderless.yaml up --build
```

Ports: node1=8080 through node5=8084.

### Quick Smoke Test

```bash
# Write
curl -X POST http://localhost:8080/set -H 'Content-Type: application/json' \
  -d '{"key":"hello","value":"world"}'

# Read from leader
curl http://localhost:8080/get/hello

# Local read from follower (may be stale with W=1)
curl http://localhost:8081/local_read/hello
```

## Running Tests

```bash
cd src && go test -v -timeout 120s ./...
```

Tests cover:
- W=5/R=1: leader and follower read consistency after write
- W=1: `local_read` inconsistency window on followers
- W=1 high-load: repeated stale local_reads under concurrent writes
- Leaderless: inconsistency window during write coordinator replication
- Leaderless: all nodes consistent after coordinator ack
- W=3/R=3: quorum read returns the latest version
- W=1/R=5: fan-out read returns the latest version

## Load Testing with Locust

```bash
cd locust

# 50/50 read-write mix (default)
docker compose up

# 1% writes, 99% reads
WRITE_WEIGHT=1 READ_WEIGHT=99 docker compose up

# 10/90
WRITE_WEIGHT=10 READ_WEIGHT=90 docker compose up

# 90/10
WRITE_WEIGHT=90 READ_WEIGHT=10 docker compose up
```

Open http://localhost:8089 to control the test.

Configure target hosts via environment variables in `.env` or inline:
- `LEADER_URL` — leader endpoint for writes
- `FOLLOWER_URLS` — comma-separated follower endpoints
- `MODE` — `leader-follower` or `leaderless`
- `NUM_KEYS` — key pool size (smaller = more same-key collisions)

The load tester:
- Uses a **hot-key** pattern: each user sticks to one key for 3-8 ops before switching, clustering reads and writes on the same key.
- Tracks the latest known version per key; flags reads returning an older version as **stale**.
- Reports stale-read totals at the end of the run.

### Report metrics (CSV + JSON)

Set **`METRICS_CSV`** (optional) to a base path for per-request logs, e.g. `METRICS_CSV=results/metrics.csv` in `locust/.env` or Docker env. Each Locust process writes:

- **`results/metrics_<worker_tag>.csv`** — one row per request with:
  - `ts_unix`, `op` (`read` / `write`), `key`, `latency_ms`, `success`, `stale` (reads only), **`gap_ms_read_after_write`** (ms since last successful write on that key when the read started), **`gap_ms_write_after_read`** (ms since last successful read on that key when the write started), `target_host`.
- **`results/metrics_summary_<worker_tag>.json`** — `stale_reads` for that process plus run config.

With **master + workers**, combine CSVs for histograms and **sum** `stale_reads` from all `*_summary_*.json` files. Use the CSV columns to plot read vs write latency distributions and the gap columns for “time between read and write on the same key” as required by the assignment.

## Deploying to AWS

```bash
cd terraform
terraform init
terraform apply -var="deployment_mode=leader-follower" -var="w=5" -var="r=1"
```

Switch configurations:
```bash
terraform apply -var="deployment_mode=leader-follower" -var="w=1" -var="r=5"
terraform apply -var="deployment_mode=leader-follower" -var="w=3" -var="r=3"
terraform apply -var="deployment_mode=leaderless"      -var="w=5" -var="r=1"
```

Terraform provisions:
- ECR repository + Docker image build/push
- ECS Fargate cluster with 5 node services
- Internal **Network Load Balancer** with one TCP listener port per node (9001–9005) so `PEERS` uses stable URLs without **Cloud Map** (Vocareum / Learner Lab blocks `servicediscovery:CreatePrivateDnsNamespace`)
- ALB with path-based routing (`/set` → leader TG in leader-follower mode)
- CloudWatch dashboard with request counts, latency percentiles, HTTP status codes, and ECS CPU/memory

The dashboard URL is printed as a Terraform output.

## CloudWatch Dashboard Widgets

| Widget | Metric Source |
|---|---|
| Request Count | ALB `RequestCount` |
| Target Response Time | ALB `TargetResponseTime` (avg) |
| HTTP Status Codes | ALB `HTTPCode_Target_2XX/4XX/5XX` |
| Latency Percentiles | ALB `TargetResponseTime` (p50/p95/p99) |
| CPU Utilization | ECS per-service `CPUUtilization` |
| Memory Utilization | ECS per-service `MemoryUtilization` |
| Read Endpoint Response Time | All-nodes target group response time |
| Read Endpoint Request Volume | All-nodes target group request count |
