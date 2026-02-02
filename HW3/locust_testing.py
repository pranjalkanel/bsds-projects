import time
from locust import HttpUser, task, between


POST_DATA = {
    "id": "4",
    "title": "The Modern Sound of Betty Carter",
    "artist": "Betty Carter",
    "price": 49.99
}
HEADERS = {
    "Content-Type": "application/json"
}

class TestAlbumsUser(HttpUser):
    wait_time = between(0.1, 0.5)

    @task(3)
    def get_albums(self):
        self.client.get("/albums")

    @task(1)
    def post_album(self):
        self.client.post("/albums", json=POST_DATA, headers=HEADERS)
            