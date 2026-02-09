"""
Splitter Service - MapReduce Word Count
Reads a text file from S3, splits it into N chunks (by lines),
uploads each chunk to S3, and returns the chunk keys.
"""
import os
import math
from flask import Flask, request, jsonify
import boto3

app = Flask(__name__)

S3_REGION = os.environ.get("AWS_REGION", "us-east-1")
s3 = boto3.client("s3", region_name=S3_REGION)


@app.route("/health", methods=["GET"])
def health():
    return jsonify({"status": "ok", "service": "splitter"})


@app.route("/split", methods=["GET"])
def split():
    """
    GET /split?bucket=<bucket>&key=<key>&chunks=3
    - Downloads the file from s3://<bucket>/<key>
    - Splits into <chunks> roughly equal parts by lines
    - Uploads each chunk to s3://<bucket>/chunks/chunk_<i>.txt
    - Returns JSON list of chunk keys
    """
    bucket = request.args.get("bucket")
    key = request.args.get("key")
    num_chunks = int(request.args.get("chunks", 3))

    if not bucket or not key:
        return jsonify({"error": "Missing 'bucket' or 'key' parameter"}), 400

    try:
        # Download the file from S3
        response = s3.get_object(Bucket=bucket, Key=key)
        text = response["Body"].read().decode("utf-8")
        lines = text.splitlines(keepends=True)

        total_lines = len(lines)
        chunk_size = math.ceil(total_lines / num_chunks)

        chunk_keys = []
        for i in range(num_chunks):
            start = i * chunk_size
            end = min(start + chunk_size, total_lines)
            chunk_text = "".join(lines[start:end])

            chunk_key = f"chunks/chunk_{i}.txt"
            s3.put_object(Bucket=bucket, Key=chunk_key, Body=chunk_text.encode("utf-8"))
            chunk_keys.append(chunk_key)
            print(f"Uploaded chunk {i}: {chunk_key} ({end - start} lines)")

        return jsonify({
            "status": "success",
            "total_lines": total_lines,
            "num_chunks": num_chunks,
            "chunk_keys": chunk_keys,
        })

    except Exception as e:
        return jsonify({"error": str(e)}), 500


if __name__ == "__main__":
    port = int(os.environ.get("PORT", 8080))
    app.run(host="0.0.0.0", port=port)
