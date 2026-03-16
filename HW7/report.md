# HW7 Report (Parts II-III)


## Phase 1: Synchronous Baseline

### Normal Operations (5 users, 30s)
The system remains stable under light traffic, but throughput is inherently limited by synchronous 3-second payment processing.

![Phase 1 Normal Operation](screenshots/phase-1-normal-operation.png)

| Metric | Value (approx.) | Interpretation |
|---|---:|---|
| Throughput (RPS) | ~0.30 | Very low steady throughput due to blocking path |
| Failures/sec | ~0 | Stable at low load |
| p50 latency | ~3000 ms | Matches simulated payment delay |
| p95 latency | ~3050-3100 ms | Tail latency is close to p50 in low contention |

### Flash Sale (20 users, 60s)
**Question:** What happens to customers during flash load with synchronous processing?

**Answer:** Customers experience long wait times and degraded responsiveness. Even if failure rate is low, latency grows enough to hurt user experience.

![Phase 1 Flash Sale](screenshots/phase-1-flash-sale.png)

| Metric | Value (approx.) | Interpretation |
|---|---:|---|
| Throughput (RPS) | ~0.40 | Capacity remains bottlenecked by synchronous 3-second processing |
| Failures/sec | ~0 | Reliability appears okay, but latency is the failure mode |
| p50 latency | ~60,000ms | Median user experience degrades |
| p95 latency | ~60,000 ms | Severe tail latency under contention |

### Phase 1 Takeaway
Synchronous processing fails first on user experience (latency explosion), not necessarily immediate HTTP failure rate.

## Phase 2: Bottleneck Math

Given:
- Payment speed: 1 order / 3s
- Demand during flash analysis: 20 orders/s

**Q1. Max throughput?** `1/3 = 0.33 orders/s`  
**Q2. Orders lost per second at 20 orders/s demand?** `20 - 0.33 = 19.67 orders/s`  
**Q3. What can be changed?** Architecture, not payment speed: decouple acceptance and processing via async messaging.

| Quantity | Value |
|---|---:|
| Payment time | 3 s/order |
| Max sync throughput | 0.33 orders/s |
| Flash demand (Phase 2 prompt) | 20 orders/s |
| Capacity gap | 19.67 orders/s |

## Phase 3: Async Solution

Architecture implemented:
- `POST /orders/async` publishes order events to SNS topic `order-processing-events`
- SNS fan-out to SQS queue `order-processing-queue`
- ECS processor service polls SQS and processes in background
- API returns `202 Accepted` immediately

![Phase 3 Async Flash Sale](screenshots/phase-3-async-flash-sale.png)

| Metric | Value (approx.) | Interpretation |
|---|---:|---|
| Accepted rate | ~58 RPS | API acceptance now tracks offered load much better |
| API latency | Tens of ms | Customer-facing responsiveness is restored |
| Failures | Near zero | Acceptance path remains stable during flash load |

### Phase 3 Takeaway
Async architecture solves the immediate customer-latency problem by moving slow work off the request path.

## Phase 4: Queue Problem

Now the bottleneck moves from API latency to queue backlog growth.

![Queue Depth Snapshot](screenshots/ApproximateNumberOfMessagesVisible.png)
![Phase 4 Queue Depth (1h)](screenshots/phase3-sqs-depth-1h.png)
![Phase 4 Oldest Message Age (1h)](screenshots/phase3-sqs-oldest-age-1h.png)
![Phase 4 ECS Utilization (1h)](screenshots/phase3-ecs-utilization-1h.png)

**Q1. Why does queue depth grow?**
Arrival rate is much higher than single-worker processing rate.

**Q2. Growth rate and clear time (assignment assumptions)?**
- Acceptance rate: ~60/s
- Processing rate (1 worker): 0.33/s
- Growth: `60 - 0.33 = 59.67 messages/s`
- Backlog in 1h: `59.67 * 3600 = 214,812`
- Clear time with 1 worker: `214,812 / 0.33 = 10,740.6 minutes (~179 hours)`

| Quantity | Value |
|---|---:|
| Arrival rate | ~60/s |
| Service rate (1 worker) | 0.33/s |
| Net queue growth | 59.67/s |
| 1-hour backlog | 214,812 messages |
| Time to zero (1 worker) | 10,740.6 minutes |

### Phase 4 Takeaway
Async protects API UX, but without enough worker throughput, queue depth and message age become the operational risk.

## Phase 5: Scale Worker Goroutines

Processing-rate math (3s processing each):
- 5 workers -> `5/3 = 1.67/s`
- 20 workers -> `20/3 = 6.67/s`
- 100 workers -> `100/3 = 33.33/s`

### 5 Workers Evidence
![Phase 5 w5 Locust](screenshots/phase5-w5-locust.png)
![Phase 5 w5 SQS Depth](screenshots/phase5/phase5-w5-sqs-depth.png)
![Phase 5 w5 ECS Utilization](screenshots/phase5/phase5-w5-ecs-util.png)

### 20 Workers Evidence
![Phase 5 w20 Locust](screenshots/phase5-w20-locust.png)
![Phase 5 w20 SQS Depth](screenshots/phase5/phase5-w20-sqs-depth.png)
![Phase 5 w20 ECS Utilization](screenshots/phase5/phase5-w20-ecs-util.png)

### 100 Workers Evidence
![Phase 5 w100 Locust](screenshots/phase5-w100-locust.png)
![Phase 5 w100 SQS Depth](screenshots/phase5/phase5-w100-sqs-depth.png)
![Phase 5 w100 ECS Utilization](screenshots/phase5/phase5-w100-ecs-util.png)

### Quantified Results
| Worker goroutines | Requests | Failures | p50 (ms) | p95 (ms) | Peak visible queue | Peak in-flight | Time to queue zero | CPU max (%) | Memory max (%) |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 5 | 3392 | 0 | 39 | 53 | 3199 | 20 | 34 minutes | 0.99 | 1.56 |
| 20 | 3416 | 0 | 38 | 49 | 2684 | 69 | 12 minutes | 3.15 | 1.56 |
| 100 | 3412 | 0 | 37 | 53 | 18 | 306 | 2 minutes | 13.41 | 2.05 |

**Q1. Why does visible queue peak drop as worker count rises?**
Because net backlog growth (`arrival - processing`) shrinks as processing capacity increases. More messages are consumed quickly, so fewer accumulate in visible queue.

**Q2. Minimum workers to prevent buildup at 60/s?**
Theoretical threshold: `60 / (1/3) = 180 workers`. Best tested value was 100, which improved heavily but is still below no-buildup threshold.

## Part II Analysis Questions

**Q1. How many times more orders did async accept vs sync?**
Using observed flash throughput (`~58 RPS async` vs `~0.4 RPS sync`), async accepted about **145x** more.

**Q2. What causes queue buildup and how do you prevent it?**
Queue buildup occurs when intake exceeds service capacity; prevent via worker scaling, capacity planning, and intake control.

**Q3. When choose sync vs async in production?**
Use sync for fast bounded work needing immediate completion. Use async for slower, bursty, or reliability-decoupled workflows.

## Part III: Lambda Deployment and Test

### Deployment and Manual Test
- Lambda deployed: `order-processing-lambda` (`provided.al2`, 512MB, 30s timeout)
- Trigger: SNS topic `order-processing-events`
- Manual test: 10 orders via `/orders/async` (no Locust)

### CloudWatch Log Proof
Processed orders:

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

Cold start examples (`Init Duration` present):

```text
REPORT RequestId: 152c11b4-84bd-4ce6-b7bd-27b0c4f916ea Duration: 3004.41 ms Billed Duration: 3072 ms Memory Size: 512 MB Max Memory Used: 19 MB Init Duration: 67.13 ms
REPORT RequestId: 6de32b1c-1426-4ea5-9f27-2dd0cf10c227 Duration: 3003.74 ms Billed Duration: 3074 ms Memory Size: 512 MB Max Memory Used: 20 MB Init Duration: 70.16 ms
```

Warm start examples (`Init Duration` absent):

```text
REPORT RequestId: fdfd161b-67ce-4a73-90a7-26fb54f700c9 Duration: 3003.58 ms Billed Duration: 3004 ms Memory Size: 512 MB Max Memory Used: 20 MB
REPORT RequestId: 13c4a7f8-edb3-4bc5-8c4a-d86f9edbc447 Duration: 3001.66 ms Billed Duration: 3002 ms Memory Size: 512 MB Max Memory Used: 20 MB
```

### Quantified Lambda Results and Q&A
| Question | Answer | Quantified evidence |
|---|---|---|
| How often cold starts occur? | Cold starts appear when Lambda creates new execution environments; warm starts appear when environments are reused | In observed logs: 20 REPORT lines -> 10 cold, 10 warm |
| What is cold-start overhead? | Small for this workload | Avg init 68.90 ms vs avg duration 3002.87 ms (~2.3%) |
| Does overhead matter for 3-second processing? | Usually not a major bottleneck here | End-to-end time remains dominated by ~3s payment simulation |
| Is cost advantage compelling at 10,000 orders/month? | Yes, strongly | Requests and GB-seconds both within free tier -> $0 Lambda vs ~$17 always-on ECS baseline |
| Can you accept losing SQS guarantees? | Only if business can tolerate lower durability/retry control | SNS->Lambda has limited retries and no queue backlog guarantee like SQS |
| Scale consideration | Favorable for early-stage volume | Free-tier compute envelope is ~267K orders/month at 3s and 512MB |

### The Decision (One Paragraph)
For an early-stage startup at around 10,000 orders/month, Lambda is very attractive on cost and operations because it stays in free tier and removes queue/worker management overhead. However, for payment-critical order processing, switching fully away from SQS has a real reliability tradeoff: with SNS->Lambda only, you lose queue durability and fine-grained retry/backlog control. Based on these observations, the best decision is conditional: use Lambda for simpler, non-critical async workloads now, but keep the SNS+SQS+worker pattern for payment/order pipelines where losing messages is unacceptable.
