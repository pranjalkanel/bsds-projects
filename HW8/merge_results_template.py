#!/usr/bin/env python3
"""Merge MySQL and DynamoDB test results into combined_results.json for HW8 Step III.

This is a template utility you can run once mysql_test_results.json is available.
"""

from __future__ import annotations

import argparse
import json
import math
from collections import Counter, defaultdict
from pathlib import Path
from typing import Any

REQUIRED_FIELDS = {
    "operation": str,
    "response_time": (int, float),
    "success": bool,
    "status_code": int,
    "timestamp": str,
}

REQUIRED_OP_COUNTS = {
    "create_cart": 50,
    "add_items": 50,
    "get_cart": 50,
}


def percentile(values: list[float], p: float) -> float:
    if not values:
        return 0.0
    values = sorted(values)
    if len(values) == 1:
        return values[0]
    pos = (len(values) - 1) * (p / 100.0)
    lo = math.floor(pos)
    hi = math.ceil(pos)
    if lo == hi:
        return values[lo]
    return values[lo] + (values[hi] - values[lo]) * (pos - lo)


def validate_record(record: dict[str, Any], idx: int, source: str) -> None:
    for field, expected_type in REQUIRED_FIELDS.items():
        if field not in record:
            raise ValueError(f"{source}[{idx}] missing required field: {field}")
        if not isinstance(record[field], expected_type):
            raise ValueError(
                f"{source}[{idx}] field {field} has invalid type: "
                f"expected {expected_type}, got {type(record[field])}"
            )


def load_results(path: Path, source: str, strict_counts: bool) -> list[dict[str, Any]]:
    if not path.exists():
        raise FileNotFoundError(
            f"{source} file not found: {path}. "
            f"Create it first (expected 150 records: 50 create_cart, 50 add_items, 50 get_cart)."
        )

    with path.open("r", encoding="utf-8") as f:
        data = json.load(f)

    if not isinstance(data, list):
        raise ValueError(f"{source} must be a JSON array; found {type(data).__name__}")

    for idx, record in enumerate(data):
        if not isinstance(record, dict):
            raise ValueError(f"{source}[{idx}] must be an object")
        validate_record(record, idx, source)

    if strict_counts:
        op_counts = Counter(str(r["operation"]) for r in data)
        if len(data) != 150:
            raise ValueError(f"{source} must contain exactly 150 records, found {len(data)}")

        for operation, expected_count in REQUIRED_OP_COUNTS.items():
            actual_count = op_counts.get(operation, 0)
            if actual_count != expected_count:
                raise ValueError(
                    f"{source} must contain {expected_count} records for {operation}, found {actual_count}"
                )

    return data


def summarize(records: list[dict[str, Any]]) -> dict[str, Any]:
    by_db: dict[str, list[dict[str, Any]]] = defaultdict(list)
    by_db_op: dict[tuple[str, str], list[dict[str, Any]]] = defaultdict(list)

    for record in records:
        db = str(record["database"])
        op = str(record["operation"])
        by_db[db].append(record)
        by_db_op[(db, op)].append(record)

    db_summary = {}
    for db, rows in by_db.items():
        latencies = [float(r["response_time"]) for r in rows]
        successes = sum(1 for r in rows if r["success"])
        db_summary[db] = {
            "total_operations": len(rows),
            "success_rate": round((successes / len(rows)) * 100.0, 3) if rows else 0.0,
            "avg_response_time_ms": round(sum(latencies) / len(latencies), 3) if latencies else 0.0,
            "p50_response_time_ms": round(percentile(latencies, 50), 3) if latencies else 0.0,
            "p95_response_time_ms": round(percentile(latencies, 95), 3) if latencies else 0.0,
            "p99_response_time_ms": round(percentile(latencies, 99), 3) if latencies else 0.0,
        }

    by_operation_summary = {}
    for (db, op), rows in by_db_op.items():
        latencies = [float(r["response_time"]) for r in rows]
        by_operation_summary.setdefault(db, {})[op] = {
            "count": len(rows),
            "avg_response_time_ms": round(sum(latencies) / len(latencies), 3) if latencies else 0.0,
        }

    return {
        "database_metrics": db_summary,
        "operation_metrics": by_operation_summary,
    }


def build_markdown_report(summary: dict[str, Any]) -> str:
    db_metrics = summary["database_metrics"]
    op_metrics = summary["operation_metrics"]

    mysql = db_metrics.get("mysql", {})
    dynamodb = db_metrics.get("dynamodb", {})

    lines: list[str] = []
    lines.append("# HW8 Combined Results Summary")
    lines.append("")
    lines.append("## Performance Comparison Table")
    lines.append("")
    lines.append("| Metric | MySQL | DynamoDB |")
    lines.append("|---|---:|---:|")
    lines.append(f"| Avg Response Time (ms) | {mysql.get('avg_response_time_ms', 'N/A')} | {dynamodb.get('avg_response_time_ms', 'N/A')} |")
    lines.append(f"| P50 Response Time (ms) | {mysql.get('p50_response_time_ms', 'N/A')} | {dynamodb.get('p50_response_time_ms', 'N/A')} |")
    lines.append(f"| P95 Response Time (ms) | {mysql.get('p95_response_time_ms', 'N/A')} | {dynamodb.get('p95_response_time_ms', 'N/A')} |")
    lines.append(f"| P99 Response Time (ms) | {mysql.get('p99_response_time_ms', 'N/A')} | {dynamodb.get('p99_response_time_ms', 'N/A')} |")
    lines.append(f"| Success Rate (%) | {mysql.get('success_rate', 'N/A')} | {dynamodb.get('success_rate', 'N/A')} |")
    lines.append(f"| Total Operations | {mysql.get('total_operations', 'N/A')} | {dynamodb.get('total_operations', 'N/A')} |")
    lines.append("")

    lines.append("## Operation-Specific Breakdown")
    lines.append("")
    lines.append("| Operation | MySQL Avg (ms) | DynamoDB Avg (ms) |")
    lines.append("|---|---:|---:|")
    for operation in ["create_cart", "add_items", "get_cart"]:
        mysql_val = op_metrics.get("mysql", {}).get(operation, {}).get("avg_response_time_ms", "N/A")
        dynamo_val = op_metrics.get("dynamodb", {}).get(operation, {}).get("avg_response_time_ms", "N/A")
        lines.append(f"| {operation.upper()} | {mysql_val} | {dynamo_val} |")

    lines.append("")
    return "\n".join(lines)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description="Merge mysql_test_results.json and dynamodb_test_results.json")
    parser.add_argument(
        "--mysql",
        default="HW8/mysql_test_results.json",
        help="Path to MySQL test results JSON array",
    )
    parser.add_argument(
        "--dynamodb",
        default="HW8/dynamodb_test_results.json",
        help="Path to DynamoDB test results JSON array",
    )
    parser.add_argument(
        "--output",
        default="HW8/combined_results.json",
        help="Output path for merged JSON array",
    )
    parser.add_argument(
        "--summary-output",
        default="HW8/combined_summary.md",
        help="Output path for markdown summary table",
    )
    parser.add_argument(
        "--no-strict-counts",
        action="store_true",
        help="Disable strict 150-operation and 50/50/50 validation checks",
    )
    return parser.parse_args()


def main() -> None:
    args = parse_args()
    strict_counts = not args.no_strict_counts

    mysql_rows = load_results(Path(args.mysql), "mysql", strict_counts)
    dynamodb_rows = load_results(Path(args.dynamodb), "dynamodb", strict_counts)

    combined: list[dict[str, Any]] = []
    combined.extend({**row, "database": "mysql"} for row in mysql_rows)
    combined.extend({**row, "database": "dynamodb"} for row in dynamodb_rows)

    output_path = Path(args.output)
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(json.dumps(combined, indent=2), encoding="utf-8")

    summary = summarize(combined)
    summary_md = build_markdown_report(summary)

    summary_path = Path(args.summary_output)
    summary_path.parent.mkdir(parents=True, exist_ok=True)
    summary_path.write_text(summary_md, encoding="utf-8")

    print(f"Wrote merged records: {len(combined)} -> {output_path}")
    print(f"Wrote summary markdown -> {summary_path}")
    print(json.dumps(summary, indent=2))


if __name__ == "__main__":
    main()
