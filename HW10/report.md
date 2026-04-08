# HW10 Replication Report

## 1) Experiment Setup

All load tests were run for **60 seconds** each with Locust, using:

- 20 users
- Spawn rate 5 users/s
- 20 keys to force local-in-time key reuse
- Ratios tested: 1/99, 10/90, 50/50, 90/10 (writes/reads)
- Configurations:
  - Leader-Follower `W=5,R=1`
  - Leader-Follower `W=1,R=5`
  - Leader-Follower `W=3,R=3`
  - Leaderless `W=5,R=1`

How the generator keeps reads/writes local-in-time:

- The load generator keeps a hot key for multiple consecutive operations before switching, so reads and writes repeatedly hit the same key in short windows.
- Gaps between write->read and read->write for the same key are logged per request and plotted as interval distributions.
- `Interval ms` is the elapsed time between successive operations on the same key. It matters because shorter gaps make replication lag and stale reads easier to observe.

All results shown below are from the final runs used for analysis. For the read-heavy `1/99` runs of `W=1,R=5` and `W=3,R=3`, all test keys were preseeded before the timed run so the measurement reflected behavior on existing data rather than repeated misses on never-written keys.

## 2) Testing Approach and Configuration-Driven Behavior

How the tests prove behavior:

- Unit tests validate correctness at two moments: during the replication window and after acknowledgements.
- For leader-follower, tests verify that acknowledged writes are visible from both leader and followers, and they also intentionally probe the mid-replication window to expose temporary inconsistency where expected.
- For leaderless, tests verify that a write coordinator can expose temporary inconsistency during propagation, but that data converges across nodes after acknowledgement.
- Load tests then stress these same properties under sustained mixed traffic, capturing latency distributions, stale-read counts, and read/write timing locality.

How the application is driven by configuration:

- The same service behavior changes through `N/R/W` and deployment mode, rather than separate codebases.
- Write path:
  - `W=1`: acknowledge early after local commit; replication continues in background.
  - `W=3`: acknowledge after quorum; remaining replicas are updated asynchronously.
  - `W=5`: acknowledge only after all replicas are updated.
- Read path:
  - `R=1`: return local value quickly.
  - `R=3` or `R=5`: query multiple nodes and return the highest version.
- Leader-follower constrains client writes to the leader; leaderless allows any node to coordinate writes.

Tricky parts and operational notes:

- The hardest tradeoff is where to place the acknowledgement boundary. Early ack improves write latency but increases inconsistency risk; all-replica ack is safer but slower.
- Quorum reads reduce stale risk but can amplify long-tail latency due to stragglers.
- The system uses version comparisons to keep the latest value dominant during concurrent updates.
- Error handling is intentionally fail-soft under partial replica failures: the service still responds according to configured quorum logic, then continues convergence.
- For handoff and maintenance, the key mental model is: consistency and latency are not fixed properties; they are outcomes of the chosen `R/W` pair under current load.

AI-assisted code understanding:

- All AI-assisted logic used in this project was reviewed against expected replication semantics before testing.
- The analysis in this report is based on measured behavior and protocol mechanics, not generated text alone.
- This report is written as teammate handoff documentation so any team member can explain the read/write paths, consistency windows, and `N/R/W` tradeoffs.

## 3) Quantitative Comparison (p50 + p95 latency, stale reads)

| Ratio (W/R) | Config | Read p50 (ms) | Read p95 (ms) | Write p50 (ms) | Write p95 (ms) | Interval p50 (ms) | Stale Reads | Stale Rate | Total Requests |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 1/99 | leader-w5r1 | 23.237 | 28.881 | 1233.407 | 1293.274 | 4114.911 | 0 | 0.000% | 17622 |
| 1/99 | leader-w1r5 | 79.720 | 129.807 | 24.605 | 30.148 | 5660.870 | 6 | 0.064% | 9538 |
| 1/99 | leader-w3r3 | 78.994 | 120.513 | 633.375 | 691.704 | 6309.398 | 0 | 0.000% | 9306 |
| 1/99 | leaderless-w5r1 | 23.360 | 29.788 | 1233.905 | 1283.258 | 3570.083 | 0 | 0.000% | 16787 |
| 10/90 | leader-w5r1 | 24.689 | 31.072 | 1236.950 | 1320.519 | 579.014 | 0 | 0.000% | 6571 |
| 10/90 | leader-w1r5 | 90.855 | 319.648 | 24.434 | 125.872 | 673.181 | 28 | 0.510% | 6218 |
| 10/90 | leader-w3r3 | 78.657 | 145.342 | 634.950 | 759.664 | 622.720 | 0 | 0.000% | 5274 |
| 10/90 | leaderless-w5r1 | 24.182 | 30.770 | 1234.952 | 1248.056 | 683.669 | 0 | 0.000% | 6784 |
| 50/50 | leader-w5r1 | 25.119 | 50.185 | 1238.372 | 1321.719 | 100.106 | 0 | 0.000% | 1697 |
| 50/50 | leader-w1r5 | 106.703 | 237.974 | 26.157 | 76.489 | 46.773 | 176 | 3.478% | 10302 |
| 50/50 | leader-w3r3 | 76.762 | 117.415 | 633.332 | 715.257 | 116.002 | 0 | 0.000% | 2975 |
| 50/50 | leaderless-w5r1 | 24.799 | 42.493 | 1235.735 | 1260.851 | 87.389 | 0 | 0.000% | 1735 |
| 90/10 | leader-w5r1 | 44.760 | 54.255 | 1237.793 | 1322.103 | 3313.276 | 0 | 0.000% | 993 |
| 90/10 | leader-w1r5 | 170.603 | 663.271 | 66.348 | 131.941 | 420.140 | 107 | 13.177% | 7924 |
| 90/10 | leader-w3r3 | 81.353 | 112.462 | 633.157 | 718.391 | 1889.923 | 0 | 0.000% | 1872 |
| 90/10 | leaderless-w5r1 | 24.802 | 31.030 | 1235.536 | 1273.019 | 3805.867 | 0 | 0.000% | 1006 |

## 4) Per-Test Analysis (All Graphs Included)

For each ratio below:

- A per-ratio comparison table includes all 4 configs.
- A reasoned analysis explains causality (protocol behavior -> observed metrics).
- A full graph block includes every run for that ratio:
  - read latency distribution
  - write latency distribution
  - time interval between reading and writing the same key
  - API response latency over time

### Test A: 1% writes / 99% reads

| Config | Read p50/p95 (ms) | Write p50/p95 (ms) | Interval p50 (ms) | Stale Reads | Total Requests |
|---|---:|---:|---:|---:|---:|
| leader-w5r1 | 23.237 / 28.881 | 1233.407 / 1293.274 | 4114.911 | 0 | 17622 |
| leader-w1r5 | 79.720 / 129.807 | 24.605 / 30.148 | 5660.870 | 6 | 9538 |
| leader-w3r3 | 78.994 / 120.513 | 633.375 / 691.704 | 6309.398 | 0 | 9306 |
| leaderless-w5r1 | 23.360 / 29.788 | 1233.905 / 1283.258 | 3570.083 | 0 | 16787 |

Reasoned analysis:

- Read-heavy traffic rewards designs with cheap reads (`R=1`) and punishes any mode that turns reads into distributed coordination.
- In the seeded `W=1,R=5` run, all-replica reads are far more stable than the cold-key version of this workload. Even so, they are still much slower than `R=1` reads and they introduce a small non-zero stale-read window, which keeps this mode behind `W=5,R=1` for read-dominant traffic.
- In the seeded `W=3,R=3` run, quorum reads settle into a moderate range, but quorum writes still cost about `633 ms` because `W=3` forces multi-replica acknowledgement. That leaves `leader-w3r3` healthier than the all-replica-read mode, but still well behind the local-read modes when reads dominate the workload.
- `W=5,R=1` is the best LF choice at this ratio because it keeps the dominant operation local, predictable, and stale-free.

Figures moved to Appendix A.

### Test B: 10% writes / 90% reads

| Config | Read p50/p95 (ms) | Write p50/p95 (ms) | Interval p50 (ms) | Stale Reads | Total Requests |
|---|---:|---:|---:|---:|---:|
| leader-w5r1 | 24.689 / 31.072 | 1236.950 / 1320.519 | 579.014 | 0 | 6571 |
| leader-w1r5 | 90.855 / 319.648 | 24.434 / 125.872 | 673.181 | 28 | 6218 |
| leader-w3r3 | 78.657 / 145.342 | 634.950 / 759.664 | 622.720 | 0 | 5274 |
| leaderless-w5r1 | 24.182 / 30.770 | 1234.952 / 1248.056 | 683.669 | 0 | 6784 |

Reasoned analysis:

- `W=1,R=5` shows a legitimate early-ack tradeoff: writes are very cheap, reads are slower than `R=1`, and a small stale-read window appears because followers are still catching up.
- `W=3,R=3` avoids stale reads, but its write path is much more expensive, landing around 635 ms median. That leaves it slower overall than `W=5,R=1` on total completed work and much slower than `W=1,R=5` on writes.
- For this read-dominant ratio, `W=5,R=1` is the best LF choice overall: it has the best read latency, zero stale reads, and the highest total throughput among the leader-follower modes.

Figures moved to Appendix A.

### Test C: 50% writes / 50% reads

| Config | Read p50/p95 (ms) | Write p50/p95 (ms) | Interval p50 (ms) | Stale Reads | Total Requests |
|---|---:|---:|---:|---:|---:|
| leader-w5r1 | 25.119 / 50.185 | 1238.372 / 1321.719 | 100.106 | 0 | 1697 |
| leader-w1r5 | 106.703 / 237.974 | 26.157 / 76.489 | 46.773 | 176 | 10302 |
| leader-w3r3 | 76.762 / 117.415 | 633.332 / 715.257 | 116.002 | 0 | 2975 |
| leaderless-w5r1 | 24.799 / 42.493 | 1235.735 / 1260.851 | 87.389 | 0 | 1735 |

Reasoned analysis:

- Balanced load makes both consistency windows and coordination cost visible at once.
- `W=1,R=5` still dominates raw performance here. Its writes are extremely cheap, and even though its reads are slower than `R=1`, it completes far more work than any other leader-follower mode.
- The cost is consistency. The median same-key interval is only about 47 ms, so reads often arrive immediately after writes on the same key, which is exactly why stale reads rise to 176.
- `W=3,R=3` is stable and avoids stale reads, but it is not competitive on write latency. It still spends about 633 ms on the median write, so it cannot keep up with `W=1,R=5`.
- In this measured implementation, `W=1,R=5` is the best LF choice for raw performance at 50/50, while `W=5,R=1` remains the safer correctness-first option.

Figures moved to Appendix A.

### Test D: 90% writes / 10% reads

| Config | Read p50/p95 (ms) | Write p50/p95 (ms) | Interval p50 (ms) | Stale Reads | Total Requests |
|---|---:|---:|---:|---:|---:|
| leader-w5r1 | 44.760 / 54.255 | 1237.793 / 1322.103 | 3313.276 | 0 | 993 |
| leader-w1r5 | 170.603 / 663.271 | 66.348 / 131.941 | 420.140 | 107 | 7924 |
| leader-w3r3 | 81.353 / 112.462 | 633.157 / 718.391 | 1889.923 | 0 | 1872 |
| leaderless-w5r1 | 24.802 / 31.030 | 1235.536 / 1273.019 | 3805.867 | 0 | 1006 |

Reasoned analysis:

- High write ratios reward early acknowledgement most strongly because most client operations are writes.
- `W=3,R=3` is not the fastest write path in this implementation. Its writes sit around 633 ms median, which is better than `W=5,R=1` but far worse than `W=1,R=5`.
- `W=1,R=5` therefore wins both on total completed work and on write latency in this measured run, with the expected tradeoff that stale reads are no longer zero.
- For LF, recommendation depends on objective:
  - highest measured throughput: `W=1,R=5`
  - lowest write latency in this implementation: `W=1,R=5`
  - strongest consistency stability: `W=5,R=1`

Figures moved to Appendix A.

## 5) Direct Answers to Assignment Questions

Which Leader-Follower type does best with each read/write ratio?

- 1/99: `W=5,R=1`
  This ratio is dominated by reads, so the configuration with local one-copy reads wins. `W=1,R=5` and `W=3,R=3` both force distributed coordination on reads, which makes them slower even though they reduce write cost.
- 10/90: `W=5,R=1`
  Reads still dominate strongly enough that cheap local reads matter more than cheap writes. `W=1,R=5` improves write latency, but its slower reads and non-zero stale reads make it a worse fit for this mostly-read workload.
- 50/50: `W=1,R=5` for best measured performance, `W=5,R=1` for stricter consistency
  At balanced load, write cost finally matters as much as read cost. `W=1,R=5` wins on throughput because early acknowledgement makes writes dramatically cheaper, but `W=5,R=1` remains the safer choice if the goal is to avoid stale reads entirely.
- 90/10: `W=1,R=5` for best measured performance, `W=5,R=1` for stricter consistency
  This workload is write-dominant, so early acknowledgement provides the biggest benefit. `W=1,R=5` wins because it keeps the common operation cheap, while `W=5,R=1` pays the full all-replica write cost on almost every request.

`W=3,R=3` did not win any ratio in these measurements because it combines coordinated reads with coordinated writes. That gives it strong consistency behavior, but in this implementation the quorum write cost remained high enough that it was consistently a middle ground rather than the best option.

Which kind of database is best for what applications?

- Leader-Follower `W=5,R=1`: best for applications like product catalogs, profile pages, dashboards, or content feeds where most traffic is reads and the caller should not see stale data after a write has been acknowledged. The main cost is slow writes, so it fits workloads where updates are relatively infrequent compared with reads.
- Leader-Follower `W=1,R=5`: best for applications like event intake, telemetry collection, activity logging, or write-heavy back-office workflows where fast acknowledgement matters more than always reading the newest value from every replica. It trades some consistency during the replication window for much higher measured throughput.
- Leader-Follower `W=3,R=3`: best for applications that want a consistency-oriented compromise, such as internal operational data or business workflows where stale reads are less acceptable than high latency. In principle this is the balanced quorum option, but in this implementation it was a cautious middle ground rather than the fastest choice because both reads and writes still pay coordination cost.
- Leaderless `W=5,R=1`: best for systems that benefit from accepting writes through any node instead of routing everything through a single leader, for example geographically distributed clients or multi-entry-point services. Its advantage is write coordination without a dedicated leader, but with `W=5` the cost is still high write latency.

## 6) Stale-Read Evidence (Explicit)

Stale reads were captured and are non-zero in these runs:

| Run | Stale Reads | Stale Read Rate |
|---|---:|---:|
| leader-w1r5 / 1w99r | 6 | 0.064% |
| leader-w1r5 / 10w90r | 28 | 0.510% |
| leader-w1r5 / 50w50r | 176 | 3.478% |
| leader-w1r5 / 90w10r | 107 | 13.177% |

`leader-w3r3` did not produce stale reads in these runs. The stale-read counts above are computed from request-level telemetry and per-run aggregate statistics collected during each load test.

## 7) Tail Latency Showcase (Linked to Appendix A Figures)

The assignment asks that latency distributions explicitly show long tails where they exist. The runs below are the clearest tail examples from the final dataset, with links to the exact Appendix A figures.

- Read tail showcase: `leader-w1r5` at `90w10r`
  - read `p50=170.6 ms`, `p95=663.3 ms`, `p99=2236.5 ms` (very heavy tail)
  - Appendix reference: [A.4 `leader-w1r5` read latency](#a4-90-writes--10-reads)
  - Figure file: [read_latency_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/read_latency_distribution.png)
- Read tail showcase #2: `leader-w3r3` at `10w90r`
  - read `p50=78.7 ms`, `p95=145.3 ms`, `p99=1037.0 ms` (clear straggler behavior)
  - Appendix reference: [A.2 `leader-w3r3` read latency](#a2-10-writes--90-reads)
  - Figure file: [read_latency_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/10w90r/read_latency_distribution.png)
- Write tail showcase: `leader-w1r5` at `90w10r`
  - write `p50=66.3 ms`, `p95=131.9 ms`, `p99=1224.4 ms` (extreme tail/outliers)
  - Appendix reference: [A.4 `leader-w1r5` write latency](#a4-90-writes--10-reads)
  - Figure file: [write_latency_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/write_latency_distribution.png)
- Write contrast (consistently slow, narrow spread): `leader-w5r1` at `90w10r`
  - write `p50=1237.8 ms`, `p95=1322.1 ms`, `p99=1369.8 ms` (not a strong long tail)
  - Appendix reference: [A.4 `leader-w5r1` write latency](#a4-90-writes--10-reads)
  - Figure file: [write_latency_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/write_latency_distribution.png)
- Interval tail (required by prompt): `same_key_interval_distribution`
  - `leader-w1r5` at `1w99r`: interval `p50=5660.9 ms`, `p99=32064.8 ms`
  - Appendix reference: [A.1 `leader-w1r5` interval](#a1-1-writes--99-reads)
  - Figure file: [same_key_interval_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/1w99r/same_key_interval_distribution.png)
  - `leader-w5r1` at `90w10r`: interval `p50=3313.3 ms`, `p99=31171.0 ms`
  - Appendix reference: [A.4 `leader-w5r1` interval](#a4-90-writes--10-reads)
  - Figure file: [same_key_interval_distribution.png](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/same_key_interval_distribution.png)

## Appendix A) Full Figure Set

### A.1) 1% Writes / 99% Reads

#### leader-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/1w99r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/1w99r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/1w99r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/1w99r/api_response_latency_over_time.png)

#### leader-w1r5
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/1w99r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/1w99r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/1w99r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/1w99r/api_response_latency_over_time.png)

#### leader-w3r3
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/1w99r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/1w99r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/1w99r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/1w99r/api_response_latency_over_time.png)

#### leaderless-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/1w99r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/1w99r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/1w99r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/1w99r/api_response_latency_over_time.png)

### A.2) 10% Writes / 90% Reads

#### leader-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/10w90r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/10w90r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/10w90r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/10w90r/api_response_latency_over_time.png)

#### leader-w1r5
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/10w90r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/10w90r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/10w90r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/10w90r/api_response_latency_over_time.png)

#### leader-w3r3
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/10w90r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/10w90r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/10w90r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/10w90r/api_response_latency_over_time.png)

#### leaderless-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/10w90r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/10w90r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/10w90r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/10w90r/api_response_latency_over_time.png)

### A.3) 50% Writes / 50% Reads

#### leader-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/50w50r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/50w50r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/50w50r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/50w50r/api_response_latency_over_time.png)

#### leader-w1r5
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/50w50r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/50w50r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/50w50r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/50w50r/api_response_latency_over_time.png)

#### leader-w3r3
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/50w50r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/50w50r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/50w50r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/50w50r/api_response_latency_over_time.png)

#### leaderless-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/50w50r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/50w50r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/50w50r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/50w50r/api_response_latency_over_time.png)

### A.4) 90% Writes / 10% Reads

#### leader-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w5r1/90w10r/api_response_latency_over_time.png)

#### leader-w1r5
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w1r5/90w10r/api_response_latency_over_time.png)

#### leader-w3r3
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/90w10r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/90w10r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/90w10r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leader-w3r3/90w10r/api_response_latency_over_time.png)

#### leaderless-w5r1
![read latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/90w10r/read_latency_distribution.png)
![write latency](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/90w10r/write_latency_distribution.png)
![time interval between same-key reads and writes](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/90w10r/same_key_interval_distribution.png)
![api latency over time](/Users/pranjalkanel/Northeastern/2026Spring/CS6650_Scalable_Distributed_Systems/projects/HW10/screenshots/leaderless-w5r1/90w10r/api_response_latency_over_time.png)
