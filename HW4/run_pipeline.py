#!/usr/bin/env python3
"""
Orchestrator script - drives the MapReduce word count pipeline
and optionally runs the single-machine counter for comparison.

Usage (local with docker-compose):
    python run_pipeline.py --bucket <S3_BUCKET> --key <S3_KEY>

Usage (ECS with public IPs, 3 mapper instances):
    python run_pipeline.py \
        --bucket <S3_BUCKET> --key <S3_KEY> \
        --splitter-url http://<SPLITTER_IP>:8080 \
        --mapper-urls http://<MAPPER1_IP>:8080 http://<MAPPER2_IP>:8080 http://<MAPPER3_IP>:8080 \
        --reducer-url http://<REDUCER_IP>:8080

With single-machine comparison:
    python run_pipeline.py \
        --bucket <S3_BUCKET> --key <S3_KEY> \
        --single-url http://<SINGLE_IP>:8080 \
        ...

First upload your text file to S3:
    aws s3 cp test_input.txt s3://<bucket>/test_input.txt
    aws s3 cp shakespeare-hamlet.txt s3://<bucket>/shakespeare-hamlet.txt
"""
import argparse
import time
from concurrent.futures import ThreadPoolExecutor, as_completed
import requests


def run_mapreduce(args):
    """Run the distributed MapReduce pipeline."""
    print("=" * 62)
    print("  DISTRIBUTED MAPREDUCE")
    print("=" * 62)
    print(f"  Bucket:   {args.bucket}")
    print(f"  Key:      {args.key}")
    print(f"  Chunks:   {args.chunks}")
    print(f"  Mappers:  {len(args.mapper_urls)} instance(s)")
    for i, url in enumerate(args.mapper_urls):
        print(f"            [{i}] {url}")
    print()

    # ---- Step 1: Split ----
    print("[1/3] SPLITTING...")
    t0 = time.time()
    resp = requests.get(
        f"{args.splitter_url}/split",
        params={"bucket": args.bucket, "key": args.key, "chunks": args.chunks},
        timeout=120,
    )
    resp.raise_for_status()
    split_result = resp.json()
    t_split = time.time() - t0

    chunk_keys = split_result["chunk_keys"]
    print(f"  Split into {len(chunk_keys)} chunks in {t_split:.4f}s")
    for ck in chunk_keys:
        print(f"    - {ck}")

    # ---- Step 2: Map (one chunk per mapper instance, IN PARALLEL) ----
    print("\n[2/3] MAPPING (parallel)...")
    mapper_urls = args.mapper_urls
    print(f"  Using {len(mapper_urls)} mapper instance(s)")

    def send_map_request(i, ck):
        mapper_url = mapper_urls[i % len(mapper_urls)]
        print(f"  Sending {ck} -> mapper @ {mapper_url}")
        resp = requests.get(
            f"{mapper_url}/map",
            params={"bucket": args.bucket, "key": ck},
            timeout=300,
        )
        resp.raise_for_status()
        return resp.json()

    t0 = time.time()
    map_keys = [None] * len(chunk_keys)
    with ThreadPoolExecutor(max_workers=len(chunk_keys)) as executor:
        futures = {
            executor.submit(send_map_request, i, ck): i
            for i, ck in enumerate(chunk_keys)
        }
        for future in as_completed(futures):
            i = futures[future]
            map_result = future.result()
            map_keys[i] = map_result["output_key"]
            print(f"    -> {map_result['output_key']} "
                  f"({map_result['unique_words']} unique, {map_result['total_words']} total)")
    t_map = time.time() - t0
    print(f"  Mapping completed in {t_map:.4f}s")

    # ---- Step 3: Reduce ----
    print("\n[3/3] REDUCING...")
    t0 = time.time()
    keys_param = ",".join(map_keys)
    resp = requests.get(
        f"{args.reducer_url}/reduce",
        params={"bucket": args.bucket, "keys": keys_param},
        timeout=120,
    )
    resp.raise_for_status()
    reduce_result = resp.json()
    t_reduce = time.time() - t0

    print(f"  Reduced to {reduce_result['output_key']}")
    print(f"  {reduce_result['unique_words']} unique words, "
          f"{reduce_result['total_words']} total words")
    print(f"  Reducing completed in {t_reduce:.4f}s")

    # ---- Summary ----
    total_time = t_split + t_map + t_reduce
    print()
    print(f"  Output:       s3://{args.bucket}/{reduce_result['output_key']}")
    print(f"  Split time:   {t_split:.4f}s")
    print(f"  Map time:     {t_map:.4f}s")
    print(f"  Reduce time:  {t_reduce:.4f}s")
    print(f"  Total time:   {total_time:.4f}s")
    print()
    print("  Top 10 words:")
    for word, count in reduce_result["top_10"].items():
        print(f"    {word:20s} {count}")

    return {
        "split": t_split,
        "map": t_map,
        "reduce": t_reduce,
        "total": total_time,
        "unique_words": reduce_result["unique_words"],
        "total_words": reduce_result["total_words"],
    }


def run_single(args):
    """Run the single-machine counter."""
    print("=" * 62)
    print("  SINGLE-MACHINE COUNTER")
    print("=" * 62)
    print(f"  Bucket:  {args.bucket}")
    print(f"  Key:     {args.key}")
    print(f"  URL:     {args.single_url}")
    print()

    print("[1/1] COUNTING...")
    t0 = time.time()
    resp = requests.get(
        f"{args.single_url}/count",
        params={"bucket": args.bucket, "key": args.key},
        timeout=300,
    )
    resp.raise_for_status()
    result = resp.json()
    t_total = time.time() - t0

    timing = result["timing"]
    print(f"  Read:    {timing['read']}s")
    print(f"  Count:   {timing['count']}s")
    print(f"  Write:   {timing['write']}s")
    print(f"  Total:   {timing['total']}s  (end-to-end: {t_total:.4f}s)")
    print(f"  {result['unique_words']} unique words, {result['total_words']} total words")
    print()
    print(f"  Output:  s3://{args.bucket}/{result['output_key']}")
    print()
    print("  Top 10 words:")
    for word, count in result["top_10"].items():
        print(f"    {word:20s} {count}")

    return {
        "read": timing["read"],
        "count": timing["count"],
        "write": timing["write"],
        "total": timing["total"],
        "total_e2e": t_total,
        "unique_words": result["unique_words"],
        "total_words": result["total_words"],
    }


def print_comparison(mr, single):
    """Print side-by-side timing comparison."""
    print()
    print("=" * 62)
    print("  COMPARISON: MapReduce vs Single-Machine")
    print("=" * 62)
    print(f"  {'':20s} {'MapReduce':>12} {'Single':>12}")
    print(f"  {'-'*20} {'-'*12} {'-'*12}")
    print(f"  {'Split / Read':<20} {mr['split']:>11.4f}s {single['read']:>11.4f}s")
    print(f"  {'Map / Count':<20} {mr['map']:>11.4f}s {single['count']:>11.4f}s")
    print(f"  {'Reduce / Write':<20} {mr['reduce']:>11.4f}s {single['write']:>11.4f}s")
    print(f"  {'-'*20} {'-'*12} {'-'*12}")
    print(f"  {'TOTAL':<20} {mr['total']:>11.4f}s {single['total']:>11.4f}s")
    print()

    if single["total"] > 0 and mr["total"] > 0:
        ratio = single["total"] / mr["total"]
        if ratio > 1:
            print(f"  MapReduce is {ratio:.2f}x faster than single-machine")
        else:
            print(f"  Single-machine is {1/ratio:.2f}x faster than MapReduce")

    print()
    if mr["total_words"] == single["total_words"]:
        print("  Word counts MATCH")
    else:
        print(f"  WARNING: Word counts DIFFER! MR={mr['total_words']}, Single={single['total_words']}")

    print()
    print("  Download results:")
    print("    aws s3 cp s3://<bucket>/output/final_counts.json final_counts.json")
    print("    aws s3 cp s3://<bucket>/output/single_counts.json single_counts.json")


def main():
    parser = argparse.ArgumentParser(description="MapReduce Word Count Orchestrator")
    parser.add_argument("--bucket", required=True, help="S3 bucket name")
    parser.add_argument("--key", required=True, help="S3 key of the input text file")
    parser.add_argument("--chunks", type=int, default=3, help="Number of chunks (default: 3)")
    parser.add_argument("--splitter-url", default="http://localhost:8081", help="Splitter service URL")
    parser.add_argument("--mapper-urls", nargs="+", default=["http://localhost:8082"],
                        help="Mapper service URLs (one per instance)")
    parser.add_argument("--reducer-url", default="http://localhost:8083", help="Reducer service URL")
    parser.add_argument("--single-url", default=None,
                        help="Single-machine counter URL (if provided, runs comparison)")
    args = parser.parse_args()

    # Run MapReduce
    mr_result = run_mapreduce(args)

    # Run single-machine if URL provided
    single_result = None
    if args.single_url:
        print()
        single_result = run_single(args)
        print_comparison(mr_result, single_result)
    else:
        print()
        print("  Tip: add --single-url http://<IP>:8080 to compare against single-machine")


if __name__ == "__main__":
    main()
