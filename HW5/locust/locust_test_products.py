from locust import HttpUser, task, between

POST_DATA = {
    "product_id": 1,
    "sku": "1234567890",
    "manufacturer": "Manufacturer 1",
    "category_id": 1,
    "weight": 100,
    "some_other_id": 1
}
HEADERS = {
    "Content-Type": "application/json"
}

class TestProductsUser(HttpUser):
    wait_time = between(0.1, 0.5)

    @task(3)
    def get_product(self):
        self.client.get("/products/1")

    @task(1)
    def add_product_details(self):
        self.client.post("/products/1/details", json=POST_DATA, headers=HEADERS)