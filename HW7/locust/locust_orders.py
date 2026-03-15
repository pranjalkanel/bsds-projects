from locust import HttpUser, task, between
import random
import uuid
import time


def make_order():
    return {
        "order_id": str(uuid.uuid4()),
        "customer_id": random.randint(1, 100000),
        "status": "pending",
        "items": [
            {
                "sku": f"SKU-{random.randint(1, 1000)}",
                "quantity": random.randint(1, 5),
                "price": round(random.uniform(10, 200), 2),
            }
        ],
        "created_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    }


class SyncOrderUser(HttpUser):
    wait_time = between(0.1, 0.5)

    @task
    def create_order_sync(self):
        self.client.post("/orders/sync", json=make_order())


class AsyncOrderUser(HttpUser):
    wait_time = between(0.1, 0.5)

    @task
    def create_order_async(self):
        self.client.post("/orders/async", json=make_order())

