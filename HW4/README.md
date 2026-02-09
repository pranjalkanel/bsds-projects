# HW4 - Distributed Word Count with MapReduce on AWS ECS

## Architecture

```
                            ┌──────────────┐
   S3: input.txt  ────────► │   SPLITTER   │  (port 8080)
                            └──────┬───────┘
                                   │ splits file into N chunks, uploads to S3
                    ┌──────────────┼──────────────┐
                    ▼              ▼              ▼
              ┌──────────┐  ┌──────────┐  ┌──────────┐
              │ MAPPER 1 │  │ MAPPER 2 │  │ MAPPER 3 │  (port 8080 each)
              └────┬─────┘  └────┬─────┘  └────┬─────┘
                   │             │             │
                   │ each counts words, saves JSON to S3
                   └─────────────┼─────────────┘
                                 ▼
                          ┌──────────────┐
                          │   REDUCER    │  (port 8080)
                          └──────┬───────┘
                                 │ merges all counts, saves final JSON to S3
                                 ▼
                     S3: output/final_counts.json
```

**Three microservices**, each a Python Flask app served by Gunicorn:

| Service | Endpoint | Input | Output |
|---------|----------|-------|--------|
| Splitter | `GET /split?bucket=&key=&chunks=3` | S3 text file | N chunk keys in S3 |
| Mapper | `GET /map?bucket=&key=` | One S3 chunk | Word count JSON in S3 |
| Reducer | `GET /reduce?bucket=&keys=k1,k2,k3` | Mapper JSON keys | Aggregated JSON in S3 |

An **orchestrator script** (`run_pipeline.py`) calls the services in sequence and measures timing at each phase.

## Files

| File | Description |
|------|-------------|
| `splitter.py` | Splitter service |
| `mapper.py` | Mapper service |
| `reducer.py` | Reducer service |
| `local_wordcount.py` | Local single-machine baseline for comparison |
| `run_pipeline.py` | Orchestrator with timing + optional local comparison |
| `Dockerfile.splitter` | Docker image for splitter |
| `Dockerfile.mapper` | Docker image for mapper |
| `Dockerfile.reducer` | Docker image for reducer |
| `docker-compose.yml` | Run all 3 services locally |
| `requirements.txt` | Python dependencies |
| `test_input.txt` | Small test file (5 lines) |
| `shakespeare-hamlet.txt` | Full text of Hamlet |

## Quick Start (Local)

```bash
# 1. Export AWS credentials
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...
export AWS_SESSION_TOKEN=...     # if using temp creds

# 2. Upload input file to S3
aws s3 cp test_input.txt s3://YOUR_BUCKET/test_input.txt

# 3. Start all services
docker-compose up --build

# 4. Run the pipeline (in another terminal)
pip install requests boto3
python run_pipeline.py --bucket YOUR_BUCKET --key test_input.txt

# 5. Run with local baseline comparison
python run_pipeline.py --bucket YOUR_BUCKET --key shakespeare-hamlet.txt --compare
```

## Deploy to ECS

```bash
# Create ECR repos
aws ecr create-repository --repository-name mr-splitter --region us-east-1
aws ecr create-repository --repository-name mr-mapper --region us-east-1
aws ecr create-repository --repository-name mr-reducer --region us-east-1

# Login to ECR
ECR_BASE=<ACCOUNT_ID>.dkr.ecr.us-east-1.amazonaws.com
aws ecr get-login-password --region us-east-1 | docker login --username AWS --password-stdin $ECR_BASE

# Create a buildx builder for amd64 (one-time setup)
docker buildx create --name singlearch --platform linux/amd64

# Build & push (cross-compile for linux/amd64)
# NOTE: --builder singlearch avoids provenance attestation issues with ECR
docker buildx build --builder singlearch --platform linux/amd64 --push -f Dockerfile.splitter -t $ECR_BASE/mr-splitter:latest .
docker buildx build --builder singlearch --platform linux/amd64 --push -f Dockerfile.mapper   -t $ECR_BASE/mr-mapper:latest .
docker buildx build --builder singlearch --platform linux/amd64 --push -f Dockerfile.reducer  -t $ECR_BASE/mr-reducer:latest .
```

Then create ECS tasks/services for each image:

- 1 task from `mr-splitter`
- 3 tasks from `mr-mapper` (each gets its own public IP)
- 1 task from `mr-reducer`

Run the pipeline, passing all 3 mapper IPs:

```bash
python run_pipeline.py \
  --bucket YOUR_BUCKET --key shakespeare-hamlet.txt \
  --splitter-url http://SPLITTER_IP:8080 \
  --mapper-urls http://MAPPER1_IP:8080 http://MAPPER2_IP:8080 http://MAPPER3_IP:8080 \
  --reducer-url http://REDUCER_IP:8080 \
  --compare
```

Each chunk is sent to a different mapper instance (round-robin).

## Performance Comparison

The `--compare` flag runs a local single-machine word count alongside the distributed version and outputs a timing table:

```
  Phase                  MapReduce        Local    Speedup
  -------------------- ------------ ------------ ----------
  Split / Read             0.3421s      0.1200s
  Map / Count              0.8912s      0.0050s
  Reduce / Write           0.2103s      0.1100s
  -------------------- ------------ ------------ ----------
  TOTAL                    1.4436s      0.2350s     0.16x
```

For small files, local is faster (no network overhead). The distributed approach shines at scale when chunks are processed in parallel across machines.

## Verify Results

```bash
# Download both outputs
aws s3 cp s3://YOUR_BUCKET/output/final_counts.json final_counts.json
aws s3 cp s3://YOUR_BUCKET/output/local_counts.json local_counts.json

# Compare (should be identical)
diff <(jq -S . final_counts.json) <(jq -S . local_counts.json)
```
