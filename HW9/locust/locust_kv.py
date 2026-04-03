"""
KV store load test for HW9 distributed databases.

Supports configurable read/write ratios, stale-read detection via
client-side version tracking, and clustered same-key access patterns.

Environment variables
---------------------
LEADER_URL     Leader endpoint for writes in leader-follower mode
               (default: http://host.docker.internal:8080)
FOLLOWER_URLS  Comma-separated follower endpoints
               (default: ports 8081-8084 on host.docker.internal)
MODE           "leader-follower" or "leaderless"
WRITE_WEIGHT   Relative weight for write tasks  (default 50)
READ_WEIGHT    Relative weight for read tasks   (default 50)
NUM_KEYS       Size of the key pool             (default 20)
"""

import os
import random
import threading
import time

import requests as _requests
from locust import User, task, between, events

LEADER_URL = os.getenv("LEADER_URL", "http://host.docker.internal:8080")
_follower_raw = os.getenv(
    "FOLLOWER_URLS",
    "http://host.docker.internal:8081,"
    "http://host.docker.internal:8082,"
    "http://host.docker.internal:8083,"
    "http://host.docker.internal:8084",
)
FOLLOWER_URLS = [u.strip() for u in _follower_raw.split(",") if u.strip()]
ALL_URLS = [LEADER_URL] + FOLLOWER_URLS

MODE = os.getenv("MODE", "leader-follower")
WRITE_WEIGHT = int(os.getenv("WRITE_WEIGHT", "50"))
READ_WEIGHT = int(os.getenv("READ_WEIGHT", "50"))
NUM_KEYS = int(os.getenv("NUM_KEYS", "20"))

_versions: dict[str, int] = {}
_ver_lock = threading.Lock()
_stale_count = 0
_stale_lock = threading.Lock()


@events.quitting.add_listener
def _report_stale(environment, **_kw):
    print(f"\n=== Stale Reads Summary ===\nTotal stale reads: {_stale_count}\n")


class KVUser(User):
    """Generates clustered same-key reads and writes."""

    wait_time = between(0.01, 0.05)

    def on_start(self):
        self.keys = [f"key-{i}" for i in range(NUM_KEYS)]
        self.hot_key = random.choice(self.keys)
        self.ops = 0
        self.session = _requests.Session()

    def _pick_key(self):
        self.ops += 1
        if self.ops > random.randint(3, 8):
            self.hot_key = random.choice(self.keys)
            self.ops = 0
        return self.hot_key

    def _fire(self, method, name, url, **kwargs):
        start = time.time()
        exc = None
        resp = None
        try:
            resp = self.session.request(method, url, **kwargs)
        except Exception as e:
            exc = e
        elapsed = (time.time() - start) * 1000
        events.request.fire(
            request_type=method,
            name=name,
            response_time=elapsed,
            response_length=len(resp.content) if resp is not None else 0,
            response=resp,
            context={},
            exception=exc if exc else (None if resp and resp.ok else Exception(getattr(resp, "status_code", "?"))),
        )
        return resp

    @task(WRITE_WEIGHT)
    def write_key(self):
        key = self._pick_key()
        value = f"v-{time.time_ns()}"

        target = random.choice(ALL_URLS) if MODE == "leaderless" else LEADER_URL
        resp = self._fire("POST", "/set", f"{target}/set", json={"key": key, "value": value})

        if resp is not None and resp.status_code == 201:
            data = resp.json()
            with _ver_lock:
                _versions[key] = max(_versions.get(key, 0), data.get("version", 0))

    @task(READ_WEIGHT)
    def read_key(self):
        global _stale_count
        key = self._pick_key()
        target = random.choice(ALL_URLS)
        resp = self._fire("GET", "/get/:key", f"{target}/get/{key}")

        if resp is not None and resp.status_code == 200:
            version = resp.json().get("version", 0)
            with _ver_lock:
                expected = _versions.get(key, 0)
            if version < expected:
                with _stale_lock:
                    _stale_count += 1
