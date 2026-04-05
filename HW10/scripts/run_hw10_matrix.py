#!/usr/bin/env python3
from __future__ import annotations

import json
import math
import os
import shutil
import subprocess
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import matplotlib.pyplot as plt
import pandas as pd
import requests


ROOT = Path(__file__).resolve().parents[1]
TERRAFORM_DIR = ROOT / "terraform"
LOCUST_DIR = ROOT / "locust"
LOCUST_RESULTS_DIR = LOCUST_DIR / "results"
SCREENSHOTS_DIR = ROOT / "screenshots"
UNIT_TEST_DIR = SCREENSHOTS_DIR / "unit-tests"

AWS_REGION = os.getenv("AWS_REGION", "us-east-1")
SERVICE_NAME = os.getenv("SERVICE_NAME", "CS6650L2-hw10-kv")
USERS = int(os.getenv("HW10_LOCUST_USERS", "20"))
SPAWN_RATE = int(os.getenv("HW10_LOCUST_SPAWN_RATE", "5"))
RUN_TIME_SECONDS = int(os.getenv("HW10_LOCUST_RUNTIME_SECONDS", "75"))
NUM_KEYS = int(os.getenv("HW10_NUM_KEYS", "20"))
HEALTH_TIMEOUT_SECONDS = int(os.getenv("HW10_HEALTH_TIMEOUT_SECONDS", "240"))
PRESEED_SETTLE_SECONDS = float(os.getenv("HW10_PRESEED_SETTLE_SECONDS", "3.0"))
PRESEED_REQUEST_TIMEOUT_SECONDS = float(os.getenv("HW10_PRESEED_REQUEST_TIMEOUT_SECONDS", "10.0"))
PRESEED_MAX_ATTEMPTS = int(os.getenv("HW10_PRESEED_MAX_ATTEMPTS", "4"))
PRESEED_RETRY_DELAY_SECONDS = float(os.getenv("HW10_PRESEED_RETRY_DELAY_SECONDS", "2.0"))
ONLY_CONFIG = os.getenv("HW10_ONLY_CONFIG", "").strip()


@dataclass(frozen=True)
class DeploymentConfig:
    label: str
    deployment_mode: str
    w: int
    r: int
    node_names: list[str]


CONFIGS = [
    DeploymentConfig("leader-w5r1", "leader-follower", 5, 1, ["leader", "follower1", "follower2", "follower3", "follower4"]),
    DeploymentConfig("leader-w1r5", "leader-follower", 1, 5, ["leader", "follower1", "follower2", "follower3", "follower4"]),
    DeploymentConfig("leader-w3r3", "leader-follower", 3, 3, ["leader", "follower1", "follower2", "follower3", "follower4"]),
    DeploymentConfig("leaderless-w5r1", "leaderless", 5, 1, ["node1", "node2", "node3", "node4", "node5"]),
]

RATIOS = [(1, 99), (10, 90), (50, 50), (90, 10)]


def run(
    cmd: list[str],
    cwd: Path | None = None,
    capture: bool = False,
    env: dict[str, str] | None = None,
    allowed_exit_codes: tuple[int, ...] = (0,),
) -> str:
    printable = " ".join(cmd)
    print(f"\n$ {printable}", flush=True)
    result = subprocess.run(
        cmd,
        cwd=cwd,
        env=env,
        text=True,
        capture_output=capture,
        check=False,
    )
    if result.returncode not in allowed_exit_codes:
        if capture:
            sys.stderr.write(result.stdout)
            sys.stderr.write(result.stderr)
        raise RuntimeError(f"command failed ({result.returncode}): {printable}")
    if capture:
        return result.stdout
    return ""


def write_text(path: Path, content: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8")


def terraform_apply(config: DeploymentConfig) -> dict[str, Any]:
    run(
        [
            "terraform",
            f"-chdir={TERRAFORM_DIR}",
            "apply",
            "-auto-approve",
            f"-var=deployment_mode={config.deployment_mode}",
            f"-var=w={config.w}",
            f"-var=r={config.r}",
        ]
    )
    output = run(["terraform", f"-chdir={TERRAFORM_DIR}", "output", "-json"], capture=True)
    return json.loads(output)


def wait_for_services(cluster_name: str, service_names: list[str]) -> None:
    run(
        [
            "aws",
            "ecs",
            "wait",
            "services-stable",
            "--region",
            AWS_REGION,
            "--cluster",
            cluster_name,
            "--services",
            *service_names,
        ]
    )

    deadline = time.time() + HEALTH_TIMEOUT_SECONDS
    while time.time() < deadline:
        raw = run(
            [
                "aws",
                "ecs",
                "describe-services",
                "--region",
                AWS_REGION,
                "--cluster",
                cluster_name,
                "--services",
                *service_names,
                "--output",
                "json",
            ],
            capture=True,
        )
        data = json.loads(raw)
        services = data.get("services", [])
        if services and all(service_ready(svc) for svc in services):
            return
        time.sleep(10)
    raise TimeoutError("timed out waiting for ECS services to stabilize")


def service_ready(service: dict[str, Any]) -> bool:
    if service.get("runningCount") != service.get("desiredCount") or service.get("desiredCount") != 1:
        return False
    if service.get("pendingCount", 0) != 0:
        return False
    deployments = service.get("deployments", [])
    primary = [dep for dep in deployments if dep.get("status") == "PRIMARY"]
    active_non_primary = [
        dep
        for dep in deployments
        if dep.get("status") != "PRIMARY" and dep.get("runningCount", 0) > 0
    ]
    if len(primary) != 1:
        return False
    primary_dep = primary[0]
    if primary_dep.get("rolloutState") != "COMPLETED":
        return False
    if primary_dep.get("runningCount") != service.get("desiredCount"):
        return False
    if active_non_primary:
        return False
    return True


def node_public_ips(cluster_name: str, service_names: list[str]) -> dict[str, str]:
    enis: dict[str, str] = {}
    for service_name in service_names:
        service_raw = run(
            [
                "aws",
                "ecs",
                "describe-services",
                "--region",
                AWS_REGION,
                "--cluster",
                cluster_name,
                "--services",
                service_name,
                "--output",
                "json",
            ],
            capture=True,
        )
        services = json.loads(service_raw).get("services", [])
        if not services:
            raise RuntimeError(f"no ECS service found for {service_name}")
        service = services[0]
        current_task_definition = service.get("taskDefinition")
        if not current_task_definition:
            raise RuntimeError(f"missing task definition for {service_name}")

        task_arns_raw = run(
            [
                "aws",
                "ecs",
                "list-tasks",
                "--region",
                AWS_REGION,
                "--cluster",
                cluster_name,
                "--service-name",
                service_name,
                "--output",
                "json",
            ],
            capture=True,
        )
        task_arns = json.loads(task_arns_raw).get("taskArns", [])
        if not task_arns:
            raise RuntimeError(f"no running task found for {service_name}")

        tasks_raw = run(
            [
                "aws",
                "ecs",
                "describe-tasks",
                "--region",
                AWS_REGION,
                "--cluster",
                cluster_name,
                "--tasks",
                *task_arns,
                "--output",
                "json",
            ],
            capture=True,
        )
        tasks = json.loads(tasks_raw).get("tasks", [])
        if not tasks:
            raise RuntimeError(f"no task details found for {service_name}")

        matching_tasks = [
            task
            for task in tasks
            if task.get("taskDefinitionArn") == current_task_definition
            and task.get("lastStatus") == "RUNNING"
        ]
        if not matching_tasks:
            raise RuntimeError(f"no running task on current task definition for {service_name}")
        matching_tasks.sort(key=lambda task: task.get("startedAt", ""))
        attachment = matching_tasks[-1]["attachments"][0]
        details = {item["name"]: item["value"] for item in attachment.get("details", [])}
        eni = details.get("networkInterfaceId")
        if not eni:
            raise RuntimeError(f"missing network interface for {service_name}")
        enis[service_name] = eni

    eni_raw = run(
        [
            "aws",
            "ec2",
            "describe-network-interfaces",
            "--region",
            AWS_REGION,
            "--network-interface-ids",
            *enis.values(),
            "--output",
            "json",
        ],
        capture=True,
    )
    interfaces = json.loads(eni_raw).get("NetworkInterfaces", [])
    by_eni = {
        iface["NetworkInterfaceId"]: iface.get("Association", {}).get("PublicIp", "")
        for iface in interfaces
    }
    return {service_name: by_eni[eni] for service_name, eni in enis.items()}


def expected_mode_for_node(config: DeploymentConfig, node_name: str) -> str:
    if config.deployment_mode == "leaderless":
        return "leaderless"
    return "leader" if node_name == "leader" else "follower"


def wait_for_http_health(config: DeploymentConfig, node_urls: dict[str, str]) -> None:
    deadline = time.time() + HEALTH_TIMEOUT_SECONDS
    while time.time() < deadline:
        bad_nodes: list[str] = []
        for name, url in node_urls.items():
            try:
                resp = requests.get(f"{url}/health", timeout=4)
                if resp.status_code != 200:
                    bad_nodes.append(name)
                    continue
                payload = resp.json()
                if payload.get("node_id") != name:
                    bad_nodes.append(name)
                    continue
                if payload.get("mode") != expected_mode_for_node(config, name):
                    bad_nodes.append(name)
                    continue
                if int(payload.get("w", -1)) != config.w or int(payload.get("r", -1)) != config.r:
                    bad_nodes.append(name)
            except Exception:
                bad_nodes.append(name)
        if not bad_nodes:
            return
        print(f"waiting for direct node health: unhealthy={bad_nodes}", flush=True)
        time.sleep(6)
    raise TimeoutError("timed out waiting for node health endpoints")


def preseed_keys(config: DeploymentConfig, leader_url: str, all_urls: list[str]) -> None:
    session = requests.Session()
    seed_targets = [leader_url] if config.deployment_mode == "leader-follower" else all_urls
    seed_epoch = int(time.time() * 1000)

    for i in range(NUM_KEYS):
        target = seed_targets[i % len(seed_targets)]
        payload = {
            "key": f"key-{i}",
            "value": f"seed-{config.label}-{seed_epoch}-{i}",
        }
        last_error: str | None = None
        for attempt in range(1, PRESEED_MAX_ATTEMPTS + 1):
            try:
                response = session.post(
                    f"{target}/set",
                    json=payload,
                    timeout=PRESEED_REQUEST_TIMEOUT_SECONDS,
                )
                if response.status_code == 201:
                    break
                last_error = (
                    f"status={response.status_code} body={response.text[:200]}"
                )
            except requests.RequestException as exc:
                last_error = str(exc)

            if attempt < PRESEED_MAX_ATTEMPTS:
                time.sleep(PRESEED_RETRY_DELAY_SECONDS)
        else:
            raise RuntimeError(
                f"failed to preseed key {payload['key']} via {target} after "
                f"{PRESEED_MAX_ATTEMPTS} attempts: {last_error}"
            )

    if PRESEED_SETTLE_SECONDS > 0:
        time.sleep(PRESEED_SETTLE_SECONDS)


def safe_ratio_label(write_pct: int, read_pct: int) -> str:
    return f"{write_pct}w{read_pct}r"


def clean_temp_results(run_key: str) -> Path:
    tmp_dir = LOCUST_RESULTS_DIR / run_key
    if tmp_dir.exists():
        shutil.rmtree(tmp_dir)
    tmp_dir.mkdir(parents=True, exist_ok=True)
    return tmp_dir


def run_locust(
    config: DeploymentConfig,
    write_pct: int,
    read_pct: int,
    leader_url: str,
    follower_urls: list[str],
    all_urls: list[str],
    temp_dir: Path,
) -> None:
    env = os.environ.copy()
    env.update(
        {
            "LEADER_URL": leader_url,
            "FOLLOWER_URLS": ",".join(follower_urls),
            "MODE": config.deployment_mode,
            "WRITE_WEIGHT": str(write_pct),
            "READ_WEIGHT": str(read_pct),
            "NUM_KEYS": str(NUM_KEYS),
            "METRICS_CSV": str(temp_dir / "metrics.csv"),
        }
    )
    run(
        [
            "python3",
            "-m",
            "locust",
            "-f",
            str(LOCUST_DIR / "locust_kv.py"),
            "--headless",
            "--only-summary",
            "-u",
            str(USERS),
            "-r",
            str(SPAWN_RATE),
            "--run-time",
            f"{RUN_TIME_SECONDS}s",
            "--csv",
            str(temp_dir / "locust"),
            "--csv-full-history",
            "--html",
            str(temp_dir / "locust_report.html"),
            "--host",
            leader_url if config.deployment_mode == "leader-follower" else all_urls[0],
        ],
        cwd=ROOT,
        env=env,
        allowed_exit_codes=(0, 1),
    )


def copy_raw_results(temp_dir: Path, target_dir: Path) -> tuple[list[Path], list[Path]]:
    raw_dir = target_dir / "raw"
    raw_dir.mkdir(parents=True, exist_ok=True)
    copied_csvs: list[Path] = []
    copied_jsons: list[Path] = []
    for source in sorted(temp_dir.glob("metrics*.csv")):
        dest = raw_dir / source.name
        shutil.copy2(source, dest)
        copied_csvs.append(dest)
    for source in sorted(temp_dir.glob("metrics*.json")):
        dest = raw_dir / source.name
        shutil.copy2(source, dest)
        copied_jsons.append(dest)
    for source in sorted(temp_dir.glob("locust*")):
        dest = raw_dir / source.name
        shutil.copy2(source, dest)
    return copied_csvs, copied_jsons


def summarize_metrics(csv_paths: list[Path], summary_paths: list[Path], target_dir: Path, meta: dict[str, Any]) -> dict[str, Any]:
    frames = [pd.read_csv(path) for path in csv_paths]
    df = pd.concat(frames, ignore_index=True) if frames else pd.DataFrame()
    if df.empty:
        raise RuntimeError(f"no metrics rows found in {target_dir}")

    read_df = df[(df["op"] == "read") & (df["success"] == 1)]
    write_df = df[(df["op"] == "write") & (df["success"] == 1)]

    stale_reads = 0
    for path in summary_paths:
        payload = json.loads(path.read_text(encoding="utf-8"))
        stale_reads += int(payload.get("stale_reads", 0))

    intervals = pd.concat(
        [
            df["gap_ms_read_after_write"].dropna(),
            df["gap_ms_write_after_read"].dropna(),
        ],
        ignore_index=True,
    )
    intervals = pd.to_numeric(intervals, errors="coerce").dropna()
    df["latency_ms"] = pd.to_numeric(df["latency_ms"], errors="coerce")

    summary = {
        **meta,
        "total_requests": int(len(df)),
        "successful_reads": int(len(read_df)),
        "successful_writes": int(len(write_df)),
        "stale_reads": int(stale_reads),
        "stale_read_rate_pct": round((stale_reads / len(read_df) * 100.0), 3) if len(read_df) else 0.0,
        "read_p50_ms": percentile(read_df["latency_ms"], 50),
        "read_p95_ms": percentile(read_df["latency_ms"], 95),
        "read_p99_ms": percentile(read_df["latency_ms"], 99),
        "write_p50_ms": percentile(write_df["latency_ms"], 50),
        "write_p95_ms": percentile(write_df["latency_ms"], 95),
        "write_p99_ms": percentile(write_df["latency_ms"], 99),
        "interval_p50_ms": percentile(intervals, 50),
        "interval_p95_ms": percentile(intervals, 95),
        "interval_p99_ms": percentile(intervals, 99),
    }
    write_text(target_dir / "summary.json", json.dumps(summary, indent=2))
    write_text(target_dir / "summary.txt", "\n".join(f"{k}: {v}" for k, v in summary.items()) + "\n")

    plot_latency(read_df["latency_ms"], "Read latency distribution", target_dir / "read_latency_distribution.png", "#1f77b4")
    plot_latency(write_df["latency_ms"], "Write latency distribution", target_dir / "write_latency_distribution.png", "#d62728")
    plot_intervals(df, target_dir / "same_key_interval_distribution.png")
    plot_api_latency_over_time(target_dir / "raw" / "locust_stats_history.csv", target_dir / "api_response_latency_over_time.png")
    return summary


def percentile(series: pd.Series, q: int) -> float | None:
    numeric = pd.to_numeric(series, errors="coerce").dropna()
    if numeric.empty:
        return None
    return round(float(numeric.quantile(q / 100.0)), 3)


def plot_latency(series: pd.Series, title: str, output_path: Path, color: str) -> None:
    numeric = pd.to_numeric(series, errors="coerce").dropna()
    fig, ax = plt.subplots(figsize=(10, 6))
    if numeric.empty:
        ax.text(0.5, 0.5, "No data", ha="center", va="center")
    else:
        bins = min(80, max(20, int(math.sqrt(len(numeric)))))
        ax.hist(numeric, bins=bins, color=color, alpha=0.85, log=True)
        ax.axvline(numeric.quantile(0.95), color="black", linestyle="--", linewidth=1, label="p95")
        ax.axvline(numeric.quantile(0.99), color="gray", linestyle=":", linewidth=1, label="p99")
        ax.legend()
    ax.set_title(title)
    ax.set_xlabel("Latency (ms)")
    ax.set_ylabel("Requests (log scale)")
    fig.tight_layout()
    fig.savefig(output_path, dpi=160)
    plt.close(fig)


def plot_intervals(df: pd.DataFrame, output_path: Path) -> None:
    read_after_write = pd.to_numeric(df["gap_ms_read_after_write"], errors="coerce").dropna()
    write_after_read = pd.to_numeric(df["gap_ms_write_after_read"], errors="coerce").dropna()

    fig, ax = plt.subplots(figsize=(10, 6))
    if read_after_write.empty and write_after_read.empty:
        ax.text(0.5, 0.5, "No data", ha="center", va="center")
    else:
        if not read_after_write.empty:
            ax.hist(read_after_write, bins=60, alpha=0.6, label="read after write", log=True, color="#2ca02c")
        if not write_after_read.empty:
            ax.hist(write_after_read, bins=60, alpha=0.6, label="write after read", log=True, color="#ff7f0e")
        ax.legend()
    ax.set_title("Same-key read/write interval distribution")
    ax.set_xlabel("Interval (ms)")
    ax.set_ylabel("Occurrences (log scale)")
    fig.tight_layout()
    fig.savefig(output_path, dpi=160)
    plt.close(fig)


def plot_api_latency_over_time(history_path: Path, output_path: Path) -> None:
    fig, ax = plt.subplots(figsize=(10, 6))
    if not history_path.exists():
        ax.text(0.5, 0.5, "No Locust history CSV found", ha="center", va="center")
    else:
        hist = pd.read_csv(history_path)
        if hist.empty:
            ax.text(0.5, 0.5, "No Locust history data", ha="center", va="center")
        else:
            name_col = "Name" if "Name" in hist.columns else None
            series = hist
            if name_col:
                aggregated = hist[hist[name_col].astype(str).isin(["Aggregated", "Total"])]
                if not aggregated.empty:
                    series = aggregated

            y_col = None
            for candidate in ["Total Average Response Time", "Average Response Time", "Avg Response Time"]:
                if candidate in series.columns:
                    y_col = candidate
                    break
            x_col = "Timestamp" if "Timestamp" in series.columns else None

            if y_col is None:
                ax.text(0.5, 0.5, "No response-time columns in Locust history", ha="center", va="center")
            else:
                y = pd.to_numeric(series[y_col], errors="coerce").dropna()
                if y.empty:
                    ax.text(0.5, 0.5, "No numeric response-time values", ha="center", va="center")
                else:
                    if x_col:
                        x = pd.to_datetime(series.loc[y.index, x_col], errors="coerce")
                        ax.plot(x, y, color="#9467bd", linewidth=1.5)
                        ax.set_xlabel("Time")
                    else:
                        ax.plot(range(len(y)), y, color="#9467bd", linewidth=1.5)
                        ax.set_xlabel("Sample index")
                    ax.set_ylabel("Response time (ms)")
    ax.set_title("API response latency over time (Locust)")
    ax.grid(alpha=0.25)
    fig.tight_layout()
    fig.savefig(output_path, dpi=160)
    plt.close(fig)


def run_unit_tests() -> None:
    UNIT_TEST_DIR.mkdir(parents=True, exist_ok=True)
    output = run(["go", "test", "-v", "-timeout", "120s", "./..."], cwd=ROOT / "src", capture=True)
    write_text(UNIT_TEST_DIR / "go_test_output.txt", output)


def main() -> None:
    SCREENSHOTS_DIR.mkdir(parents=True, exist_ok=True)
    run_unit_tests()

    selected_configs = CONFIGS
    if ONLY_CONFIG:
        selected_configs = [c for c in CONFIGS if c.label == ONLY_CONFIG]
        if not selected_configs:
            raise RuntimeError(f"unknown HW10_ONLY_CONFIG={ONLY_CONFIG!r}")

    all_summaries: list[dict[str, Any]] = []
    for config in selected_configs:
        outputs = terraform_apply(config)
        cluster_name = outputs["ecs_cluster_name"]["value"]
        alb_dns = outputs["alb_dns_name"]["value"]

        service_names = [f"{SERVICE_NAME}-{node_name}" for node_name in config.node_names]
        wait_for_services(cluster_name, service_names)
        public_ips_by_service = node_public_ips(cluster_name, service_names)

        node_urls = {
            node_name: f"http://{public_ips_by_service[f'{SERVICE_NAME}-{node_name}']}:8080"
            for node_name in config.node_names
        }
        wait_for_http_health(config, node_urls)

        config_dir = SCREENSHOTS_DIR / config.label
        config_dir.mkdir(parents=True, exist_ok=True)
        write_text(config_dir / "endpoints.json", json.dumps({"alb_dns": alb_dns, "node_urls": node_urls}, indent=2))

        leader_url = node_urls["leader"] if config.deployment_mode == "leader-follower" else node_urls[config.node_names[0]]
        follower_urls = [node_urls[name] for name in config.node_names if name != "leader"] if config.deployment_mode == "leader-follower" else [node_urls[name] for name in config.node_names[1:]]
        all_urls = [node_urls[name] for name in config.node_names]

        for write_pct, read_pct in RATIOS:
            ratio_dir = config_dir / safe_ratio_label(write_pct, read_pct)
            ratio_dir.mkdir(parents=True, exist_ok=True)
            preseed_keys(config, leader_url, all_urls)
            temp_dir = clean_temp_results(f"{config.label}_{safe_ratio_label(write_pct, read_pct)}")
            run_locust(config, write_pct, read_pct, leader_url, follower_urls, all_urls, temp_dir)
            csv_paths, json_paths = copy_raw_results(temp_dir, ratio_dir)
            summary = summarize_metrics(
                csv_paths,
                json_paths,
                ratio_dir,
                {
                    "config": config.label,
                    "deployment_mode": config.deployment_mode,
                    "w": config.w,
                    "r": config.r,
                    "write_pct": write_pct,
                    "read_pct": read_pct,
                    "alb_dns": alb_dns,
                    "users": USERS,
                    "spawn_rate": SPAWN_RATE,
                    "run_time_seconds": RUN_TIME_SECONDS,
                    "num_keys": NUM_KEYS,
                },
            )
            all_summaries.append(summary)

    pd.DataFrame(all_summaries).to_csv(SCREENSHOTS_DIR / "summary.csv", index=False)
    write_text(SCREENSHOTS_DIR / "summary.json", json.dumps(all_summaries, indent=2))


if __name__ == "__main__":
    main()
