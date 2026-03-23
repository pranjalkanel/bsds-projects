# HW8 Report (DynamoDB Focus, Step III-Ready)

## STEP I: MySQL Integration for Relational Data (Parity Review Only)

This workspace does not implement Step I MySQL (collaborator-owned), but Step II implementation keeps strict parity with Step I expectations so comparison remains valid.

### Step I expectations preserved for parity

- Same cart API surface:
  - `POST /shopping-carts`
  - `GET /shopping-carts/{id}`
  - `POST /shopping-carts/{id}/items`
- Error semantics kept comparison-friendly:
  - invalid input -> `400`
  - cart not found -> `404`
  - internal failure -> `500`
- Required identical load-test shape preserved:
  - 150 total operations = 50 create + 50 add + 50 get

## STEP II: DynamoDB Integration instead of NoSQL

### Part 1: DynamoDB Table Design Challenge

#### Access patterns supported

1. Retrieve cart by cart ID quickly.
2. Add/update cart items efficiently.
3. Create a new cart with customer information.
4. Keep behavior comparable to Step I tests.

#### Design constraints addressed

- Even distribution: random numeric `cart_id` keys.
- Cost efficiency: on-demand billing (`PAY_PER_REQUEST`).
- Scalability: one-item-per-cart model scales for key-based access.
- Consistency: eventual read model tested explicitly.

#### Design decisions (required prompts)

1. **Partition key strategy**
- Chosen key: `cart_id` (Number)
- Reason: all required operations are cart-by-ID point operations.

2. **Sort key need**
- No sort key.
- Reason: no range/list query is required by current API contract.

3. **Table structure**
- Single table, one item per cart.

4. **Attribute design (items)**
- Embedded map: `items[product_id] = quantity`
- Benefit: one `GetItem` returns full cart; one `UpdateItem` updates item quantity.

5. **Index strategy**
- No GSI/LSI for current scope.
- Reason: no alternate-key query endpoint is required.

#### Learning journey (Part 1)

- Initial design already matched access patterns, so no schema pivot was required.
- Validation used 150-op test + consistency and concurrency scenario tests.

### Part 2: API Implementation

#### Endpoint implementation and DynamoDB operations

- `POST /shopping-carts`
  - `PutItem` with `ConditionExpression: attribute_not_exists(cart_id)`
  - Prevents overwrite on rare ID collision.

- `GET /shopping-carts/{id}`
  - `GetItem` with `ConsistentRead=false`
  - Intentionally eventual-consistent for investigation.

- `POST /shopping-carts/{id}/items`
  - `UpdateItem` with `ConditionExpression: attribute_exists(cart_id)`
  - Returns `404` for missing cart.

#### Investigation questions

1. **How does DynamoDB attribute format affect app structures?**
- API JSON is converted to DynamoDB typed attributes (`N`, `S`, `M`) in persistence.
- Response decoder converts `items` map back to API item list shape.

2. **What operations are appropriate for each endpoint?**
- Create: `PutItem`
- Retrieve: `GetItem`
- Add/update item: `UpdateItem`
- `Query` is not required for these endpoints.

3. **How is eventual consistency handled?**
- Current read path uses eventual consistency.
- Behavior validated with immediate read-after-write scenarios.

### Part 3: Eventual Consistency Investigation

Source: expected-scenarios results artifact

#### Test scenarios and findings

| Scenario | Key Result | p95 latency |
|---|---|---:|
| Create cart -> immediate get (100 trials) | 0 read misses (0.00%) | 56.746 ms |
| Add item -> immediate get (100 trials) | 0 mismatches (0.00%) | 56.602 ms |
| 200 rapid updates to same cart (100 workers) | Observed 200/200 items, no dropped updates | 1049.064 ms |
| 100 concurrent shopping sessions | 100% success | 982.418 ms |

#### Interpretation (explicit)

- In this run, no correctness misses were observed in immediate read-after-write checks.
- Under contention/high concurrency, latency tails rose significantly.
- The highest parallel-update latencies came from a worst-case contention pattern (many clients updating the same cart), so this should be interpreted as hot-key/write-contention behavior rather than immediate evidence that the current schema is incorrect.
- End-to-end scenario latency includes client thread scheduling, HTTP connection overhead, ALB/ECS/app processing, and DynamoDB time; therefore it is expected to be higher than raw DynamoDB request latency metrics.
- For assignment scope, current schema remains valid; a schema change is only justified if the target workload is dominated by sustained high-concurrency writes to the same cart, where item-level records (instead of a single cart item) would reduce write contention.
- Application guidance: use retry/jitter backoff and idempotent update patterns; consider selective strong reads for UX-critical confirmation paths.

### Part 4: Required Identical Testing (Critical 150-op test)

Source: required DynamoDB 150-operation results artifact

#### Required protocol verification

- Total operations: **150**
- Breakdown: **50 create + 50 add + 50 get**
- Success: **150/150 (100%)**
- Timestamp window:
  - start: `2026-03-23T01:10:43.704416Z`
  - end: `2026-03-23T01:10:49.696302Z`
  - elapsed: ~5.992s (within required 5-minute limit)

#### Performance metrics (from required file)

| Metric | DynamoDB |
|---|---:|
| Avg Response Time (ms) | 40.599 |
| P50 Response Time (ms) | 39.582 |
| P95 Response Time (ms) | 51.678 |
| P99 Response Time (ms) | 59.855 |
| Success Rate (%) | 100.00 |
| Total Operations | 150 |

#### Operation-specific breakdown

| Operation | DynamoDB Avg (ms) |
|---|---:|
| CREATE_CART | 42.575 |
| ADD_ITEMS | 41.236 |
| GET_CART | 37.985 |

#### Response time collection method

- Response time is captured in Python using `time.perf_counter()` around each HTTP request.
- JSON records are written directly by the scripts (not manual logs).

### Part 5: Learning Notes

#### What surprised me?

- Eventual read mode produced no correctness misses in this sample run.

#### Design evolution

- Partition key remained `cart_id`; no schema/key change was needed.
- High-concurrency tests exposed latency-tail behavior even with stable correctness.

### Part 6: CloudWatch Monitoring

Monitoring window used for this report:
- `2026-03-23T01:10:00Z` to `2026-03-23T01:13:00Z`

#### DynamoDB metrics

| Metric | Evidence |
|---|---|
| ConsumedReadCapacityUnits | datapoints=3, sum=175.5, max=0.5 |
| ConsumedWriteCapacityUnits | datapoints=3, sum=901.0, max=2.0 |
| ThrottledRequests | datapoints=0 |
| SystemErrors | datapoints=0 |
| UserErrors | datapoints=0 |
| ConditionalCheckFailedRequests | datapoints=0 |

#### DynamoDB request latency metrics

| Operation | datapoints | avg(mean) ms | p95(mean) ms | max ms |
|---|---:|---:|---:|---:|
| PutItem | 2 | 6.3739 | 14.3029 | 36.2344 |
| GetItem | 2 | 5.3978 | 12.5386 | 50.4680 |
| UpdateItem | 2 | 7.5953 | 15.4411 | 29.4462 |

#### ECS utilization context

| Metric | Evidence |
|---|---|
| CPUUtilization | datapoints=3, avg=1.0749%, max=9.4145% |
| MemoryUtilization | datapoints=3, avg=3.1901%, max=4.2969% |

#### Partition distribution pattern analysis

CloudWatch does not provide per-partition heat maps at this level, so analysis combined multiple evidence sources:

1. **Operational signal**
- No throttling events and no system/user errors in the monitored window.

2. **Live key-spread sample from table scan**
- Scanned `cart_id` keys: 703 items, 703 unique (no collisions).
- Sampled range: 6,149,325 to 2,131,100,719.
- Bucket proxy checks:
  - mod 8: min 68, max 102, avg 87.875
  - mod 16: min 28, max 60, avg 43.938
  - mod 32: min 13, max 35, avg 21.969
- Interpretation: no dominating bucket in proxy checks; key diversity appears healthy for assignment-scale load.

3. **Behavioral signal under load**
- High-concurrency tests maintained correctness while showing expected tail-latency increase under contention.

#### CloudWatch screenshot evidence (embedded)

ECS CPU and Memory:

![ECS CPU and Memory](screenshots/cloudwatch_ecs_cpu_memory.png)

DynamoDB SuccessfulRequestLatency:

![DynamoDB Latency](screenshots/cloudwatch_ddb_latency.png)

DynamoDB Consumed Capacity:

![DynamoDB Capacity](screenshots/cloudwatch_ddb_capacity.png)

DynamoDB Throttles and Errors:

![DynamoDB Errors](screenshots/cloudwatch_ddb_errors.png)

Consolidated numeric extraction artifact is included in the screenshots evidence bundle.

### Step II Deliverables Status

- Working DynamoDB implementation: **Complete**
- Performance testing results: **Complete (DynamoDB side)**
- Implementation notes (design + consistency + trade-offs): **Complete**

## STEP III: Database Comparison & Analysis (Current Workspace Status)

### Part 0: Pre-Analysis Data Verification (Required)

Requirement: both MySQL and DynamoDB results artifacts must be verified and merged into a single combined results artifact.

Current status:
- DynamoDB results artifact: present and verified exact 150 ops.
- MySQL results artifact: missing in this workspace.
- Combined results artifact: blocked until MySQL results are available.

Prepared merger utility script: available.

### Part 1: Performance Comparison Table

(Values requiring MySQL are intentionally marked blocked.)

| Metric | MySQL | DynamoDB | Winner | Margin |
|---|---:|---:|---|---:|
| Avg Response Time (ms) | BLOCKED | 40.599 | BLOCKED | BLOCKED |
| P50 Response Time (ms) | BLOCKED | 39.582 | BLOCKED | BLOCKED |
| P95 Response Time (ms) | BLOCKED | 51.678 | BLOCKED | BLOCKED |
| P99 Response Time (ms) | BLOCKED | 59.855 | BLOCKED | BLOCKED |
| Success Rate (%) | BLOCKED | 100.00 | BLOCKED | BLOCKED |
| Total Operations | BLOCKED | 150 | BLOCKED | BLOCKED |

#### Operation-specific breakdown

| Operation | MySQL Avg (ms) | DynamoDB Avg (ms) | Faster By |
|---|---:|---:|---:|
| CREATE_CART | BLOCKED | 42.575 | BLOCKED |
| ADD_ITEMS | BLOCKED | 41.236 | BLOCKED |
| GET_CART | BLOCKED | 37.985 | BLOCKED |

#### Consistency model impact assessment

- DynamoDB observed behavior in this run:
  - 0/100 create->get misses
  - 0/100 add->get mismatches
  - higher p95 latency under heavy concurrent contention
- Full ACID vs eventual comparison is blocked until MySQL data is present.

### Part 2: Resource Efficiency Analysis

#### DynamoDB-side observations

- No app-side connection pool management required.
- No throttling/system/user errors in tested window.
- Capacity and latency remained stable at assignment-scale load.

#### MySQL vs DynamoDB efficiency comparison status

- Blocked by missing MySQL metrics in this workspace.

### Part 3: Real-World Scenario Recommendations (provisional until MySQL data arrives)

- **Scenario A (Startup MVP)**: DynamoDB (provisional)
- **Scenario B (Growing business)**: depends on query complexity; final winner blocked
- **Scenario C (High-traffic events)**: DynamoDB (provisional)
- **Scenario D (Global platform)**: likely polyglot strategy

### Part 4: Evidence-Based Architecture Recommendations

1. **Shopping cart winner (provisional, from current workspace evidence):** DynamoDB
- Rationale: strong 150-op performance, simple key-based model, stable correctness in scenario tests.

2. **Supporting evidence**
- Avg response time: 40.599 ms
- p95 response time: 51.678 ms
- Same-cart concurrent update observation: 200 requested, 200 observed

3. **When to choose MySQL instead**
- Strong relational constraints, multi-entity ACID transactions, join-heavy access patterns.

4. **Polyglot strategy example**
- Shopping carts: DynamoDB
- User sessions: DynamoDB
- Product catalog: MySQL or mixed
- Order history: MySQL

### Part 5: Learning Reflection

- Hands-on testing showed that correctness and latency behavior can diverge under contention.
- Partition-key quality matters; random cart IDs plus load tests gave healthier distribution evidence.
- Final SQL-vs-NoSQL conclusions should be filled only after MySQL evidence is merged.

### Step III Deliverables Status

- Completed analysis sections: **Partially complete (MySQL-dependent cells blocked)**
- Comparison report narrative: **Prepared with explicit blockers**
- Supporting combined results artifact: **Blocked (awaiting MySQL results artifact)**

## Deployment and Access Control Evidence

### Deployment (post-destroy redeploy)

- ALB DNS: `CS6650L2-hw8-cart-service-alb-1935446617.us-east-1.elb.amazonaws.com`
- DynamoDB table: `hw8-shopping-carts`
- ECS cluster: `CS6650L2-hw8-cart-service-cluster`
- ECS service: `CS6650L2-hw8-cart-service`
- Health check: `GET /health` -> `200`

### Access control

Terraform supports:
- preferred least-privilege dedicated ECS task role with only required DynamoDB actions, or
- lab fallback to existing `LabRole`.

Current deployment uses lab fallback role due IAM restrictions in this account.

## Finalization Command (once MySQL results are added)

```bash
python3 <merge_script_path> \
  --mysql <mysql_results_path> \
  --dynamodb <dynamodb_results_path> \
  --output <combined_results_path> \
  --summary-output <combined_summary_path>
```
