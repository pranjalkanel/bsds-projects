"""
Mapper Service - MapReduce Word Count
Reads a text chunk from S3, counts word occurrences,
saves the result as JSON to S3, and returns the output key.
"""
import os
import re
import json
from flask import Flask, request, jsonify
import boto3

app = Flask(__name__)

S3_REGION = os.environ.get("AWS_REGION", "us-east-1")
s3 = boto3.client("s3", region_name=S3_REGION)


def count_words(text: str) -> dict:
    """Count word occurrences. Lowercase + strip punctuation."""
    words = re.findall(r"[a-zA-Z']+", text.lower())
    counts = {}
    for word in words:
        word = word.strip("'")  # strip leading/trailing apostrophes
        if word:
            counts[word] = counts.get(word, 0) + 1
    return counts


@app.route("/health", methods=["GET"])
def health():
    return jsonify({"status": "ok", "service": "mapper"})


@app.route("/map", methods=["GET"])
def map_words():
    """
    GET /map?bucket=<bucket>&key=<key>
    - Downloads the chunk from s3://<bucket>/<key>
    - Counts word occurrences
    - Uploads result to s3://<bucket>/maps/map_<chunk_name>.json
    - Returns the output key
    """
    bucket = request.args.get("bucket")
    key = request.args.get("key")

    if not bucket or not key:
        return jsonify({"error": "Missing 'bucket' or 'key' parameter"}), 400

    try:
        # Download the chunk from S3
        response = s3.get_object(Bucket=bucket, Key=key)
        text = response["Body"].read().decode("utf-8")

        # Count words
        word_counts = count_words(text)

        # Derive output key from input key: chunks/chunk_0.txt -> maps/map_0.json
        chunk_name = os.path.splitext(os.path.basename(key))[0]
        output_key = f"maps/{chunk_name}.json"

        # Upload result to S3
        s3.put_object(
            Bucket=bucket,
            Key=output_key,
            Body=json.dumps(word_counts, indent=2).encode("utf-8"),
            ContentType="application/json",
        )
        print(f"Mapped {key} -> {output_key} ({len(word_counts)} unique words)")

        return jsonify({
            "status": "success",
            "input_key": key,
            "output_key": output_key,
            "unique_words": len(word_counts),
            "total_words": sum(word_counts.values()),
        })

    except Exception as e:
        return jsonify({"error": str(e)}), 500


if __name__ == "__main__":
    port = int(os.environ.get("PORT", 8080))
    app.run(host="0.0.0.0", port=port)
