"""Exercise local AWS APIs with Moto, without AWS account credentials."""
import hashlib
import os
import subprocess
import tempfile
from pathlib import Path

import boto3
from moto.server import ThreadedMotoServer

from recover_original import recover

server = ThreadedMotoServer(ip_address="127.0.0.1", port=0)
server.start()
try:
    host, port = server.get_host_and_port()
    endpoint = f"http://{host}:{port}"
    os.environ.update(AWS_ACCESS_KEY_ID="test", AWS_SECRET_ACCESS_KEY="test",
                      AWS_DEFAULT_REGION="us-east-1", AWS_EC2_METADATA_DISABLED="true")
    def client(service):
        return boto3.client(service, endpoint_url=endpoint)
    def attr(name, kind="S"):
        return dict(AttributeName=name, AttributeType=kind)
    def keys(pk, sk):
        return [dict(AttributeName=pk, KeyType="HASH"), dict(AttributeName=sk, KeyType="RANGE")]
    client("dynamodb").create_table(
        TableName="library", BillingMode="PAY_PER_REQUEST",
        KeySchema=keys("PK", "SK"),
        AttributeDefinitions=[attr("PK"), attr("SK"), attr("Work"), attr("Due", "N")],
        GlobalSecondaryIndexes=[dict(IndexName="DueWork", KeySchema=keys("Work","Due"),
                                     Projection={"ProjectionType":"KEYS_ONLY"})])
    client("s3").create_bucket(Bucket="family")
    client("s3").create_bucket(Bucket="recovery")
    client("s3").put_bucket_versioning(Bucket="recovery", VersioningConfiguration={"Status": "Enabled"})
    queue = client("sqs").create_queue(QueueName="work")["QueueUrl"]
    subprocess.run(["go", "test", "-count=1", "./internal/library", "-run", "TestCloudWorkflow", "-v"],
                   env=dict(os.environ, MOTO_URL=endpoint, MOTO_QUEUE=queue), check=True)
    # Prefer the historical version matching metadata, even after a bad
    # replacement of the same size followed by a delete marker.
    db, s3 = client("dynamodb"), client("s3")
    original = b"good"
    db.put_item(TableName="library", Item={
        "PK": {"S": "A-test"}, "SK": {"S": "M-test"}, "Space": {"S": "S-test"},
        "Album": {"S": "A-test"}, "Size": {"N": "4"}, "Accounted": {"BOOL": True},
        "SHA256": {"S": hashlib.sha256(original).hexdigest()}
    })
    key = "spaces/S-test/media/M-test/original"
    for raw in (original, b"oops"):
        s3.put_object(Bucket="recovery", Key=key, Body=raw)
    s3.delete_object(Bucket="recovery", Key=key)
    with tempfile.TemporaryDirectory() as root:
        output = Path(root) / "photo"
        args = db, s3, "library", "recovery", "A-test", "M-test", output
        recover(*args)
        assert output.read_bytes() == original
        try:
            recover(*args)
        except FileExistsError:
            pass
        else:
            raise AssertionError("Recovery overwrote an existing file")
finally:
    server.stop()
