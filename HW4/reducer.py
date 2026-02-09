"""
Reducer Service - MapReduce Word Count
Reads multiple mapper JSON outputs from S3, aggregates word counts,
saves the final result to S3, and returns the output key.
"""
import os
import json
from flask import Flask, request, jsonify
import boto3

app = Flask(__name__)

S3_REGION = os.environ.get("AWS_REGION", "us-east-1")
s3 = boto3.client("s3", region_name=S3_REGION)


@app.route("/health", methods=["GET"])
def health():
    return jsonify({"status": "ok", "service": "reducer"})


@app.route("/reduce", methods=["GET"])
def reduce():
    """
    GET /reduce?bucket=<bucket>&keys=maps/chunk_0.json,maps/chunk_1.json,maps/chunk_2.json
    - Downloads each mapper output from S3
    - Aggregates all word counts
    - Uploads final result to s3://<bucket>/output/final_counts.json
    - Returns the output key and summary stats
    """
    bucket = request.args.get("bucket")
    keys_param = request.args.get("keys")

    if not bucket or not keys_param:
        return jsonify({"error": "Missing 'bucket' or 'keys' parameter"}), 400

    keys = [k.strip() for k in keys_param.split(",")]

    try:
        # Aggregate word counts from all mapper outputs
        final_counts = {}

        for key in keys:
            response = s3.get_object(Bucket=bucket, Key=key)
            data = json.loads(response["Body"].read().decode("utf-8"))
            for word, count in data.items():
                final_counts[word] = final_counts.get(word, 0) + count
            print(f"Reduced {key} ({len(data)} unique words)")

        # Sort by count descending for readability
        sorted_counts = dict(
            sorted(final_counts.items(), key=lambda x: x[1], reverse=True)
        )

        # Upload final result to S3
        output_key = "output/final_counts.json"
        s3.put_object(
            Bucket=bucket,
            Key=output_key,
            Body=json.dumps(sorted_counts, indent=2).encode("utf-8"),
            ContentType="application/json",
        )

        # Top 10 words for quick summary
        top_10 = dict(list(sorted_counts.items())[:10])

        print(f"Final result: {output_key} ({len(sorted_counts)} unique words)")

        return jsonify({
            "status": "success",
            "output_key": output_key,
            "unique_words": len(sorted_counts),
            "total_words": sum(sorted_counts.values()),
            "top_10": top_10,
        })

    except Exception as e:
        return jsonify({"error": str(e)}), 500


if __name__ == "__main__":
    port = int(os.environ.get("PORT", 8080))
    app.run(host="0.0.0.0", port=port)
