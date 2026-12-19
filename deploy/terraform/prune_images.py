"""Prune tagged releases only after inspecting Lambda's resolved digests."""
import json
import os
import re
import subprocess
from datetime import datetime

KEEP = 5


def aws(*args):
    # Leave CLI auto-pagination enabled for both ECR and Lambda.
    return json.loads(subprocess.check_output([
        "aws", "--region", os.environ["TARGET_REGION"], "--output", "json",
        "--no-cli-pager", *args,
    ]))


def digest(value):
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", value):
        raise ValueError("Invalid image digest")
    return value


def pushed(image):
    stamp = image["imagePushedAt"]
    if isinstance(stamp, str):
        stamp = datetime.fromisoformat(stamp.replace("Z", "+00:00")).timestamp()
    return stamp, image["imageDigest"]


def live_images(expected):
    functions = aws("lambda", "list-functions", "--function-version", "ALL",
                    "--query", "Functions[].[FunctionName,Version,PackageType]")
    found = set()
    protected = set()
    for name, version, package in functions:
        if package == "Zip":
            continue
        if package != "Image" or not version:
            raise ValueError("Incomplete Lambda inventory")
        # Tags can resolve to different digests across published versions.
        resolved, status = aws(
            "lambda", "get-function", "--function-name", name, "--qualifier", version,
            "--query", "[Code.ResolvedImageUri,Configuration.LastUpdateStatus]")
        if version == "$LATEST":
            if status != "Successful":
                raise RuntimeError(f"Lambda update not settled: {name}")
            found.add(name)
        protected.add(digest(resolved.split("@", 1)[1]))
    if not expected or not expected.issubset(found):
        raise RuntimeError("Missing deployed Lambda functions")
    return protected


def prune(release, expected):
    repository, current = release.split("@")
    registry, name = repository.split("/", 1)
    account = registry.split(".")[0]
    if aws("sts", "get-caller-identity", "--query", "Account") != account:
        raise RuntimeError("Wrong AWS account")
    target = ("--registry-id", account, "--repository-name", name)
    images = aws("ecr", "describe-images", *target, "--filter", "tagStatus=TAGGED",
                 "--query", "imageDetails[].{imageDigest:imageDigest,imagePushedAt:imagePushedAt}")
    ordered = [digest(row["imageDigest"]) for row in sorted(images, key=pushed, reverse=True)]
    if digest(current) not in ordered or len(set(ordered)) != len(ordered):
        raise RuntimeError("Inconsistent ECR inventory")
    candidates = [item for item in ordered[KEEP:] if item != current]
    if not candidates:
        return
    # BatchDeleteImage accepts at most 100 IDs. Recheck Lambda before each batch.
    for start in range(0, len(candidates), 100):
        live = live_images(expected)
        remove = [item for item in candidates[start:start + 100] if item not in live]
        if not remove:
            continue
        result = aws("ecr", "batch-delete-image", *target, "--image-ids",
                     *["imageDigest=" + item for item in remove])
        if result["failures"] or len(result["imageIds"]) != len(remove):
            raise RuntimeError(f"Incomplete ECR deletion: {result['failures']}")
        print(f"Removed {len(remove)} unused ECR images")


if __name__ == "__main__":
    prune(os.environ["RELEASE_IMAGE"], set(json.loads(os.environ["FUNCTIONS"])))
