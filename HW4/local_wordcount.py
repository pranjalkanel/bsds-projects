#!/usr/bin/env python3
"""
Local word count baseline - simple for-loop, no AWS.

Usage:
    python local_wordcount.py shakespeare-hamlet.txt
    python local_wordcount.py test_input.txt
"""
import os
import re
import json
import time

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))


def main():

    # filepath = os.path.join(SCRIPT_DIR, 'test_input.txt')
    filepath = os.path.join(SCRIPT_DIR, 'shakespeare-hamlet-1.txt')

    # Read file
    t0 = time.time()
    with open(filepath, "r") as f:
        text = f.read()
    t_read = time.time() - t0

    # Count words
    t0 = time.time()
    words = re.findall(r"[a-zA-Z']+", text.lower())
    counts = {}
    for word in words:
        word = word.strip("'")
        if word:
            counts[word] = counts.get(word, 0) + 1
    t_count = time.time() - t0

    # Sort by count descending
    sorted_counts = dict(sorted(counts.items(), key=lambda x: x[1], reverse=True))

    # Save result
    t0 = time.time()
    with open(os.path.join(SCRIPT_DIR, "local_counts.json"), "w") as f:
        json.dump(sorted_counts, f, indent=2)
    t_write = time.time() - t0

    total = t_read + t_count + t_write

    print(f"Read:    {t_read:.4f}s")
    print(f"Count:   {t_count:.4f}s")
    print(f"Write:   {t_write:.4f}s")
    print(f"Total:   {total:.4f}s")
    print(f"Unique:  {len(sorted_counts)}")
    print(f"Total:   {sum(sorted_counts.values())} words")
    print()
    print("Top 10:")
    for word, cnt in list(sorted_counts.items())[:10]:
        print(f"  {word:20s} {cnt}")
    print()
    print("Saved to local_counts.json")


if __name__ == "__main__":
    main()
