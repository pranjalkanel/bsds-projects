"""Realistic - read-heavy (90% GET). Change -f in docker-compose to run this test."""
from locust import HttpUser, task, between

PRODUCT_IDS = [1, 2, 3, 4, 5]
HEADERS = {"Content-Type": "application/json"}


def make_product(pid: int) -> dict:
    return {
        "product_id": pid,
        "sku": f"SKU-{pid:06d}",
        "manufacturer": "Manufacturer 1",
        "category_id": pid % 20,
        "weight": 100,
        "some_other_id": pid,
    }


class RealisticUser(HttpUser):
    """Read-heavy - product catalogs are mostly reads (90% GET, 10% POST)."""
    wait_time = between(0.2, 0.8)

    def on_start(self):
        self._idx = 0
        for pid in PRODUCT_IDS:
            self.client.post(f"/products/{pid}/details", json=make_product(pid), headers=HEADERS)

    def _next_pid(self):
        pid = PRODUCT_IDS[self._idx % len(PRODUCT_IDS)]
        self._idx += 1
        return pid

    @task(9)
    def get_product(self):
        pid = self._next_pid()
        self.client.get(f"/products/{pid}")

    @task(1)
    def add_product_details(self):
        pid = self._next_pid()
        self.client.post(f"/products/{pid}/details", json=make_product(pid), headers=HEADERS)
