#!/usr/bin/env python3
"""Run required HW8 Step II shopping cart test sequence against a deployed base URL."""

from __future__ import annotations

import argparse
import datetime as dt
import json
import time
from collections import Counter
from pathlib import Path
from typing import Any

import requests

TOTAL_PER_OPERATION = 50


def utc_timestamp() -> str:
    return dt.datetime.now(dt.timezone.utc).isoformat().replace("+00:00", "Z")


def make_record(operation: str, response_time_ms: float, success: bool, status_code: int) -> dict[str, Any]:
    return {
        "operation": operation,
        "response_time": round(response_time_ms, 3),
        "success": success,
        "status_code": status_code,
        "timestamp": utc_timestamp(),
    }


def run_request(
    session: requests.Session,
    method: str,
    url: str,
    operation: str,
    expected_status: int,
    timeout_seconds: float,
    payload: dict[str, Any] | None = None,
) -> tuple[dict[str, Any], requests.Response | None]:
    start = time.perf_counter()
    status_code = 0
    response: requests.Response | None = None
    success = False

    try:
        response = session.request(method=method, url=url, json=payload, timeout=timeout_seconds)
        status_code = response.status_code
        success = status_code == expected_status
    except requests.RequestException:
        success = False

    elapsed_ms = (time.perf_counter() - start) * 1000.0
    return make_record(operation, elapsed_ms, success, status_code), response


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Run HW8 DynamoDB 150-operation API test")
    parser.add_argument(
        "--base-url",
        required=True,
        help="Base URL for deployed service, e.g. http://<alb-dns-name>",
    )
    parser.add_argument(
        "--output",
        default="dynamodb_test_results.json",
        help="Output path for JSON results (default: dynamodb_test_results.json)",
    )
    parser.add_argument(
        "--timeout",
        type=float,
        default=10.0,
        help="Request timeout in seconds (default: 10)",
    )
    return parser.parse_args()


def main() -> None:
    args = parse_args()
    base_url = args.base_url.rstrip("/")

    records: list[dict[str, Any]] = []
    cart_ids: list[int | None] = []

    with requests.Session() as session:
        session.headers.update({"Content-Type": "application/json"})

        # 1) 50 x create cart
        for i in range(TOTAL_PER_OPERATION):
            record, response = run_request(
                session=session,
                method="POST",
                url=f"{base_url}/shopping-carts",
                operation="create_cart",
                expected_status=201,
                timeout_seconds=args.timeout,
                payload={"customer_id": 100000 + i},
            )
            records.append(record)

            cart_id: int | None = None
            if response is not None and response.status_code == 201:
                try:
                    body = response.json()
                    maybe_id = body.get("shopping_cart_id")
                    if isinstance(maybe_id, int) and maybe_id > 0:
                        cart_id = maybe_id
                except (ValueError, TypeError):
                    cart_id = None
            cart_ids.append(cart_id)

        # 2) 50 x add items
        for i in range(TOTAL_PER_OPERATION):
            cart_id = cart_ids[i] if cart_ids[i] is not None else 1
            record, _ = run_request(
                session=session,
                method="POST",
                url=f"{base_url}/shopping-carts/{cart_id}/items",
                operation="add_items",
                expected_status=204,
                timeout_seconds=args.timeout,
                payload={"product_id": i + 1, "quantity": (i % 5) + 1},
            )
            records.append(record)

        # 3) 50 x get cart
        for i in range(TOTAL_PER_OPERATION):
            cart_id = cart_ids[i] if cart_ids[i] is not None else 1
            record, _ = run_request(
                session=session,
                method="GET",
                url=f"{base_url}/shopping-carts/{cart_id}",
                operation="get_cart",
                expected_status=200,
                timeout_seconds=args.timeout,
            )
            records.append(record)

    output_path = Path(args.output)
    output_path.write_text(json.dumps(records, indent=2), encoding="utf-8")

    operation_counts = Counter(record["operation"] for record in records)
    success_counts = Counter(record["operation"] for record in records if record["success"])

    print(f"Wrote {len(records)} records to {output_path}")
    print("Operation counts:")
    print(f"  create_cart: {operation_counts['create_cart']} (success: {success_counts['create_cart']})")
    print(f"  add_items:   {operation_counts['add_items']} (success: {success_counts['add_items']})")
    print(f"  get_cart:    {operation_counts['get_cart']} (success: {success_counts['get_cart']})")

    if (
        len(records) != TOTAL_PER_OPERATION * 3
        or operation_counts["create_cart"] != TOTAL_PER_OPERATION
        or operation_counts["add_items"] != TOTAL_PER_OPERATION
        or operation_counts["get_cart"] != TOTAL_PER_OPERATION
    ):
        raise SystemExit("Generated result set does not match required 150-operation spec")


if __name__ == "__main__":
    main()
