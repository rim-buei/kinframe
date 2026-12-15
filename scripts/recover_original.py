"""Recover one verified original locally. No AWS mutations or file overwrites."""
import argparse
import hashlib
import os
from pathlib import Path
import tempfile

import boto3


def recover(db, s3, table, bucket, album, media, destination):
    result = db.get_item(TableName=table, ConsistentRead=True,
                         Key={"PK": {"S": album}, "SK": {"S": media}})
    row = result.get("Item", {})
    if not row.get("Accounted", {}).get("BOOL") or row["Album"]["S"] != album:
        raise ValueError("Select an imported item in a pre-deletion table snapshot")
    key = f"spaces/{row['Space']['S']}/media/{media}/original"
    expected = row["SHA256"]["S"]
    size = int(row["Size"]["N"])
    if not 0 < size <= 100 << 20:
        raise ValueError("Invalid original size")
    pages = s3.get_paginator("list_object_versions").paginate(Bucket=bucket, Prefix=key)
    for page in pages:
        for version in page.get("Versions", []):
            if version["Key"] != key or version["Size"] != size:
                continue
            body = s3.get_object(Bucket=bucket, Key=key, VersionId=version["VersionId"])["Body"]
            digest = hashlib.sha256()
            with tempfile.TemporaryDirectory(dir=destination.parent) as tmp:
                candidate = Path(tmp) / "original"
                try:
                    with candidate.open("xb") as output:
                        os.fchmod(output.fileno(), 0o600)
                        for chunk in body.iter_chunks(chunk_size=1024 * 1024):
                            digest.update(chunk)
                            output.write(chunk)
                finally:
                    body.close()
                if digest.hexdigest() == expected and candidate.stat().st_size == size:
                    os.link(candidate, destination)
                    return
    raise ValueError("No backup version matched the recorded size and SHA-256")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for field in ("table", "bucket", "album", "media"):
        parser.add_argument("--" + field, required=True)
    parser.add_argument("destination", type=Path)
    args = parser.parse_args()
    recover(boto3.client("dynamodb"), boto3.client("s3"), **vars(args))
    print("Verified original recovered.")
