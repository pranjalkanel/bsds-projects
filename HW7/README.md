## HW7 – Flash Sale Orders: Commands

### 1) AWS CLI login / credentials

Use either SSO or access keys.

**Option A: AWS SSO**

```bash
aws configure sso
aws sso login
aws sts get-caller-identity
```

**Option B: Access keys**

```bash
aws configure
aws sts get-caller-identity
```

### 2) Build Lambda zip (optional, Part III only)

Only needed when you enable `enable_lambda_processor=true`.

```bash
cd HW7/src
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ../bin/bootstrap ./lambda
cd ../bin
zip -o lambda.zip bootstrap
```

### 3) Deploy infrastructure (Terraform)

From repo root:

```bash
cd HW7/terraform
terraform init
terraform apply --auto-approve
```

By default (Phase 3), Terraform deploys ECS/ALB/ECR/SNS/SQS plus a dedicated ECS SQS polling worker service. Helpful outputs:

```bash
terraform output -raw alb_dns_name
terraform output -raw ecr_repository_url
terraform output -raw sns_topic_arn
terraform output -raw sqs_queue_url
terraform output -raw ecs_cluster_name
terraform output -raw ecs_service_name
terraform output -raw ecs_processor_service_name
```

To enable Part III Lambda resources later:

```bash
terraform apply -var enable_lambda_processor=true --auto-approve
```

### 4) Build + push Docker image for ECS order API

```bash
cd HW7/src

# build image locally
docker build -t hw7-orders-api .

# tag with your ECR repo URI (from terraform output)
docker tag hw7-orders-api:latest <your-account-id>.dkr.ecr.<region>.amazonaws.com/<your-ecr-repo>:latest

docker tag hw7-orders-api:latest 017158428037.dkr.ecr.us-east-1.amazonaws.com/orders-service:latest

# login + push
aws ecr get-login-password --region <region> | docker login --username AWS --password-stdin <your-account-id>.dkr.ecr.<region>.amazonaws.com
docker push <your-account-id>.dkr.ecr.<region>.amazonaws.com/<your-ecr-repo>:latest

aws ecr get-login-password --region us-east-1 | docker login --username AWS --password-stdin 017158428037.dkr.ecr.us-east-1.amazonaws.com
docker push 017158428037.dkr.ecr.us-east-1.amazonaws.com/orders-service:latest
```

(To update Lambda code later: rebuild and re-zip as in step 2, then run `terraform apply -var enable_lambda_processor=true` again.)

### 5) Load testing with Locust (local or against ALB)

Start the orders API (e.g. `go run .` in `HW7/src` or use your ALB URL), then:

```bash
cd HW7/locust
# default host: http://host.docker.internal:8080 (local API)
# override: LOCUST_HOST=http://<alb_dns_name> docker compose up
docker compose up
```

Open **http://localhost:8089**. Set number of users and spawn rate, then start the test.

**Test sync only or async only:** The compose file runs Locust with `--class-picker`. In the UI, use **Edit** (or the class-picker) to choose only **SyncOrderUser** (sync) or only **AsyncOrderUser** (async) and set the other’s weight to **0**.

---

### Troubleshooting: ALB returns no response

The Terraform setup (ALB on port 80 → target group → ECS Fargate on 8080, security groups) is correct. If `curl` to the ALB hangs or times out:

1. **Use HTTP, not HTTPS**  \
   The ALB listener is **HTTP on port 80** only. Use:
   ```bash
   curl http://CS6650L2-orders-service-alb-1518567311.us-east-1.elb.amazonaws.com/health
   ```
   (no `https://`, and no custom port unless you add an HTTPS listener).

2. **Check that ECS has running tasks**  \
   AWS Console → ECS → cluster → service `CS6650L2-orders-service` → **Tasks**. You should see **Running** tasks. If tasks are **Stopped** or **Pending**, check the **Stopped reason** and **Events** (e.g. image pull failure, OOM, health check failed).

3. **Check target group health**  \
   EC2 → **Target Groups** → select the group for this service → **Targets**. Ensure there is at least one **Healthy** target. If all are **Unhealthy**, the ALB will not forward traffic. Common causes:
   - Container not listening on 8080 or not responding to **GET /health** with **200**.
   - Container crashing (check **CloudWatch → Log groups** for the ECS log group).

4. **Image in ECR**  \
   If you run `terraform apply` and use the `docker_image` / `docker_registry_image` resources, Terraform builds and pushes the image. If that failed (e.g. no Docker daemon), ECS may be using an old or missing image. Push the image manually (step 4 above), then in ECS force a new deployment (Update service → **Force new deployment**).

### 6) (Optional) Run SQS worker locally to drain the queue

For Part II, an order processor continuously polls SQS and processes orders. This repo includes a simple SQS worker you can run locally against your deployed queue:

```bash
cd HW7/src

# Set the queue URL from the AWS console (SQS → your queue → Details → Queue URL)
export SQS_QUEUE_URL="https://sqs.us-east-1.amazonaws.com/<account-id>/order-processing-queue"

# Optional worker concurrency limit (default: 1)
export PAYMENT_WORKERS=5

# Run only the SQS polling processor
MODE=worker-sqs go run .
```

This starts a continuous SQS loop that:
- long polls your queue (20s, up to 10 messages)
- runs the same 3s `processPayment` per order
- deletes messages when done

You can then watch `ApproximateNumberOfMessagesVisible` in SQS / CloudWatch to see the queue depth drop over time.
