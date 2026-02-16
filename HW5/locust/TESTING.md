# Load Testing

Each test has its own file:

| File                    | Purpose                          |
|-------------------------|----------------------------------|
| locust_baseline.py      | Light load, verify it works      |
| locust_stress.py        | HttpUser, max pressure           |
| locust_stress_fasthttp.py | FastHttpUser, same load – compare |
| locust_realistic.py     | Read-heavy (90% GET), catalog    |

## Using Docker

1. Edit `.env`: set `LOCUST_FILE` (e.g. `locust_stress.py`) and `LOCUST_HOST` (e.g. `http://host.docker.internal:8080` for local, `https://your-alb-url` for AWS).
2. Run `docker compose up`
3. Open http://localhost:8089
4. Set users and spawn rate in the UI
5. Start test, take screenshots for documentation

## Example users / spawn rate (512MB, 0.25 vCPU)

baseline - 50 users 2 rampup 1 worker
stress - 30000 users 1000 rampup 4 workers (failure)
stress - 5000 users 100 rampup 4 workers
fast-stress - 5000 users 100 rampup 4 workers
realistic - 1400 users 50 rampup 4 workers
