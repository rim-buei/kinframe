import unittest
from unittest.mock import patch

import cleanup_amd64 as cleanup

repo = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/kinframe"
current, old, live, custom, untagged, index = ["sha256:" + str(i) * 64 for i in range(6)]
manifest = "application/vnd.oci.image.manifest.v1+json"


class Migration(unittest.TestCase):
    def setUp(self):
        self.deleted = []
        self.arch = "arm64"

    def aws(self, service, operation, *args):
        if operation == "get-function":
            return [[self.arch], repo + "@" + current, "Active", "Successful"]
        if operation == "describe-images":
            return [[item, [item[7:]], manifest] for item in (current, old, live)] + [
                [custom, ["pinned"], manifest], [untagged, None, manifest], [index, ["a"*64], "index"]]
        if operation == "batch-delete-image":
            self.deleted.append(args[-1])
            return {"failures": [], "imageIds": [args[-1]]}
        self.fail(operation)

    def audit(self, delete, snapshots):
        with patch.object(cleanup, "aws", self.aws), \
             patch.object(cleanup, "live_images", side_effect=snapshots), \
             patch.object(cleanup, "inspect_image", side_effect=lambda _, uri:
                          "arm64" if uri.endswith(current) else "amd64"):
            cleanup.audit(repo, current, "/unused", delete)
        return self.deleted

    def test_dry_run(self):
        self.assertEqual(self.audit(False, [{live}]), [])

    def test_only_unused_release(self):
        self.assertEqual(self.audit(True, [{live}, {live}]), ["imageDigest=" + old])

    def test_rollback(self):
        self.assertEqual(self.audit(True, [{live}, {live, old}]), [])

    def test_incomplete_migration(self):
        self.arch = "x86_64"
        with self.assertRaises(RuntimeError):
            self.audit(True, [])
        self.assertFalse(self.deleted)
