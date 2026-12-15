"""Render IAM JSON for the default kinframe stack without calling AWS."""
import argparse
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
POLICIES = ("bootstrap", "storage", "compute", "edge-operations", "optional-anomalies", "trust")


def checked(value, pattern, flag):
    if not value or not re.fullmatch(pattern, value):
        raise ValueError(f"Supply a valid {flag}")
    return value


def render(policy, account=None, bucket=None, principal=None, api_id=None):
    if policy not in POLICIES:
        raise ValueError("Unknown policy")
    raw = (HERE / f"{policy}.json").read_text()
    if "ACCOUNT_ID" in raw:
        raw = raw.replace("ACCOUNT_ID", checked(account, r"[0-9]{12}", "--account"))
    if "STATE_BUCKET" in raw:
        raw = raw.replace("STATE_BUCKET", checked(
            bucket, r"(?!.*\.\.)[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]", "--bucket"))
    if "TRUSTED_PRINCIPAL_ARN" in raw:
        raw = raw.replace("TRUSTED_PRINCIPAL_ARN", checked(
            principal, r"arn:aws:iam::[0-9]{12}:(role|user)/[a-zA-Z0-9+=,.@_/-]+",
            "--principal"))
    if "API_ID" in raw:
        if api_id is None:
            raw = raw.replace("*API_ID*", "*")
        raw = raw.replace("API_ID", "*" if api_id is None else checked(
            api_id, r"[a-z0-9]+", "--api-id"))
    doc = json.loads(raw)
    if len(json.dumps(doc, separators=(",", ":"))) > 6144:
        raise ValueError("Policy exceeds the managed policy size limit")
    return doc


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("policy", choices=POLICIES)
    parser.add_argument("--account", help="Deployment account ID")
    parser.add_argument("--bucket", help="Exact S3 state bucket name")
    parser.add_argument("--principal", help="IAM user or role ARN trusted to assume the role")
    parser.add_argument("--api-id", help="Restrict API Gateway after the first apply")
    try:
        json.dump(render(**vars(parser.parse_args())), sys.stdout, indent=2)
        print()
    except ValueError as error:
        parser.error(str(error))
