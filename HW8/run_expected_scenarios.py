#!/usr/bin/env python3
"""Run HW8 DynamoDB expected testing scenarios and summarize results."""

from __future__ import annotations

import argparse
import concurrent.futures
import datetime as dt
import json
import math
import time
from collections import Counter, defaultdict
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import requests


@dataclass
class RequestResult:
    """One API call outcome: operation name, HTTP status, pass/fail vs expectation, latency, time."""

    operation: str
    status_code: int
    success: bool
    response_time_ms: float
    timestamp: str


def utc_now() -> str:
    """Return current UTC time as an ISO-8601 string with Z suffix for logs and JSON."""
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def percentile(values: list[float], p: float) -> float:
    """Linear-interpolated p-th percentile (0–100) of a list of numbers; used for latency summaries."""
    if not values:
        return 0.0
    if len(values) == 1:
        return values[0]
    values = sorted(values)
    pos = (len(values) - 1) * (p / 100.0)
    lower = math.floor(pos)
    upper = math.ceil(pos)
    if lower == upper:
        return values[lower]
    return values[lower] + (values[upper] - values[lower]) * (pos - lower)


def send_request(
    session: requests.Session,
    method: str,
    url: str,
    operation: str,
    expected_status: int,
    json_payload: dict[str, Any] | None = None,
    timeout_seconds: float = 10.0,
) -> tuple[RequestResult, requests.Response | None]:
    """Perform one HTTP request, record latency, and mark success when status matches expected_status."""
    start = time.perf_counter()
    status_code = 0
    response: requests.Response | None = None
    success = False
    try:
        response = session.request(method=method, url=url, json=json_payload, timeout=timeout_seconds)
        status_code = response.status_code
        success = status_code == expected_status
    except requests.RequestException:
        success = False
    elapsed = (time.perf_counter() - start) * 1000.0
    return (
        RequestResult(
            operation=operation,
            status_code=status_code,
            success=success,
            response_time_ms=round(elapsed, 3),
            timestamp=utc_now(),
        ),
        response,
    )


def create_cart(session: requests.Session, base_url: str, customer_id: int, timeout: float) -> tuple[RequestResult, int | None]:
    """POST a new shopping cart; return the request result and parsed shopping_cart_id on 201."""
    result, response = send_request(
        session=session,
        method="POST",
        url=f"{base_url}/shopping-carts",
        operation="create_cart",
        expected_status=201,
        json_payload={"customer_id": customer_id},
        timeout_seconds=timeout,
    )
    cart_id = None
    if response is not None and response.status_code == 201:
        try:
            payload = response.json()
            maybe_id = payload.get("shopping_cart_id")
            if isinstance(maybe_id, int) and maybe_id > 0:
                cart_id = maybe_id
        except (ValueError, TypeError):
            cart_id = None
    return result, cart_id


def add_item(
    session: requests.Session,
    base_url: str,
    cart_id: int,
    product_id: int,
    quantity: int,
    timeout: float,
) -> RequestResult:
    """POST a line item to an existing cart; success means HTTP 204."""
    result, _ = send_request(
        session=session,
        method="POST",
        url=f"{base_url}/shopping-carts/{cart_id}/items",
        operation="add_items",
        expected_status=204,
        json_payload={"product_id": product_id, "quantity": quantity},
        timeout_seconds=timeout,
    )
    return result


def get_cart(session: requests.Session, base_url: str, cart_id: int, timeout: float) -> tuple[RequestResult, dict[str, Any] | None]:
    """GET cart by id; return the request result and JSON body on 200 for downstream checks."""
    result, response = send_request(
        session=session,
        method="GET",
        url=f"{base_url}/shopping-carts/{cart_id}",
        operation="get_cart",
        expected_status=200,
        timeout_seconds=timeout,
    )
    payload = None
    if response is not None and response.status_code == 200:
        try:
            payload = response.json()
        except ValueError:
            payload = None
    return result, payload


def summarize_results(results: list[RequestResult]) -> dict[str, Any]:
    """Aggregate success counts, overall and per-operation latency stats (avg, p50, p95, p99)."""
    latencies = [r.response_time_ms for r in results]
    success_count = sum(1 for r in results if r.success)
    by_op = defaultdict(list)
    by_op_success = Counter()
    by_op_total = Counter()

    for r in results:
        by_op[r.operation].append(r.response_time_ms)
        by_op_total[r.operation] += 1
        if r.success:
            by_op_success[r.operation] += 1

    op_summary = {}
    for op, vals in by_op.items():
        op_summary[op] = {
            "count": by_op_total[op],
            "success_count": by_op_success[op],
            "success_rate": round((by_op_success[op] / by_op_total[op]) * 100.0, 2) if by_op_total[op] else 0.0,
            "avg_ms": round(sum(vals) / len(vals), 3) if vals else 0.0,
            "p50_ms": round(percentile(vals, 50), 3) if vals else 0.0,
            "p95_ms": round(percentile(vals, 95), 3) if vals else 0.0,
            "p99_ms": round(percentile(vals, 99), 3) if vals else 0.0,
        }

    return {
        "total_requests": len(results),
        "success_count": success_count,
        "success_rate": round((success_count / len(results)) * 100.0, 2) if results else 0.0,
        "avg_ms": round(sum(latencies) / len(latencies), 3) if latencies else 0.0,
        "p50_ms": round(percentile(latencies, 50), 3) if latencies else 0.0,
        "p95_ms": round(percentile(latencies, 95), 3) if latencies else 0.0,
        "p99_ms": round(percentile(latencies, 99), 3) if latencies else 0.0,
        "by_operation": op_summary,
    }


def run_consistency_create_then_get(base_url: str, trials: int, timeout: float) -> dict[str, Any]:
    """Detect read-your-writes gaps: after each create, GET the same cart immediately and count failures."""
    records: list[RequestResult] = []
    misses = 0

    with requests.Session() as session:
        session.headers.update({"Content-Type": "application/json"})
        for i in range(trials):
            create_result, cart_id = create_cart(session, base_url, customer_id=200000 + i, timeout=timeout)
            records.append(create_result)
            if cart_id is None:
                misses += 1
                continue

            get_result, _ = get_cart(session, base_url, cart_id=cart_id, timeout=timeout)
            records.append(get_result)
            if not get_result.success:
                misses += 1

    return {
        "scenario": "create_then_immediate_get",
        "trials": trials,
        "read_miss_count": misses,
        "read_miss_rate": round((misses / trials) * 100.0, 2) if trials else 0.0,
        "summary": summarize_results(records),
    }


def run_consistency_add_then_get(base_url: str, trials: int, timeout: float) -> dict[str, Any]:
    """After add-item, GET immediately and verify the response body contains the expected product and quantity."""
    records: list[RequestResult] = []
    mismatches = 0

    with requests.Session() as session:
        session.headers.update({"Content-Type": "application/json"})
        for i in range(trials):
            create_result, cart_id = create_cart(session, base_url, customer_id=300000 + i, timeout=timeout)
            records.append(create_result)
            if cart_id is None:
                mismatches += 1
                continue

            product_id = 100000 + i
            quantity = (i % 7) + 1
            add_result = add_item(session, base_url, cart_id, product_id, quantity, timeout)
            records.append(add_result)

            get_result, payload = get_cart(session, base_url, cart_id, timeout)
            records.append(get_result)

            if not add_result.success or not get_result.success or payload is None:
                mismatches += 1
                continue

            items = payload.get("items", [])
            found = any(item.get("product_id") == product_id and item.get("quantity") == quantity for item in items)
            if not found:
                mismatches += 1

    return {
        "scenario": "add_then_immediate_get",
        "trials": trials,
        "verification_mismatch_count": mismatches,
        "verification_mismatch_rate": round((mismatches / trials) * 100.0, 2) if trials else 0.0,
        "summary": summarize_results(records),
    }


def run_rapid_same_cart_updates(base_url: str, updates: int, workers: int, timeout: float) -> dict[str, Any]:
    """Stress one cart with concurrent adds from many threads, then GET once and report final item count."""
    records: list[RequestResult] = []

    with requests.Session() as setup_session:
        setup_session.headers.update({"Content-Type": "application/json"})
        create_result, cart_id = create_cart(setup_session, base_url, customer_id=999001, timeout=timeout)
        records.append(create_result)
        if cart_id is None:
            return {
                "scenario": "rapid_updates_same_cart",
                "updates_requested": updates,
                "workers": workers,
                "error": "failed to create baseline cart",
                "summary": summarize_results(records),
            }

    def one_update(n: int) -> RequestResult:
        """Worker: add a distinct product/quantity to the shared cart in its own session."""
        with requests.Session() as session:
            session.headers.update({"Content-Type": "application/json"})
            return add_item(
                session=session,
                base_url=base_url,
                cart_id=cart_id,
                product_id=500000 + n,
                quantity=(n % 9) + 1,
                timeout=timeout,
            )

    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as executor:
        futures = [executor.submit(one_update, i) for i in range(updates)]
        for future in concurrent.futures.as_completed(futures):
            records.append(future.result())

    with requests.Session() as verify_session:
        verify_session.headers.update({"Content-Type": "application/json"})
        get_result, payload = get_cart(verify_session, base_url, cart_id, timeout)
        records.append(get_result)

    observed_items = len(payload.get("items", [])) if payload else 0

    return {
        "scenario": "rapid_updates_same_cart",
        "cart_id": cart_id,
        "updates_requested": updates,
        "workers": workers,
        "observed_item_count_after_updates": observed_items,
        "summary": summarize_results(records),
    }


def run_concurrent_sessions(base_url: str, users: int, workers: int, timeout: float) -> dict[str, Any]:
    """Simulate many independent users in parallel, each creating a cart, adding an item, and reading it back."""
    records: list[RequestResult] = []

    def one_user(user_idx: int) -> list[RequestResult]:
        """Worker: full mini-session (create → add → get) for one synthetic customer id."""
        user_records: list[RequestResult] = []
        with requests.Session() as session:
            session.headers.update({"Content-Type": "application/json"})
            create_result, cart_id = create_cart(session, base_url, customer_id=700000 + user_idx, timeout=timeout)
            user_records.append(create_result)
            if cart_id is None:
                return user_records

            user_records.append(add_item(
                session=session,
                base_url=base_url,
                cart_id=cart_id,
                product_id=900000 + user_idx,
                quantity=(user_idx % 5) + 1,
                timeout=timeout,
            ))
            get_result, _ = get_cart(session, base_url, cart_id, timeout)
            user_records.append(get_result)
        return user_records

    with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as executor:
        futures = [executor.submit(one_user, i) for i in range(users)]
        for future in concurrent.futures.as_completed(futures):
            records.extend(future.result())

    return {
        "scenario": "concurrent_shopping_sessions",
        "concurrent_users": users,
        "worker_threads": workers,
        "summary": summarize_results(records),
    }


def parse_args() -> argparse.Namespace:
    """Parse CLI flags: API base URL, timeouts, scenario sizes, thread count, and output path."""
    parser = argparse.ArgumentParser(description="Run expected HW8 DynamoDB testing scenarios")
    parser.add_argument("--base-url", required=True, help="Base URL, e.g. http://<alb-dns>")
    parser.add_argument("--timeout", type=float, default=10.0, help="Request timeout seconds")
    parser.add_argument("--consistency-trials", type=int, default=100, help="Trials for consistency scenarios")
    parser.add_argument("--same-cart-updates", type=int, default=200, help="Concurrent updates against one cart")
    parser.add_argument("--concurrent-users", type=int, default=100, help="Concurrent shopping users")
    parser.add_argument("--workers", type=int, default=100, help="Thread pool size for concurrent scenarios")
    parser.add_argument("--output", default="HW8/dynamodb_expected_scenarios_results.json", help="Output JSON path")
    return parser.parse_args()


def main() -> None:
    """Run all four scenarios, write combined JSON, and print a one-line summary per scenario."""
    args = parse_args()
    base_url = args.base_url.rstrip("/")

    started = time.time()

    create_get = run_consistency_create_then_get(base_url, args.consistency_trials, args.timeout)
    add_get = run_consistency_add_then_get(base_url, args.consistency_trials, args.timeout)
    same_cart = run_rapid_same_cart_updates(base_url, args.same_cart_updates, args.workers, args.timeout)
    concurrent_users = run_concurrent_sessions(base_url, args.concurrent_users, args.workers, args.timeout)

    payload = {
        "generated_at": utc_now(),
        "base_url": base_url,
        "config": {
            "timeout": args.timeout,
            "consistency_trials": args.consistency_trials,
            "same_cart_updates": args.same_cart_updates,
            "concurrent_users": args.concurrent_users,
            "workers": args.workers,
        },
        "scenarios": {
            "create_then_immediate_get": create_get,
            "add_then_immediate_get": add_get,
            "rapid_updates_same_cart": same_cart,
            "concurrent_shopping_sessions": concurrent_users,
        },
        "total_elapsed_seconds": round(time.time() - started, 3),
    }

    out_path = Path(args.output)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(json.dumps(payload, indent=2), encoding="utf-8")

    print(f"Wrote scenario results to {out_path}")
    for key, value in payload["scenarios"].items():
        summary = value.get("summary", {})
        print(
            f"{key}: requests={summary.get('total_requests', 0)} "
            f"success_rate={summary.get('success_rate', 0)}% p95={summary.get('p95_ms', 0)}ms"
        )


if __name__ == "__main__":
    main()
