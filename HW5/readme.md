# HW5 - Products Service

## Table of Contents

- [Architecture](#architecture)
- [Project Structure](#project-structure)
- [Prerequisites](#prerequisites)
- [Deployment Instructions](#deployment-instructions)
- [API Documentation](#api-documentation)
- [Testing](#testing)
- [Test Results Analysis](#test-results-analysis)

## Architecture

The application is a simple REST API service that:
- Stores product data in-memory using Go's `sync.Map` for thread-safe operations
- Runs as a containerized Go application on AWS ECS Fargate
- Uses an Application Load Balancer (ALB) for traffic distribution
- Logs to AWS CloudWatch
- Stores Docker images in Amazon ECR

### Infrastructure Components

- **Network**: VPC, subnets, security groups, and ALB configured via Terraform
- **ECR**: Docker image repository for storing container images
- **ECS**: Fargate service running the application containers
- **CloudWatch**: Logging and monitoring
- **IAM**: LabRole for ECS task execution

## Project Structure

| Path | Description |
|------|--------------|
| **HW5/** | Project root |
| **HW5/src/** | Go application source code |
| `src/main.go` | Main application file (Gin server) |
| `src/Dockerfile` | Multi-stage Docker build |
| `src/go.mod` | Go dependencies |
| **HW5/terraform/** | Infrastructure as Code |
| `terraform/main.tf` | Main Terraform configuration |
| `terraform/variables.tf` | Variable definitions |
| `terraform/modules/network/` | VPC, subnets, ALB, security groups |
| `terraform/modules/ecr/` | ECR repository |
| `terraform/modules/logging/` | CloudWatch log group |
| `terraform/modules/ecs/` | ECS cluster, service, task definition |
| **HW5/locust/** | Load testing scripts |
| `locust/locust_baseline.py` | Light load validation test |
| `locust/locust_stress.py` | HttpUser stress test |
| `locust/locust_stress_fasthttp.py` | FastHttpUser stress test |
| `locust/locust_realistic.py` | Read-heavy realistic scenario |
| `locust/docker-compose.yaml` | Locust master/worker setup |
| `locust/.env` | Locust configuration |
| `locust/TESTING.md` | Test configuration details |
| **HW5/postman/** | API documentation |
| `postman/BSDS - Products.postman_collection.json` | Postman collection |

## Prerequisites

Before deploying, ensure you have:

1. **AWS Account** with appropriate permissions
   - Access to create VPC, ECS, ECR, CloudWatch resources
   - An existing IAM role named `LabRole` (as referenced in `main.tf`)

2. **Terraform** (>= 1.0)
   ```bash
   terraform version
   ```

3. **Docker** (for building and pushing images)
   ```bash
   docker --version
   ```

4. **AWS CLI** configured with credentials
   ```bash
   aws configure
   ```

5. **Go** (for local development, optional)
   ```bash
   go version
   ```

## Deployment Instructions

### Step 1: Configure Terraform Variables

Edit `terraform/variables.tf` or create a `terraform/terraform.tfvars` file to customize:

```hcl
aws_region          = "us-east-1"
ecr_repository_name = "products-service"
service_name        = "CS6650L2-products-service"
container_port      = 8080
ecs_count           = 1
ecs_cpu             = "256"    # 0.25 vCPU
ecs_memory          = "512"    # 512 MiB
log_retention_days  = 7
```

### Step 2: Initialize Terraform

```bash
cd terraform
terraform init
```

This will download the required Terraform providers and initialize the modules.

### Step 3: Review Deployment Plan

```bash
terraform plan
```

Review the planned changes to ensure they match your expectations.

### Step 4: Deploy Infrastructure

```bash
terraform apply
```

This will:
1. Create the VPC, subnets, and security groups
2. Create the ECR repository
3. Create the CloudWatch log group
4. Build the Docker image from `src/Dockerfile`
5. Push the image to ECR
6. Create the ECS cluster, task definition, and service
7. Create the Application Load Balancer


### Step 5: Get the Service URL



**Get Public IP of ECS Task**

To get the public IP address of the ECS task directly (useful for direct access or debugging):

```bash
aws ec2 describe-network-interfaces \
--network-interface-ids $(
    aws ecs describe-tasks \
    --cluster $(terraform output -raw ecs_cluster_name) \
    --tasks $(
        aws ecs list-tasks \
        --cluster $(terraform output -raw ecs_cluster_name) \
        --service-name $(terraform output -raw ecs_service_name) \
        --query 'taskArns[0]' --output text
    ) \
    --query "tasks[0].attachments[0].details[?name=='networkInterfaceId'].value" \
    --output text
) \
--query 'NetworkInterfaces[0].Association.PublicIp' \
--output text
```

The service can then be accessed at: `http://<PUBLIC-IP>:8080`


### Step 6: Verify Deployment


### Cleanup

To destroy all resources:
```bash
terraform destroy
```

**Warning**: This will delete all resources including the ECR repository and images.

## API Documentation

The service exposes two REST endpoints:

### Base URL

- **Local**: `http://localhost:8080`
- **AWS**: `http://<ALB-DNS-NAME>` (from Terraform output)

### Endpoints

#### 1. GET /products/:productId

Retrieve product details by ID.

**Request:**
```bash
curl -X GET http://<BASE_URL>/products/1
```

**Success Response (200 OK):**
```json
{
    "product_id": 1,
    "sku": "ABC-123-XYZ",
    "manufacturer": "Acme Corporation",
    "category_id": 456,
    "weight": 1250,
    "some_other_id": 789
}
```

**Error Responses:**

- **400 Bad Request** - Invalid product ID format
  ```bash
  curl -X GET http://<BASE_URL>/products/-1
  ```
  ```json
  {
      "error": "INVALID_INPUT",
      "message": "The provided data is invalid",
      "details": "Product ID must be a positive integer"
  }
  ```

- **404 Not Found** - Product doesn't exist
  ```bash
  curl -X GET http://<BASE_URL>/products/999
  ```
  ```json
  {
      "error": "INVALID_INPUT",
      "message": "The product with the given ID was not found",
      "details": "Product ID: 999"
  }
  ```

#### 2. POST /products/:productId/details

Add or update product details.

**Request:**
```bash
curl -X POST http://<BASE_URL>/products/1/details \
  -H "Content-Type: application/json" \
  -d '{
    "product_id": 1,
    "sku": "ABC-123-XYZ",
    "manufacturer": "Acme Corporation",
    "category_id": 456,
    "weight": 1250,
    "some_other_id": 789
  }'
```

**Success Response (204 No Content):**
- Empty response body, status code 204

**Error Responses:**

- **400 Bad Request** - Invalid product ID in URL
  ```bash
  curl -X POST http://<BASE_URL>/products/-1/details \
    -H "Content-Type: application/json" \
    -d '{"product_id": 1, "sku": "ABC", "manufacturer": "Test", "category_id": 1, "weight": 100, "some_other_id": 1}'
  ```
  ```json
  {
      "error": "INVALID_INPUT",
      "message": "The provided data is invalid",
      "details": "Product ID must be a positive integer"
  }
  ```

- **500 Internal Server Error** - Product ID in body is invalid
  ```bash
  curl -X POST http://<BASE_URL>/products/1/details \
    -H "Content-Type: application/json" \
    -d '{"product_id": -1, "sku": "ABC", "manufacturer": "Test", "category_id": 1, "weight": 100, "some_other_id": 1}'
  ```
  ```json
  {
      "error": "INVALID_INPUT",
      "message": "The provided data is invalid",
      "details": "Product ID must be a positive integer"
  }
  ```

- **500 Internal Server Error** - Attempting to change product ID to an existing one
  ```bash
  # First create product 1
  curl -X POST http://<BASE_URL>/products/1/details \
    -H "Content-Type: application/json" \
    -d '{"product_id": 1, "sku": "ABC", "manufacturer": "Test", "category_id": 1, "weight": 100, "some_other_id": 1}'
  
  # Then try to change product 2 to ID 1 (which already exists)
  curl -X POST http://<BASE_URL>/products/2/details \
    -H "Content-Type: application/json" \
    -d '{"product_id": 1, "sku": "ABC", "manufacturer": "Test", "category_id": 1, "weight": 100, "some_other_id": 1}'
  ```
  ```json
  {
      "error": "INVALID_INPUT",
      "message": "The provided data is invalid",
      "details": "New product Id already exists, cannot overwrite existing product"
  }
  ```

### Postman Collection

A complete Postman collection with all request/response examples is available at:
`postman/BSDS - Products.postman_collection.json`

Import this collection into Postman to test all endpoints and response codes.

### Response Code Summary

| Status Code | Description | Endpoints |
|------------|-------------|-----------|
| 200 OK | Product retrieved successfully | GET /products/:productId |
| 204 No Content | Product created/updated successfully | POST /products/:productId/details |
| 400 Bad Request | Invalid input (negative ID, empty ID, invalid JSON) | Both endpoints |
| 404 Not Found | Product ID not found | GET /products/:productId |
| 500 Internal Server Error | Invalid product ID in body, or ID conflict | POST /products/:productId/details |

## Testing

### Load Testing with Locust

The project includes several Locust test scenarios for different use cases.

#### Setup Locust

1. Navigate to the `locust` directory:
   ```bash
   cd locust
   ```

2. Configure `.env` file:
   ```bash
   LOCUST_FILE=locust_baseline.py
   LOCUST_HOST=http://host.docker.internal:8080  # For local testing
   # Or for AWS:
   # LOCUST_HOST=http://<ALB-DNS-NAME>
   ```

3. Run Locust with Docker Compose:
   ```bash
   docker-compose up
   ```

4. Open Locust UI: `http://localhost:8089`

5. Configure test parameters in the UI and start the test.

#### Test Scenarios

| Test File | Purpose | User Type | Wait Time | Task Ratio |
|-----------|---------|-----------|-----------|------------|
| `locust_baseline.py` | Light load validation | HttpUser | 0.5-1.5s | 3:1 GET:POST |
| `locust_stress.py` | Maximum pressure | HttpUser | 0s (constant) | 3:1 GET:POST |
| `locust_stress_fasthttp.py` | Maximum pressure (fast) | FastHttpUser | 0s (constant) | 3:1 GET:POST |
| `locust_realistic.py` | Read-heavy catalog | HttpUser | 0.2-0.8s | 9:1 GET:POST |

#### Test Configurations Used

Based on `locust/TESTING.md`, the following configurations were tested:

- **baseline**: 50 users, 2 rampup, 1 worker
- **stress**: 5000 users, 100 rampup, 4 workers (HttpUser)
- **fast-stress**: 5000 users, 100 rampup, 4 workers (FastHttpUser)
- **realistic**: 1400 users, 50 rampup, 4 workers

**Note**: A stress test with 30000 users failed (documented in `test_results_stress_fail.png`).

## Test Results Analysis

### Test Results Overview

Test results are documented in screenshots below. Configurations: baseline (50 users), stress/fast-stress (5000 users, 4 workers), realistic (1400 users), and stress failure (30000 users).

#### Baseline — 50 users, 2 rampup, 1 worker

![Baseline test results](screenshots/test_results_baseline.png)

#### Stress (HttpUser) — 5000 users, 100 rampup, 4 workers

![Stress test pass - HttpUser](screenshots/test_results_stress_pass.png)

#### Stress (FastHttpUser) — 5000 users, 100 rampup, 4 workers

![Stress test pass - FastHttpUser](screenshots/test_results_stress_fast_pass.png)

#### Realistic (read-heavy) — 1400 users, 50 rampup, 4 workers

![Realistic test results](screenshots/test_results_realistic.png)

#### Stress failure — 30000 users, 1000 rampup, 4 workers

![Stress test failure at 30k users](screenshots/test_results_stress_fail.png)


### Performance Insights

**Baseline Test (50 users):**
- Validates basic functionality
- Low latency (< 50ms)
- 100% success rate

**Stress Test (5000 users):**
- Tests maximum capacity
- Shows increased latency under load
- HttpUser vs FastHttpUser comparison reveals client overhead

**Stress Test Failure (30000 users):**
- Exceeds server capacity
- Demonstrates system limits, failures reaching up to 50%
- Shows timeouts, connection errors in error logs

**Realistic Test (1400 users, 90% reads):**
- Simulates real-world usage
- Should show excellent read performance

### Tradeoffs and Design Decisions

#### 1. Data Structure Choice: `sync.Map` vs Traditional Map

**Why `sync.Map`?**

The application uses Go's `sync.Map` for thread-safe in-memory storage instead of a traditional `map` with mutex locks.

**Tradeoffs:**

- **Pros:**
  - Thread-safe by design, no manual locking required
  - Optimized for read-heavy workloads (our realistic scenario is 90% reads)
  - Better performance when keys are stable and there are many concurrent readers
  - Simpler code (no need to manage mutex locks)

- **Cons:**
  - Less flexible than `map[string]interface{}` (requires type assertions)
  - Slightly more overhead for write-heavy workloads
  - No built-in iteration support (requires `Range()`)

**Impact on Real-World Scenarios:**

In a product catalog service:
- **Reads are dominant** (90% in realistic scenario) - customers browse products far more than admins add/update them
- **Concurrent reads** are common - multiple users viewing products simultaneously
- **Writes are infrequent** - product updates happen less frequently

`sync.Map` is optimized for this exact pattern: many concurrent readers with occasional writers. This aligns perfectly with our realistic test scenario showing 90% GET requests.

#### 2. HttpUser vs FastHttpUser: Why the Difference Matters

**Key Differences:**

| Aspect | HttpUser | FastHttpUser |
|--------|----------|--------------|
| HTTP Client | Python `requests` library | `geventhttpclient` (C extension) |
| Overhead | Higher (Python overhead) | Lower (C-based, async) |
| Best For | Realistic user simulation | Maximum throughput testing |
| Connection Pooling | Limited | Advanced |

**Why Many People Don't See a Difference:**

1. **Server Bottleneck**: If the server is the bottleneck (slow response times, limited CPU), the client library overhead becomes negligible. Both clients wait for the server response.

2. **Low Concurrency**: At low user counts (< 1000), the difference is minimal. Python's `requests` is fast enough.

3. **Network Latency**: If network latency dominates (e.g., testing across regions), client overhead is insignificant compared to round-trip time.

**When FastHttpUser Shows Clear Advantages:**

1. **High Concurrency**: At 5000+ concurrent users, FastHttpUser's async nature and connection pooling reduce client-side overhead.

2. **Server Can Handle Load**: When the server responds quickly (< 10ms), client overhead becomes significant. FastHttpUser can generate more requests per second.

3. **Local Testing**: Testing against `localhost` eliminates network latency, making client overhead more visible.

**Test Results Analysis:**

Based on the test configurations:
- **Stress tests** (5000 users, 0 wait time) the peak RPS for FastHttpUser is higher than HttpUser when the users are ramping up to 1000. When the number of users increase, the server becomes the bottleneck and the RPS for both configurations plateu.


#### 3. Operation Frequency Impact

**Real-World Product Catalog Patterns:**

1. **GET /products/:productId** (90% of requests)
   - Customers browsing products
   - Search results
   - Product detail pages
   - API consumers fetching product data

2. **POST /products/:productId/details** (10% of requests)
   - Admin updates
   - Bulk imports
   - Product information corrections

**Data Structure Implications:**

Given the 90/10 read/write ratio:
- **Read optimization is critical** - `sync.Map` excels here
- **Write performance is less critical** - occasional slower writes are acceptable
- **Concurrent reads** - must be fast and safe (no blocking)
- **Write consistency** - important but infrequent

**Alternative Considerations:**

If writes were more frequent (50/50 ratio), we might consider:
- Traditional `map` with `sync.RWMutex` (read-write mutex allows concurrent reads)

However, for this use case, `sync.Map` is the optimal choice.