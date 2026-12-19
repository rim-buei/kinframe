import unittest
from unittest.mock import patch

import prune_images as prune


def digest(i):
    return f"sha256:{i:064x}"


repo = "123456789012.dkr.ecr.ap-northeast-1.amazonaws.com/kinframe"


class Retention(unittest.TestCase):
    def setUp(self):
        self.deleted = []
        self.functions = {("web", "$LATEST"): 1, ("worker", "$LATEST"): 8,
                          ("web", "7"): 2, ("other", "$LATEST"): 3}
        self.status = "Successful"
        self.account = "123456789012"
        self.images = [{"imagePushedAt": i, "imageDigest": digest(i)} for i in range(10)]

    def aws(self, service, method, *args):
        if method == "get-caller-identity":
            return self.account
        if method == "describe-images":
            self.assertIn("tagStatus=TAGGED", args)
            return self.images
        if method == "list-functions":
            self.assertIn("ALL", args)
            return [[k, v, "Image"] for k, v in self.functions]
        if method == "get-function":
            i = self.functions[args[1], args[3]]
            return [repo + "@" + digest(i), self.status]
        if method == "batch-delete-image":
            ids = args[args.index("--image-ids") + 1:]
            self.deleted.extend(ids)
            return {"imageIds": ids, "failures": []}
        self.fail(method)

    def run_cleanup(self):
        with patch.object(prune, "aws", self.aws):
            prune.prune(repo + "@" + digest(1), {"web", "worker"})

    def test_keep_five_plus_lambda_versions(self):
        self.run_cleanup()
        self.assertEqual(self.deleted, ["imageDigest=" + digest(i) for i in (4, 0)])

    def test_incomplete_inventory(self):
        del self.functions["worker", "$LATEST"]
        with self.assertRaises(RuntimeError):
            self.run_cleanup()
        self.assertFalse(self.deleted)

    def test_in_progress(self):
        self.status = "InProgress"
        with self.assertRaises(RuntimeError):
            self.run_cleanup()
        self.assertFalse(self.deleted)

    def test_wrong_account(self):
        self.account = "000000000000"
        with self.assertRaises(RuntimeError):
            self.run_cleanup()
        self.assertFalse(self.deleted)

    def test_five(self):
        self.images = self.images[:5]
        self.run_cleanup()
        self.assertFalse(self.deleted)
