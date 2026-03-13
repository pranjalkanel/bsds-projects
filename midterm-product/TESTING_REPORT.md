## HW7 – Load & Resilience Testing Report

This report summarizes three key test scenarios for the HW7 search + pricing system, using Locust and AWS CloudWatch/ECS metrics.

---

### 1. Baseline – Normal Mode (50 users, ramp-up 5)

- **Config**
  - `PRICING_MODE=normal`
  - `USE_CIRCUIT_BREAKER=false`
- **Locust results**
  - Throughput: ~**80 RPS**
  - Latency: **p50 ≈ 50 ms**, **p95 ≈ 100 ms**
- **AWS metrics**
  - Search and pricing ECS tasks around **50% CPU**
  - Tasks remain healthy; no 5xx from ALB
- **Screenshots**
  - ![Locust baseline – 50 users](./screenshots/locust_base_50_users.png)
  - ![Search task health – baseline 50 users](./screenshots/health_search_base_50_users.png)
  - ![Pricing task health – baseline 50 users](./screenshots/health_price_base_50_users.png)

**Interpretation:** This is the healthy reference case. With pricing responding quickly, search returns enriched results with low latency and stable throughput.

---

### 2. Slow Mode – No Circuit Breaker (50 users, ramp-up 5)

- **Config**
  - `PRICING_MODE=slow` (each pricing request sleeps **3 seconds**)
  - `USE_CIRCUIT_BREAKER=false`
- **Locust results**
  - Throughput: ~**15 RPS**
  - Latency: **p50 ≈ 4,000 ms**, **p95 ≈ 10,000 ms**
  - Requests begin to **time out** as the test runs
- **AWS / ALB behavior**
  - Pricing ECS task CPU still around **50%**, but connections pile up
  - ALB starts returning **503** when it has no healthy/available pricing targets
- **Screenshots**
  - ![Locust – slow mode, no circuit breaker](./screenshots/locust_slow_50_users_no_circuit.png)
  - ![ALB / pricing health – slow mode failures](./screenshots/failed_price_slow_mode.png)

**Interpretation:** This matches the “broken deployment” expectation. Every search call waits on the slow dependency, so latency explodes into multi-second territory and ALB eventually times out. One slightly surprising observation is that RPS appears to increase again after ALB starts failing fast: that’s because many requests are now being rejected quickly with 5xx at the ALB layer, rather than consuming 3 seconds of pricing time. However, those higher RPS numbers are misleading—all they mean is that we are serving **more failed responses without price details**, not that the system is healthier.

---

### 3. Slow Mode – With Circuit Breaker (50 users, ramp-up 5)

- **Config**
  - `PRICING_MODE=slow`
  - `USE_CIRCUIT_BREAKER=true`
  - Breaker thresholds in search:
    - **3 consecutive failures** → state **open**
    - **5 seconds** open timeout → then **half_open** probe
- **Locust results**
  - Throughput: back up to ~**80 RPS**
  - Latency: **p50 ≈ 50 ms**, **p95 ≈ 700 ms**
  - p95 shows **oscillations** (spikes) that correlate with circuit breaker probes and state changes
- **AWS behavior**
  - Search ECS CPU ~50%, pricing still CPU-bound but now **shielded** by the breaker
  - Many pricing calls are **short-circuited**: search returns quickly with `price: null` and `pricing_status: "unavailable"` instead of waiting the full 3 seconds
- **Screenshot**
  - ![Locust – slow mode, with circuit breaker](./screenshots/locust_slow_50_users_with_circuit.png)

**Interpretation:** The circuit breaker behaves as intended:

- After a burst of slow/failing pricing calls, it opens and **stops sending new traffic** to pricing for a 5-second window.
- Search remains fast, returning fallback responses instead of blocking on the dependency.
- Average latency remains close to the baseline, while p95 is much lower than in the no-circuit case (hundreds of milliseconds vs. many seconds), though it still spikes when the breaker enters half-open and probes pricing again.

Overall, the three scenarios show a clear story:

- **Normal mode**: healthy behavior with full data.
+- **Slow mode, no breaker**: slow dependency drags the entire system down; ALB timeouts and misleading RPS once failures start.
- **Slow mode, with breaker**: the frontdoor service stays responsive and predictable, trading full pricing details for graceful degradation when the pricing backend is unhealthy.

