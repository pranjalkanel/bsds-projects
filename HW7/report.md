# HW7 Report (Parts II-III)


## Phase 1: Synchronous Baseline

### Normal operations (5 users, 30s)
Observation: the service remains stable with no failures, but throughput is bounded by the payment bottleneck and response latency is around the simulated payment delay.

![Phase 1 Normal Operation](screenshots/phase-1-normal-operation.png)

Evidence from screenshot:
- Throughput is low and steady around ~0.3 RPS.
- p50/p95 latency stays around the 3-second payment delay.
- Failures are effectively zero in this low-load run.

Interpretation:
- At low concurrency, synchronous behavior is predictable: low throughput with stable latency near the payment duration.
- Even before flash load, capacity is clearly limited by blocking payment work.

### Flash sale (20 users, 60s)
Observation: with synchronous payment, user-facing latency grows sharply (p95 rises to about 12s in this run), and customers wait much longer before getting a response.

Answer to question ("What happens to your customers?"):
Customers experience long wait times and degraded checkout experience during peak traffic; even if requests do not all fail immediately, responsiveness is poor enough to hurt conversions and trust.

![Phase 1 Flash Sale](screenshots/phase-1-flash-sale.png)

Evidence from screenshot:
- Concurrent users are at flash level (20).
- Throughput remains capped around ~2 RPS instead of scaling to demand.
- p95 latency climbs to ~12 seconds.
- Failures stay low, but customer wait time is severe.

Interpretation:
- Under flash demand, synchronous checkout becomes a waiting system: latency explodes while throughput remains capped.
- User experience fails before hard HTTP failure rates do.

## Phase 2: Bottleneck Math

Given:
- Payment processor speed = 1 order per 3 seconds
- Flash demand = 20 orders/second

Answers:
- Maximum throughput with this processor = **1/3 = 0.33 orders/second**
- Orders lost per second under 20 orders/second demand = **20 - 0.33 = 19.67 orders/second**

The harsh reality answer:
We cannot make payment itself faster, so we must change the architecture. The correct lever is to decouple API acceptance from payment execution using asynchronous messaging (SNS + SQS + background workers).

## Phase 3: Async Solution

Implemented architecture:
- `POST /orders/async` publishes order events to SNS topic `order-processing-events`
- SNS fan-out to SQS queue `order-processing-queue`
- ECS processor service polls SQS and processes payments in the background
- API returns `202 Accepted` immediately

Flash-sale async result:
- Acceptance rate is effectively near the offered load in this run (~55-60 RPS)
- API latency is low (tens of milliseconds)
- Failures remain near zero

![Phase 3 Async Flash Sale](screenshots/phase-3-async-flash-sale.png)

## Phase 4: Queue Problem

CloudWatch shows that queue depth grows rapidly during flash traffic, which shifts the bottleneck from request/response latency to backlog accumulation.

### Required analysis values
Using assignment assumptions:
- Order acceptance rate: **~60 orders/second**
- Single worker processing rate: **1/3 = 0.33 orders/second**
- Queue growth rate: **60 - 0.33 = 59.67 messages/second**
- Backlog created in 1 hour: **59.67 × 3600 = 214,812 messages**
- Time to clear backlog with one worker: **214,812 / 0.33 = 644,436 seconds = 10,740.6 minutes (~179 hours, ~7.5 days)**

### CloudWatch evidence (last 1 hour)
- Additional queue-depth snapshot from console:

![Queue Depth Snapshot](screenshots/ApproximateNumberOfMessagesVisible.png)

- Queue depth / in-flight behavior:

![Phase 4 Queue Depth (1h)](screenshots/phase3-sqs-depth-1h.png)

- Oldest message age trend:

![Phase 4 Oldest Message Age (1h)](screenshots/phase3-sqs-oldest-age-1h.png)

- ECS resource utilization (API + processor):

![Phase 4 ECS Utilization (1h)](screenshots/phase3-ecs-utilization-1h.png)

### Phase 4 takeaway
Async architecture protects customer-facing API latency, but without enough worker throughput, queue depth and message age climb quickly. This is now an operations/scaling problem rather than an immediate API availability problem.

## Phase 5: Scale Worker Goroutines (Within One ECS Task)

Test method used for all three runs:
- Worker concurrency changed via Terraform variable `worker_payment_workers`
- Same load each run: async-only Locust, 20 users, spawn rate 10/s, runtime 1 minute
- Next run started only after queue returned to zero
- CloudWatch screenshots captured per run with bounded time window (<= 1 hour)

Processing-rate math for each configured goroutine level (3s/payment):
- 5 goroutines -> `5 / 3 = 1.67 orders/second`
- 20 goroutines -> `20 / 3 = 6.67 orders/second`
- 100 goroutines -> `100 / 3 = 33.33 orders/second`

Key observations:
- Increasing worker concurrency reduces visible queue backlog and drain time substantially.
- With 100 workers, visible queue buildup is minimal and drains quickly.
- API-side latency/acceptance remains consistently strong across runs (async endpoint returns quickly).

Why peak queue depth decreases as concurrency increases:
- Queue behavior follows: `growth rate = arrival rate - processing rate`.
- Arrival rate stayed roughly constant across runs (~57 requests/second accepted by `/orders/async` during the 1-minute load), while processing rate increased with workers:
  - 5 workers -> `5 / 3 = 1.67` orders/s
  - 20 workers -> `20 / 3 = 6.67` orders/s
  - 100 workers -> `100 / 3 = 33.33` orders/s
- As processing rate rises, net backlog growth shrinks, so fewer messages accumulate in `ApproximateNumberOfMessagesVisible`.
- At high worker counts, more messages are consumed quickly and may appear as short-lived `NotVisible` (in-flight), further lowering the visible peak even when total accepted volume is similar.

### Phase 5 screenshots

#### 5 workers
![Phase 5 w5 SQS Depth](screenshots/phase5/phase5-w5-sqs-depth.png)
![Phase 5 w5 ECS Utilization](screenshots/phase5/phase5-w5-ecs-util.png)
Locust report: [phase5-w5-locust.html](locust/results/phase5-w5-locust.html)
Evidence notes:
- Locust requests: 3392, failures: 0, p50/p95: 39/53 ms.
- Peak visible queue: 3199, peak in-flight: 20.
- Queue returned to zero in about 34 minutes.
- Processor utilization peaked at ~0.99% CPU, ~1.56% memory.

#### 20 workers
![Phase 5 w20 SQS Depth](screenshots/phase5/phase5-w20-sqs-depth.png)
![Phase 5 w20 ECS Utilization](screenshots/phase5/phase5-w20-ecs-util.png)
Locust report: [phase5-w20-locust.html](locust/results/phase5-w20-locust.html)
Evidence notes:
- Locust requests: 3416, failures: 0, p50/p95: 38/49 ms.
- Peak visible queue: 2684, peak in-flight: 69.
- Queue returned to zero in about 12 minutes.
- Processor utilization peaked at ~3.15% CPU, ~1.56% memory.

#### 100 workers
![Phase 5 w100 SQS Depth](screenshots/phase5/phase5-w100-sqs-depth.png)
![Phase 5 w100 ECS Utilization](screenshots/phase5/phase5-w100-ecs-util.png)
Locust report: [phase5-w100-locust.html](locust/results/phase5-w100-locust.html)
Evidence notes:
- Locust requests: 3412, failures: 0, p50/p95: 37/53 ms.
- Peak visible queue: 18, peak in-flight: 306.
- Queue returned to zero in about 2 minutes.
- Processor utilization peaked at ~13.41% CPU, ~2.05% memory.

### Find-the-balance answer
For this tested load profile, moving from 5 -> 20 -> 100 shows clear backlog reduction.  
However, to prevent buildup at 60 orders/second in steady state, the theoretical minimum is:

\[
60 \div (1/3) = 180 \text{ workers}
\]

So among tested values, **100 performs best but is still below the theoretical no-buildup threshold**.

## Part II Analysis Questions (Explicit Answers)

How many times more orders did async accept vs sync?
- Using measured flash-sale throughput (`~57 RPS async` vs `~2 RPS sync`), async accepted about **28.5x** more orders during peak load.

What causes queue buildup and how do you prevent it?
- Buildup happens when arrival rate exceeds processing rate (`lambda = arrival - service` positive).
- Prevent it by increasing worker throughput (more workers/tasks), smoothing traffic, and applying backpressure/rate limiting to keep intake near service capacity.

When choose sync vs async in production?
- Choose sync for low-latency operations that must complete before responding and have bounded execution time.
- Choose async for slow/variable background work, high burst tolerance, and when durability/retry decoupling is more important than immediate completion.

## Part III: Lambda Deployment and Test

### 1) Deployed Lambda function from SNS
- Lambda function: `order-processing-lambda` (runtime `provided.al2`, memory `512MB`, timeout `30s`)
- SNS topic: `order-processing-events`
- SNS subscription to Lambda is active and receiving events from `/orders/async` publishes.

### 2) Manual test (no Locust)
To follow the assignment warning, testing was done only with manual API calls (no load test on Lambda):
- Sent 8 orders to `POST /orders/async` (`customer_id=7001..7008`)
- Sent 2 additional orders (`customer_id=7101,7102`) for warm-run observation
- All 10 requests returned `202 accepted`
- CloudWatch log lines confirm processing for all test customer IDs (`lambda: processed order ... customer_id=...`)

### 3) Cold start observations (CloudWatch logs)
Last 1 hour (`/aws/lambda/order-processing-lambda`):
- REPORT lines: 20
- Cold starts (`Init Duration` present): 10
- Warm starts (no `Init Duration`): 10
- Average execution duration: 3002.87 ms
- Average billed duration: 3037.85 ms
- Average init duration (cold only): 68.90 ms
- Init duration range: 57.39-78.16 ms

Cold-start overhead on this workload is about `68.90 / 3002.87 = 2.3%`, which is small relative to the simulated 3-second payment processing.

### 4) Lambda log excerpts (actual CloudWatch lines)
Processed orders from manual test:

```text
2026/03/15 13:38:21 lambda: processed order order_id= customer_id=7001
2026/03/15 13:38:21 lambda: processed order order_id= customer_id=7002
2026/03/15 13:38:22 lambda: processed order order_id= customer_id=7003
2026/03/15 13:38:22 lambda: processed order order_id= customer_id=7004
2026/03/15 13:38:22 lambda: processed order order_id= customer_id=7005
2026/03/15 13:38:23 lambda: processed order order_id= customer_id=7006
2026/03/15 13:38:23 lambda: processed order order_id= customer_id=7007
2026/03/15 13:38:24 lambda: processed order order_id= customer_id=7008
```

Cold-start REPORT examples (`Init Duration` present):

```text
REPORT RequestId: 152c11b4-84bd-4ce6-b7bd-27b0c4f916ea Duration: 3004.41 ms Billed Duration: 3072 ms Memory Size: 512 MB Max Memory Used: 19 MB Init Duration: 67.13 ms
REPORT RequestId: 6de32b1c-1426-4ea5-9f27-2dd0cf10c227 Duration: 3003.74 ms Billed Duration: 3074 ms Memory Size: 512 MB Max Memory Used: 20 MB Init Duration: 70.16 ms
```

Warm-start REPORT examples (`Init Duration` absent):

```text
REPORT RequestId: fdfd161b-67ce-4a73-90a7-26fb54f700c9 Duration: 3003.58 ms Billed Duration: 3004 ms Memory Size: 512 MB Max Memory Used: 20 MB
REPORT RequestId: 13c4a7f8-edb3-4bc5-8c4a-d86f9edbc447 Duration: 3001.66 ms Billed Duration: 3002 ms Memory Size: 512 MB Max Memory Used: 20 MB
```

### 5) Cost calculation and switch recommendation
For expected startup traffic of **10,000 orders/month** at **3s/order** and **512MB**:
- Requests: 10,000 (within 1M free tier) -> **$0**
- Compute: `10,000 x 3 x 0.5 = 15,000 GB-seconds` (within 400K free tier) -> **$0**
- Estimated Lambda monthly cost: **$0**

Break-even and scale notes:
- Free-tier compute ceiling for this workload: `400,000 / (3 x 0.5) = ~266,667` orders/month (about **267K**).
- Instruction reference estimate: Lambda reaches ECS-equivalent monthly cost near **~1.7M requests/month**.

The Decision (explicit answers):
1. Cold starts in this test occurred for burst-created execution environments; observed mix in last hour was 10 cold and 10 warm invocations.
2. Cost advantage is compelling at startup volume: 10,000 orders/month is fully in free tier (`$0`) vs always-on ECS worker cost.
3. Losing SQS guarantees is acceptable only if at-most-once behavior and limited retry control are acceptable for the business workflow.
4. Lambda remains highly cost-effective through early growth, with free-tier coverage up to about 267K orders/month for this workload profile.

Recommendation:
Switching to Lambda is compelling for low-to-moderate startup volume because it removes always-on ECS worker cost/operations and remains in free tier for typical early-stage traffic. The main trade-off is delivery guarantees: removing SQS means less control over retry/backlog durability than the queue-based design used in Part II.

## Evidence and Completeness Checklist

- Terraform infrastructure (VPC, ALB, ECS, SNS, SQS, Lambda): `terraform/*.tf`
- Go application endpoints and processors:
  - API sync/async handlers: `src/main.go`
  - SQS poller/worker: `src/worker_sqs.go`
  - Lambda processor: `src/lambda/main.go`
- Load testing assets/results:
  - Locust scripts: `locust/locust_orders.py`
  - Phase 5 HTML reports: `locust/results/phase5-w5-locust.html`, `locust/results/phase5-w20-locust.html`, `locust/results/phase5-w100-locust.html`
- Monitoring evidence:
  - Phase 1/3/4/5 screenshots under `screenshots/`
  - Part III cold/warm proof via CloudWatch log excerpts in this report
