"""Locust load test for product search API."""
from locust import FastHttpUser, task, constant

# Different name/category to hit the search API (cycled in order)
SEARCH_QUERIES = ["Electronics", "Alpha", "Clothing"]


class SearchProductUser(FastHttpUser):
    wait_time = constant(0)  # minimal wait = max request rate to stress CPU

    def on_start(self):
        self._query_idx = 0

    @task
    def search_products(self):
        q = SEARCH_QUERIES[self._query_idx % len(SEARCH_QUERIES)]
        self._query_idx += 1
        self.client.get(f"/products/search?q={q}")
