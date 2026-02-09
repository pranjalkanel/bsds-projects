"""
Single-machine word count service (baseline for AWS).
Same logic as local_wordcount.py but reads from S3 and exposes an HTTP endpoint.

GET /count?bucket=<bucket>&key=<key>
- Downloads text file from S3
- Counts all words in a single for-loop
- Saves result to S3 as output/single_counts.json
- Returns timing and top 10 words
"""
import os
import re
import json
import time
from flask import Flask, request, jsonify
import boto3

app = Flask(__name__)

S3_REGION = os.environ.get("AWS_REGION", "us-east-1")
s3 = boto3.client("s3", region_name=S3_REGION)


@app.route("/health", methods=["GET"])
def health():
    return jsonify({"status": "ok", "service": "single_counter"})


@app.route("/count", methods=["GET"])
def count():
    bucket = request.args.get("bucket")
    key = request.args.get("key")

    if not bucket or not key:
        return jsonify({"error": "Missing 'bucket' or 'key' parameter"}), 400

    try:
        # Read from S3
        t0 = time.time()
        response = s3.get_object(Bucket=bucket, Key=key)
        text = response["Body"].read().decode("utf-8")
        t_read = time.time() - t0

        # Count words (single for-loop)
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

        # Write result to S3
        t0 = time.time()
        output_key = "output/single_counts.json"
        s3.put_object(
            Bucket=bucket,
            Key=output_key,
            Body=json.dumps(sorted_counts, indent=2).encode("utf-8"),
            ContentType="application/json",
        )
        t_write = time.time() - t0

        total = t_read + t_count + t_write
        top_10 = dict(list(sorted_counts.items())[:10])

        return jsonify({
            "status": "success",
            "output_key": output_key,
            "unique_words": len(sorted_counts),
            "total_words": sum(sorted_counts.values()),
            "top_10": top_10,
            "timing": {
                "read": round(t_read, 4),
                "count": round(t_count, 4),
                "write": round(t_write, 4),
                "total": round(total, 4),
            },
        })

    except Exception as e:
        return jsonify({"error": str(e)}), 500


if __name__ == "__main__":
    port = int(os.environ.get("PORT", 8080))
    app.run(host="0.0.0.0", port=port)
