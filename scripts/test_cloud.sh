#!/usr/bin/env bash
# Exercise local AWS APIs without using AWS credentials or configuration.
set -euo pipefail
cd "$(dirname "$0")/.."

container=$(docker run -d --rm -p 127.0.0.1::5000 motoserver/moto:5.2.7)
trap 'docker rm -f "$container" >/dev/null' EXIT
MOTO_URL="http://$(docker port "$container" 5000/tcp)"
export MOTO_URL
[[ $MOTO_URL =~ ^http://127\.0\.0\.1:[0-9]+$ ]] || exit 1

request() {
  local service=$1
  shift
  curl -q -fsS --noproxy '*' --max-time 10 --aws-sigv4 "aws:amz:us-east-1:$service" \
    --user test:test "$@"
}

if ! curl -q -fs --noproxy '*' --retry 15 --retry-all-errors --retry-delay 1 \
  --max-time 3 "$MOTO_URL/moto-api/" >/dev/null; then
  echo "Moto did not become ready at $MOTO_URL" >&2
  docker logs "$container" >&2
  exit 1
fi
request dynamodb "$MOTO_URL/" -H 'Content-Type: application/x-amz-json-1.0' \
  -H 'X-Amz-Target: DynamoDB_20120810.CreateTable' -d @- >/dev/null <<'JSON'
{
  "TableName": "library",
  "BillingMode": "PAY_PER_REQUEST",
  "KeySchema": [
    {"AttributeName":"PK","KeyType":"HASH"},
    {"AttributeName":"SK","KeyType":"RANGE"}
  ],
  "AttributeDefinitions": [
    {"AttributeName":"PK","AttributeType":"S"},
    {"AttributeName":"SK","AttributeType":"S"},
    {"AttributeName":"Work","AttributeType":"S"},
    {"AttributeName":"Due","AttributeType":"N"},
    {"AttributeName":"Size","AttributeType":"N"}
  ],
  "GlobalSecondaryIndexes": [{
    "IndexName":"DueWork",
    "KeySchema":[
      {"AttributeName":"Work","KeyType":"HASH"},
      {"AttributeName":"Due","KeyType":"RANGE"}
    ],
    "Projection":{"ProjectionType":"KEYS_ONLY"}
  },{
    "IndexName":"OriginalSize",
    "KeySchema":[
      {"AttributeName":"Size","KeyType":"HASH"}
    ],
    "Projection":{"ProjectionType":"INCLUDE","NonKeyAttributes":["Space","SHA256"]}
  }]
}
JSON
request s3 -X PUT "$MOTO_URL/family" >/dev/null
MOTO_QUEUE=$(request sqs "$MOTO_URL/" -H 'Content-Type: application/x-amz-json-1.0' \
  -H 'X-Amz-Target: AmazonSQS.CreateQueue' -d '{"QueueName":"work"}' | jq -er '.QueueUrl')
export MOTO_QUEUE
go test -count=1 ./internal/library -run '^TestCloudWorkflow$' -v
