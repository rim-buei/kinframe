"""One-time ARM64 migration audit. Run from the initialized Terraform directory."""
import argparse
import json
import os
import re
import subprocess
import tempfile

from prune_images import aws, digest, live_images


def inspect_image(config, uri):
    image = json.loads(subprocess.check_output([
        "docker", "--config", config, "buildx", "imagetools", "inspect",
        uri, "--format", "{{json .Image}}",
    ]))
    # An index can contain ARM64 as well. Never delete a multi-platform image.
    if isinstance(image, dict) and image.get("os") == "linux":
        return image.get("architecture", "unknown")
    return "unknown"


def audit(repository, current, config, delete):
    registry, name = repository.split("/")
    target = ("--registry-id", registry.split(".")[0], "--repository-name", name)
    expected = {name + "-web", name + "-worker"}
    for function in sorted(expected):
        arch, uri, state, status = aws(
            "lambda", "get-function", "--function-name", function,
            "--query", "[Configuration.Architectures,Code.ResolvedImageUri,"
                       "Configuration.State,Configuration.LastUpdateStatus]")
        print(function, arch, uri, state, status)
        if (arch != ["arm64"] or uri != repository + "@" + current
                or state not in ("Active", "Inactive") or status != "Successful"):
            raise RuntimeError("Both Lambda functions must match the ARM64 Terraform release")

    protected = live_images(expected) | {current}
    images = aws("ecr", "describe-images", *target, "--query",
                 "imageDetails[].[imageDigest,imageTags,imageManifestMediaType]")
    candidates = []
    for raw, tags, media in images:
        item = digest(raw)
        if media not in ("application/vnd.docker.distribution.manifest.v2+json",
                         "application/vnd.oci.image.manifest.v1+json"):
            print("keep index or artifact", item)
            continue
        arch = inspect_image(config, repository + "@" + item)
        release = tags and all(re.fullmatch("[0-9a-f]{64}", tag) for tag in tags)
        eligible = arch == "amd64" and item not in protected and release
        print("candidate" if eligible else "keep", arch, item, tags or [])
        if eligible:
            candidates.append(item)
    print("Unused AMD64 releases:", len(candidates))
    if not delete:
        return
    for item in candidates:
        if item in live_images(expected):
            print("Now in use, skipping", item)
            continue
        result = aws("ecr", "batch-delete-image", *target, "--image-ids", "imageDigest=" + item)
        if result["failures"] or not result["imageIds"]:
            raise RuntimeError(f"Deletion failed: {result['failures']}")
        print("Deleted", item)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--delete", action="store_true", help="Remove unused AMD64 release digests")
    args = parser.parse_args()
    uri = subprocess.check_output(["terraform", "output", "-raw", "image"], text=True).strip()
    repository, current = uri.split("@")
    digest(current)
    registry, name = repository.split("/")
    match = re.fullmatch(r"(\d{12})\.dkr\.ecr\.([a-z0-9-]+)\.amazonaws\.com", registry)
    if not match or not re.fullmatch("[a-z][a-z0-9-]+", name):
        raise ValueError("Unexpected Terraform repository")
    account, region = match.groups()
    os.environ["TARGET_REGION"] = region
    if aws("sts", "get-caller-identity", "--query", "Account") != account:
        raise RuntimeError("Wrong AWS account")
    print(repository, "DELETE" if args.delete else "DRY RUN")
    with tempfile.TemporaryDirectory() as config:
        password = subprocess.check_output(["aws", "--region", region, "ecr", "get-login-password"])
        subprocess.run(["docker", "--config", config, "login", "--username", "AWS",
                        "--password-stdin", registry], input=password, check=True)
        audit(repository, current, config, args.delete)


if __name__ == "__main__":
    main()
