# HW6: Product Search Service — Report

## Part 2: Identifying Performance Bottlenecks


**Infrastructure:** Single ECS Fargate task — 256 CPU units (0.25 vCPU), 512 MB memory. Go service with 100,000 products in memory; each search checks exactly 100 products then stops.

---

## Load Testing Results

### Test 1 — Baseline (5 users, 2 minutes)

| Metric | Result |
|--------|--------|
| **Max CPU utilization** | ~25% |
| **Requests per second** | ~130–135 (sustained) |
| **Failures** | 0 |
| **50th percentile response time** | ~35 ms |
| **95th percentile response time** | ~45–50 ms |

**Locust — RPS, response times, and user count for 5-user baseline.**

![Baseline Locust — 5 users](./screenshots/part-2-baseline-locust.png)

**ECS task health and CPU utilization (baseline).**

![Baseline task health / CPU](./screenshots/part-2-baseline-task-health.png)

---

### Test 2 — 20 users (3 minutes)

| Metric | Result |
|--------|--------|
| **Max CPU utilization** | ~66% |
| **Requests per second** | ~400–450 (sustained) |
| **Failures** | 0 |
| **50th percentile response time** | ~45–55 ms |
| **95th percentile response time** | ~60–90 ms |

**Locust — Transition from 5 to 20 users; RPS and response times.**

![Load testing — 5 then 20 users](./screenshots/part-2-load-testing-locust.png)

**ECS task health and CPU utilization (20 users).**

![20 users — task health / CPU](./screenshots/par-2-20-users-task-health.png)

---

### Test 3 — 50 users (stress test)

| Metric | Result |
|--------|--------|
| **Max CPU utilization** | ~97% |
| **Requests per second** | ~700–800 (sustained) |
| **Failures** | 0 |
| **50th percentile response time** | ~50–60 ms |
| **95th percentile response time** | ~100–120 ms (spikes to ~170 ms) |

**Locust — 50-user stress test; RPS and response times.**

![50 users — Locust](./screenshots/part-2-50-users-load-testing-locust.png)

**ECS task health and CPU utilization (50 users, near 100% CPU).**

![50 users — task health / CPU](./screenshots/par-2-50-users-task-health.png)

---

## What Happened When Load Increased

- **CPU utilization** increased with load: from ~25% (5 users) to ~66% (20 users) to ~97% (50 users). The single 0.25 vCPU task became the limiting factor.
- **Throughput** increased with more users (RPS went from ~130 → ~400 → ~700), but the container was at or near CPU saturation at 50 users.
- **Response times** degraded as CPU was stressed: 95th percentile rose from ~45–50 ms (5 users) to ~60–90 ms (20 users) to ~100–170 ms (50 users). The service stayed responsive but slower under heavy load.
- **Memory utilization** stayed steady across all tests. The 100,000 products are loaded at startup into an in-memory store; request volume does not change that footprint, so memory was not the bottleneck.

---

## Part 2 Questions Answered

### 1. Which resource hits the limit first?

**CPU.** CloudWatch showed CPU utilization climbing to 25% → 66% → 97% as user count increased, while memory utilization remained stable. The fixed per-request work (checking 100 products per search) is CPU-bound, so CPU is the first resource to hit its limit.

### 2. How much did response times degrade?

- **Baseline (5 users):** 50th % ~35 ms, 95th % ~45–50 ms.
- **20 users:** 50th % ~45–55 ms, 95th % ~60–90 ms (moderate degradation).
- **50 users:** 50th % ~50–60 ms, 95th % ~100–170 ms (clear degradation under near-100% CPU).

So 95th percentile response time roughly doubled from baseline to 20 users and more than doubled at 50 users when CPU was saturated.

### 3. Could you solve this by doubling CPU (256 → 512 units)?

**Yes.** The bottleneck is CPU, not code or memory. Doubling CPU (256 → 512 units) would give the same task more compute headroom, allowing it to sustain higher RPS and lower response times before hitting the same utilization level. For inherently fixed-cost work per request (e.g. checking 100 products), the practical solution is more compute power (vertical scaling) or more tasks (horizontal scaling), not algorithm optimization.

---

## Evidence: Optimization vs. Scaling

- **CPU utilization** tracks load and reaches saturation (~97%) at 50 users — indicates a **compute capacity** limit.
- **Memory** is stable — no sign of memory pressure or leaks; the in-memory store does not grow with API traffic.
- **Search logic** is already bounded (exactly 100 products per search), so the workload per request is fixed. Further “optimization” would mean changing the contract (e.g. checking fewer products), which is not desired here.

**Conclusion:** The problem can be solved by **increasing CPU resources** (e.g. 256 → 512 units) or by **horizontal scaling** (more tasks behind a load balancer). Both are scaling solutions; code optimization is not the right lever for this fixed-computation workload.

---

## CloudWatch and Scaling Decisions

Monitoring was done in **ECS Console → Service → Metrics**: CPU Utilization and Memory Utilization.

- **CPU Utilization** was used to see how load (5 → 20 → 50 users) drove CPU toward 100% and to confirm CPU as the bottleneck.
- **Memory Utilization** stayed flat, supporting the decision to focus on CPU when considering scaling (vertical or horizontal).

Using these metrics, a scaling policy (e.g. scale on average CPU &gt; 70%) would add or remove tasks (or resize CPU) based on observed CPU, which is the resource that actually limits this service.

---

## Part 3: Horizontal Scaling with Auto Scaling

**Objective:** Deploy the same product search service behind an Application Load Balancer (ALB) with Auto Scaling so it can handle the load that broke Part 2 by scaling out (and in) based on CPU.

**Setup:** ALB with target group (IP, HTTP:8080, health check `/health`, 30s interval, 2 healthy threshold). ECS service with min 2 / max 4 tasks and CPU-based target tracking. Initial policy used **70% target CPU with 300s cooldowns**; later, an “aggressive” policy used **50% target CPU with 100s cooldowns**. Load tests use the ALB DNS name as host.

---

### Default: 2 tasks created and healthy

The service starts with **2 tasks** by default (min capacity). Both register with the ALB target group and pass health checks.

**ECS Tasks tab — 2/2 tasks running.**

![Part 3 — 2 tasks by default](./screenshots/part-3-two-tasks-by-default.png)

**Target group — 2 total targets, 2 healthy.**

![Part 3 — Target group healthy](./screenshots/part-3-target-group-healthy-default.png)

**Target group details — IP, HTTP:8080.**

![Part 3 — Target group config](./screenshots/part-3-target-group-config-default.png)

---

### 50 users — CPU ~69%, no scale-out

Same load test as Part 2 (50 users, minimal wait). Average CPU reaches **~69%** (max ~74%). The scaling policy target is 70%, so the system **does not scale out** — it stays at 2 tasks.

**CloudWatch — CPU avg ~69.83%, 2 healthy targets.**

![Part 3 — 50 users target usage](./screenshots/part-3-50-users-target-usage.png)

**Locust — 50 users, ~900–950 RPS, 0 failures.**

![Part 3 — 50 users Locust](./screenshots/part-3-50-users-locust.png)

---

### 100 users — CPU below 70%, no scale-out (longer duration)

With **100 users** for a longer run, average CPU **does not exceed 70%** (stays below the target). No scale-out; the system remains at **2 tasks** and handles ~1000 RPS with stable response times.

**CloudWatch — CPU below 70%, 2 healthy targets.**

![Part 3 — 100 users target usage](./screenshots/part-3-100-users-target-usage.png)

**Locust — 100 users, ~950–1050 RPS, sustained.**

![Part 3 — 100 users Locust](./screenshots/part-3-100-users-locust.png)

---

### 500 users — CPU exceeds 70%, scale-out to 3 tasks, CPU drops to ~60%

Under **500 users**, average CPU **exceeds 70%**. Auto Scaling adds **1 task** (2 → 3). After scale-out, average CPU **drops to ~60%** and response times improve, showing the same load spread across more capacity.

**ECS — 3 tasks running after scale-out.**

![Part 3 — Scale out to 3 tasks](./screenshots/part-3-scale-out-3-tasks.png)

**CloudWatch — CPU peaks >70%, then drops to ~60% after scale-out.**

![Part 3 — 500 users target usage](./screenshots/part-3-500-users-target-usage.png)

**Locust — 500 users, ~1100–1150 RPS; response times stabilize after scaling.**

![Part 3 — 500 users Locust](./screenshots/part-3-500-users-locust.png)

---

### Policy experiment — 50% target CPU (aggressive scaling)

To test more aggressive scaling, the policy was changed to **50% target CPU** (with **100s cooldowns**). Under the same **500-user** load, the service scaled out further (up to the configured max).

**Scale-out evidence — tasks scale out to 4 at 50% target.**

![Part 3 — 500 users, 50% target scale-out to 4](./screenshots/part-3-500-users-50p-scale-out.png)

**Locust — 500 users, extended duration run.**

![Part 3 — 500 users extended Locust](./screenshots/part-3-500-users-extended-locust.png)

---

### Resilience test — stopping tasks during load

During a load test, **3 tasks were manually stopped**. ECS replaced them and the ALB continued routing traffic to healthy targets, demonstrating resilience to individual task failures.

**Resilience evidence — stopped tasks are re-deployed and targets remain healthy.**

![Part 3 — Resilience: tasks replaced](./screenshots/part-3-ressilience-auto-scaling.png)

---

### Scale-in after traffic stops

After Locust stopped generating traffic, the service **scaled back in to the minimum (2 tasks)** once CPU dropped and the cooldown period elapsed.

**Scale-in evidence — returns to 2 tasks after load ends.**

![Part 3 — Scale-in back to 2 tasks](./screenshots/part-3-500-users-scale-in.png)

---

## Part 3: Remaining Questions (Answers)

### Discovery Questions

**How does the system respond to the load that broke Part II?**
- With the ALB + Auto Scaling in place, the service stays available under heavy load by **adding tasks** when CPU exceeds the target. This reduces per-task CPU and stabilizes performance compared to the single-task bottleneck in Part II.

**When do new instances get added?**
- New tasks are added when **average CPU utilization across the ECS service exceeds the target** long enough for the metric evaluation + cooldown behavior to trigger scaling. With the aggressive policy (50% / 100s cooldown), scale-out happens **earlier and more often** than with the 70% / 300s policy.

**How is the load distributed across instances?**
- The **ALB** forwards requests across all **healthy targets** in the target group. As tasks scale out (e.g., 2 → 3 → 4), the same overall request load is spread across more targets, lowering **per-task CPU**.

**What happens to response times as instances scale?**
- Response times may briefly fluctuate during scale events (new targets registering and becoming healthy), then generally **improve/stabilize** once additional capacity is added and CPU drops.

### Results (End of Instructions.md)

**1) Explain how the system solved the Part II bottleneck**
- Part II was **CPU-bound** on a single task. Part III solves it by **horizontally scaling**: adding more ECS tasks so the fixed per-request CPU work is parallelized and CPU utilization per task drops.

**2) Describe the role of each component (ALB, Target Group, Auto Scaling)**
- **ALB**: Single stable entrypoint (DNS) that distributes traffic across running tasks.
- **Target Group**: Registers each task by **IP** (Fargate), performs `/health` checks, and routes only to healthy targets.
- **Auto Scaling**: Adjusts ECS service **desired count** between min/max based on average CPU target tracking.

**3) Compare trade-offs vs vertical scaling**
- **Horizontal (this approach)**: Better availability and resilience (task loss doesn’t take down the service), scales in smaller increments, but adds more components and operational complexity.
- **Vertical (bigger CPU on one task)**: Simpler architecture, but limited by single-instance capacity and provides weaker resilience (one task is still a single point of failure).

**4) Predict scaling behavior for different load patterns**
- **Gradual increase**: tasks scale out incrementally as CPU crosses the target.
- **Sudden spike**: may see temporary latency/CPU spikes until new tasks start and pass health checks.
- **Spiky/bursty traffic**: a lower target CPU (50%) and shorter cooldowns (100s) can react faster but may cause **more frequent scale events**.

**5) Show creative stress testing**
- Tested multiple user levels (50/100/500), ran an **extended** 500-user test, experimented with a **more aggressive scaling policy (50%)**, performed a **resilience test** by stopping tasks during load, and observed **scale-in** back to the minimum after load stopped.
