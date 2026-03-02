import random
from locust import HttpUser, task, between

QUERIES = ["alpha", "beta", "gamma", "delta", "epsilon",
           "electronics", "clothing", "home", "sports", "books",
           "product"]


class SearchUser(HttpUser):
    wait_time = between(0.2, 0.8)

    @task(8)
    def search_valid(self):
        """Normal search with a valid limit."""
        q = random.choice(QUERIES)
        limit = random.randint(1, 20)
        self.client.get(f"/products/search?q={q}&limit={limit}",
                        name="/products/search [valid]")

    @task(1)
    def search_no_limit(self):
        """Search without specifying limit (defaults to 20)."""
        q = random.choice(QUERIES)
        self.client.get(f"/products/search?q={q}",
                        name="/products/search [no limit]")

    @task(1)
    def search_invalid_limit(self):
        """Fail-fast: limit out of range should return 400 immediately."""
        q = random.choice(QUERIES)
        bad_limit = random.choice([-1, 0, 25, 50, 100])
        with self.client.get(
            f"/products/search?q={q}&limit={bad_limit}",
            name="/products/search [invalid limit]",
            catch_response=True,
        ) as resp:
            if resp.status_code == 400:
                resp.success()
            else:
                resp.failure(f"Expected 400, got {resp.status_code}")

    @task(1)
    def circuit_status(self):
        """Check circuit breaker state."""
        self.client.get("/circuit/status", name="/circuit/status")
