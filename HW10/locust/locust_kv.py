"""
KV store load test (replication homework).

- Configurable read/write ratios (WRITE_WEIGHT / READ_WEIGHT).
- Stale-read detection via client-side version tracking.
- Hot-key pattern for local-in-time reads/writes.
- Per-request CSV metrics for report graphs:
    latency, stale flag, gaps between read/write on the same key.

Environment variables
---------------------
LEADER_URL, FOLLOWER_URLS, MODE, WRITE_WEIGHT, READ_WEIGHT, NUM_KEYS — as before.

METRICS_CSV   Base path for CSV output (default: locust_metrics.csv).
              In distributed mode, rows go to metrics.<worker_tag>.csv
              (one file per Locust worker process) to avoid corrupt writes.

Distributed runs: sum stale_reads across locust_summary_*.json files, or
concatenate all metrics_*.csv for histograms.
"""

from __future__ import annotations

import csv
import json
import os
import random
import threading
import time
from typing import Any

import requests as _requests
from locust import User, between, events, task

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
METRICS_CSV_BASE = os.getenv("METRICS_CSV", "locust_metrics.csv")

_versions: dict[str, int] = {}
_ver_lock = threading.Lock()
_stale_count = 0
_stale_lock = threading.Lock()
_last_write_target: dict[str, str] = {}

# Monotonic times for read/write gap metrics on the same key (per process).
_last_write_mono: dict[str, float] = {}
_last_read_mono: dict[str, float] = {}
_gap_lock = threading.Lock()

_csv_lock = threading.Lock()
_csv_initialized = False
_metrics_path: str | None = None


def _runner_tag(environment: Any) -> str:
    runner = getattr(environment, "runner", None)
    if runner is None:
        return str(os.getpid())
    wid = getattr(runner, "worker_id", None)
    if wid:
        return str(wid).replace("/", "_").replace("\\", "_")
    return str(os.getpid())


def _resolve_metrics_path(environment: Any) -> str:
    global _metrics_path
    if _metrics_path is not None:
        return _metrics_path
    base = METRICS_CSV_BASE
    root, ext = os.path.splitext(base)
    if not ext:
        ext = ".csv"
        root = base
    tag = _runner_tag(environment)
    _metrics_path = f"{root}_{tag}{ext}"
    return _metrics_path


def _append_metrics_row(environment: Any, row: dict[str, Any]) -> None:
    global _csv_initialized
    path = _resolve_metrics_path(environment)
    os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
    fieldnames = [
        "ts_unix",
        "op",
        "key",
        "latency_ms",
        "success",
        "stale",
        "counts_toward_stale",
        "expected_version",
        "observed_version",
        "last_write_target",
        "gap_ms_read_after_write",
        "gap_ms_write_after_read",
        "target_host",
    ]
    with _csv_lock:
        write_header = not _csv_initialized and not (os.path.exists(path) and os.path.getsize(path) > 0)
        if not _csv_initialized:
            _csv_initialized = True
        with open(path, "a", newline="", encoding="utf-8") as f:
            w = csv.DictWriter(f, fieldnames=fieldnames, extrasaction="ignore")
            if write_header:
                w.writeheader()
            w.writerow(row)
            f.flush()


@events.quitting.add_listener
def _on_quitting(environment: Any, **_kw: Any) -> None:
    global _stale_count
    print(f"\n=== Stale Reads (this process) ===\nTotal stale reads: {_stale_count}\n")
    tag = _runner_tag(environment)
    root, _ = os.path.splitext(METRICS_CSV_BASE)
    summary_path = f"{root}_summary_{tag}.json"
    os.makedirs(os.path.dirname(summary_path) or ".", exist_ok=True)
    payload = {
        "stale_reads": _stale_count,
        "write_weight": WRITE_WEIGHT,
        "read_weight": READ_WEIGHT,
        "mode": MODE,
        "num_keys": NUM_KEYS,
        "metrics_csv": _metrics_path,
        "worker_tag": tag,
    }
    with open(summary_path, "w", encoding="utf-8") as f:
        json.dump(payload, f, indent=2)
    print(f"Wrote summary: {summary_path}")
    if _metrics_path:
        print(f"Request-level metrics: {_metrics_path}\n")


class KVUser(User):
    """Generates clustered same-key reads and writes."""

    wait_time = between(0.01, 0.05)

    def on_start(self) -> None:
        self.keys = [f"key-{i}" for i in range(NUM_KEYS)]
        self.hot_key = random.choice(self.keys)
        self.ops = 0
        self.session = _requests.Session()
        _resolve_metrics_path(self.environment)

    def _pick_key(self) -> str:
        self.ops += 1
        if self.ops > random.randint(3, 8):
            self.hot_key = random.choice(self.keys)
            self.ops = 0
        return self.hot_key

    def _fire(self, method: str, name: str, url: str, **kwargs: Any) -> _requests.Response | None:
        start = time.time()
        exc = None
        resp = None
        try:
            timeout = kwargs.pop("timeout", 2.5)
            resp = self.session.request(method, url, timeout=timeout, **kwargs)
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
            exception=exc
            if exc
            else (None if resp and resp.ok else Exception(getattr(resp, "status_code", "?"))),
        )
        return resp

    @task(WRITE_WEIGHT)
    def write_key(self) -> None:
        key = self._pick_key()
        value = f"v-{time.time_ns()}"
        target = random.choice(ALL_URLS) if MODE == "leaderless" else LEADER_URL

        url = f"{target}/set"
        gap_write_after_read = ""
        with _gap_lock:
            if key in _last_read_mono:
                gap_write_after_read = round((time.monotonic() - _last_read_mono[key]) * 1000, 3)

        t0 = time.monotonic()
        resp = self._fire("POST", "/set", url, json={"key": key, "value": value})
        latency_ms = (time.monotonic() - t0) * 1000

        with _gap_lock:
            if resp is not None and resp.ok and resp.status_code == 201:
                _last_write_mono[key] = time.monotonic()

        ok = resp is not None and resp.status_code == 201
        if ok:
            data = resp.json()
            with _ver_lock:
                _versions[key] = max(_versions.get(key, 0), data.get("version", 0))
                _last_write_target[key] = target

        _append_metrics_row(
            self.environment,
            {
                "ts_unix": round(time.time(), 6),
                "op": "write",
                "key": key,
                "latency_ms": round(latency_ms, 3),
                "success": 1 if ok else 0,
                "stale": "",
                "counts_toward_stale": "",
                "expected_version": _versions.get(key, ""),
                "observed_version": resp.json().get("version", "") if ok else "",
                "last_write_target": _last_write_target.get(key, ""),
                "gap_ms_read_after_write": "",
                "gap_ms_write_after_read": gap_write_after_read,
                "target_host": target,
            },
        )

    @task(READ_WEIGHT)
    def read_key(self) -> None:
        global _stale_count
        key = self._pick_key()
        target = random.choice(ALL_URLS)
        url = f"{target}/get/{key}"

        gap_read_after_write = ""
        with _gap_lock:
            if key in _last_write_mono:
                gap_read_after_write = round((time.monotonic() - _last_write_mono[key]) * 1000, 3)

        t0 = time.monotonic()
        resp = self._fire("GET", "/get/:key", url)
        latency_ms = (time.monotonic() - t0) * 1000

        stale = 0
        counts_toward_stale = 0
        observed_version = ""
        expected_version = ""
        last_write_target = ""
        if resp is not None and resp.status_code == 200:
            version = resp.json().get("version", 0)
            observed_version = version
            with _ver_lock:
                expected = _versions.get(key, 0)
                expected_version = expected
                last_write_target = _last_write_target.get(key, "")

            # Assignment metric: count stale reads only from followers or
            # from leaderless nodes that were not the write coordinator.
            if MODE == "leader-follower":
                counts_toward_stale = 1 if target != LEADER_URL else 0
            else:
                counts_toward_stale = 1 if last_write_target and target != last_write_target else 0

            if version < expected and counts_toward_stale:
                with _stale_lock:
                    _stale_count += 1
                stale = 1
            with _gap_lock:
                _last_read_mono[key] = time.monotonic()

        ok = resp is not None and resp.status_code == 200
        _append_metrics_row(
            self.environment,
            {
                "ts_unix": round(time.time(), 6),
                "op": "read",
                "key": key,
                "latency_ms": round(latency_ms, 3),
                "success": 1 if ok else 0,
                "stale": stale,
                "counts_toward_stale": counts_toward_stale,
                "expected_version": expected_version,
                "observed_version": observed_version,
                "last_write_target": last_write_target,
                "gap_ms_read_after_write": gap_read_after_write,
                "gap_ms_write_after_read": "",
                "target_host": target,
            },
        )
