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

### 2) Deploy infrastructure (Terraform)

From repo root:

```bash
cd HW7/terraform
terraform init
terraform apply --auto-approve

# helpful outputs
terraform output -raw alb_dns_name
terraform output -raw ecr_repository_url
terraform output -raw sns_topic_arn
```

### 3) Build + push Docker image for ECS order API

```bash
cd HW7/src

# build image locally
docker build -t hw7-orders-api .

# tag with your ECR repo URI (from terraform output)
docker tag hw7-orders-api:latest <your-account-id>.dkr.ecr.<region>.amazonaws.com/<your-ecr-repo>:latest

# login + push
aws ecr get-login-password --region <region> | docker login --username AWS --password-stdin <your-account-id>.dkr.ecr.<region>.amazonaws.com
docker push <your-account-id>.dkr.ecr.<region>.amazonaws.com/<your-ecr-repo>:latest
```

### 4) Build & package Lambda (SNS subscriber)

**Build Lambda bootstrap binary (for `provided.al2` runtime):**

```bash
cd HW7/src
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ../bin/bootstrap ./lambda
```

**Package Lambda zip for Terraform / console upload:**

```bash
cd HW7/bin
zip lambda.zip bootstrap
```

Point your Terraform `aws_lambda_function` at `lambda.zip` (or upload it manually via the AWS console) and subscribe it to the SNS topic from `sns_topic_arn`.


