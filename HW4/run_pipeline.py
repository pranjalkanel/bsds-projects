#!/usr/bin/env python3
"""
Orchestrator script - drives the MapReduce word count pipeline.

Usage (local with docker-compose):
    python run_pipeline.py --bucket <S3_BUCKET> --key <S3_KEY>

Usage (ECS with public IPs, 3 mapper instances):
    python run_pipeline.py \
        --bucket <S3_BUCKET> --key <S3_KEY> \
        --splitter-url http://<SPLITTER_IP>:8080 \
        --mapper-urls http://<MAPPER1_IP>:8080 http://<MAPPER2_IP>:8080 http://<MAPPER3_IP>:8080 \
        --reducer-url http://<REDUCER_IP>:8080

First upload your text file to S3:
    aws s3 cp test_input.txt s3://<bucket>/test_input.txt
    aws s3 cp shakespeare-hamlet.txt s3://<bucket>/shakespeare-hamlet.txt
"""
import argparse
import time
import requests


def main():
    parser = argparse.ArgumentParser(description="MapReduce Word Count Orchestrator")
    parser.add_argument("--bucket", required=True, help="S3 bucket name")
    parser.add_argument("--key", required=True, help="S3 key of the input text file")
    parser.add_argument("--chunks", type=int, default=3, help="Number of chunks (default: 3)")
    parser.add_argument("--splitter-url", default="http://localhost:8081", help="Splitter service URL")
    parser.add_argument("--mapper-urls", nargs="+", default=["http://localhost:8082"],
                        help="Mapper service URLs (one per instance, e.g. --mapper-urls http://IP1:8080 http://IP2:8080 http://IP3:8080)")
    parser.add_argument("--reducer-url", default="http://localhost:8083", help="Reducer service URL")
    args = parser.parse_args()

    print("=" * 62)
    print("  MapReduce Word Count Pipeline")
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

    # ---- Step 2: Map (one chunk per mapper instance) ----
    print("\n[2/3] MAPPING...")
    mapper_urls = args.mapper_urls
    print(f"  Using {len(mapper_urls)} mapper instance(s)")
    t0 = time.time()
    map_keys = []
    for i, ck in enumerate(chunk_keys):
        mapper_url = mapper_urls[i % len(mapper_urls)]
        print(f"  Sending {ck} -> mapper @ {mapper_url}")
        resp = requests.get(
            f"{mapper_url}/map",
            params={"bucket": args.bucket, "key": ck},
            timeout=120,
        )
        resp.raise_for_status()
        map_result = resp.json()
        map_keys.append(map_result["output_key"])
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
    print("=" * 62)
    print("  RESULTS")
    print("=" * 62)
    print(f"  Output:       s3://{args.bucket}/{reduce_result['output_key']}")
    print(f"  Split time:   {t_split:.4f}s")
    print(f"  Map time:     {t_map:.4f}s")
    print(f"  Reduce time:  {t_reduce:.4f}s")
    print(f"  Total time:   {total_time:.4f}s")
    print()
    print("  Top 10 words:")
    for word, count in reduce_result["top_10"].items():
        print(f"    {word:20s} {count}")
    print()
    print(f"  Download result:")
    print(f"    aws s3 cp s3://{args.bucket}/{reduce_result['output_key']} final_counts.json")


if __name__ == "__main__":
    main()
