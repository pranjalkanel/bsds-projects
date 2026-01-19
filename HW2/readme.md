### HW2 Writeup

This writeup shows:
- **Part 1**: Running the Go server binary on an AWS EC2 instance and calling the APIs from `HW1/main.go`
- **Part 2**: Performance testing results (EC2 vs local) using `HW2/main.py`, plus brief interpretations

### Part 1: Run the binary on EC2 and validate APIs

#### SSH into EC2

I can connect to the EC2 instance via SSH:

![](screenshots/ssh_into_ec2.png)

#### Run Go server binary on EC2

I can run the Go server on EC2 (binary execution and server listening on `0.0.0.0:8080`):

![](screenshots/running_go_in_ec2.png)

#### Call the APIs from EC2 public IP (from `HW1/main.go`)

The server exposes these endpoints (from `HW1/main.go`):
- **GET** `/albums`
- **GET** `/albums/:id`
- **POST** `/albums`

Example `curl` calls (using the EC2 public IP):

```bash
# GET all albums
curl -v "http://<EC2_PUBLIC_IP>:8080/albums"

# POST a new album
curl -v -X POST "http://<EC2_PUBLIC_IP>:8080/albums" \
  -H "Content-Type: application/json" \
  -d '{"id":"4","title":"The Modern Sound of Betty Carter","artist":"Betty Carter","price":49.99}'

# GET by id
curl -v "http://<EC2_PUBLIC_IP>:8080/albums/4"
```

Evidence (responses from EC2):

![](screenshots/get_api_on_ec2.png)

![](screenshots/post_api_on_ec2.png)

![](screenshots/get_by_id_on_ec2.png)

### Part 2: Performance testing (EC2 vs local)

I run the same load-test script `HW2/main.py` against:
- **EC2**: `http://<EC2_PUBLIC_IP>:8080/albums`
- **Localhost**: `http://localhost:8080/albums`

The script sends **sequential** requests for 30 seconds, records response times, and plots:
- **Histogram** (distribution)
- **Scatter plot** (response times over request number)

#### EC2 results

**Request distribution plot:**

![](screenshots/request_distribution_ec2.png)

**Stats (EC2):**

```text
Statistics:
Total requests: 419
Average response time: 71.55ms
Median response time: 70.75ms
95th percentile: 82.19ms
99th percentile: 94.40ms
Max response time: 110.09ms
```

#### Local results

**Request distribution plot:**

![](screenshots/requests_distribution_local.png)

**Stats (local):**

```text
Statistics:
Total requests: 16361
Average response time: 0.68ms
Median response time: 0.65ms
95th percentile: 0.78ms
99th percentile: 1.95ms
Max response time: 6.38ms
```

### Interpretation

- **Network vs server performance**: EC2 latency is dominated by **network + VM jitter** (71ms median) while local is **sub-millisecond** and completes far more requests (16361 vs 419), indicating the Go handler itself is not the bottleneck.

- **Distribution shape (tail / “slow” requests)**: EC2 shows a **long tail**—the slowest ~5% exceed **82ms** and the slowest ~1% exceed **94ms**, while local is tightly clustered around ~0.6–0.8ms with rare outliers.

- **Consistency over the 30s window**: EC2 response times are mostly stable but show **intermittent spikes**, whereas local stays highly consistent with occasional brief blips.

- **Percentiles (median vs p95 gap)**: EC2 has a much larger median→p95 gap (**70.75ms → 82.19ms**, +11.44ms) than local (**0.65ms → 0.78ms**, +0.13ms), meaning EC2 has higher variability.

- **Infrastructure impact**: Running a single process on a basic EC2 instance can add variability from **shared CPU scheduling and network fluctuations**, which shows up mainly in the tail.

- **Scaling implication (100 concurrent users)**: Tail latency would likely grow sharply due to **queueing and connection contention**, so you’d need horizontal scaling (more instances + load balancer) to keep p95/p99 under control.

#### Note: local sequential-request failure case

Even with sequential requests, the local test can eventually fail with socket/port allocation errors (seen here):

![](screenshots/problem_with_repeated_requests.png)

