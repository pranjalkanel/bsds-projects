#!/usr/bin/env python3
"""
Compare final_counts.json (MapReduce) vs local_counts.json (local).

Usage:
    python compare.py final_counts.json local_counts.json
"""
import json
import os
import sys

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))


def main():
    f1 = sys.argv[1] if len(sys.argv) > 1 else os.path.join(SCRIPT_DIR, "final_counts.json")
    f2 = sys.argv[2] if len(sys.argv) > 2 else os.path.join(SCRIPT_DIR, "local_counts.json")

    with open(f1) as f:
        mr = json.load(f)
    with open(f2) as f:
        local = json.load(f)

    all_keys = set(mr.keys()) | set(local.keys())
    only_mr = set(mr.keys()) - set(local.keys())
    only_local = set(local.keys()) - set(mr.keys())
    mismatched = {k for k in all_keys if mr.get(k) != local.get(k)}

    print(f"  {f1}: {len(mr)} unique words, {sum(mr.values())} total")
    print(f"  {f2}: {len(local)} unique words, {sum(local.values())} total")
    print()

    if not only_mr and not only_local and not mismatched:
        print("  MATCH - both files are identical.")
    else:
        if only_mr:
            print(f"  Words only in {f1} ({len(only_mr)}):")
            for w in sorted(only_mr):
                print(f"    {w}: {mr[w]}")
        if only_local:
            print(f"  Words only in {f2} ({len(only_local)}):")
            for w in sorted(only_local):
                print(f"    {w}: {local[w]}")
        if mismatched - only_mr - only_local:
            print(f"  Count mismatches ({len(mismatched - only_mr - only_local)}):")
            for w in sorted(mismatched - only_mr - only_local):
                print(f"    {w}: {mr[w]} vs {local[w]}")


if __name__ == "__main__":
    main()
