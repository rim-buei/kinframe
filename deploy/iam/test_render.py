import json
import unittest

from render import POLICIES, render


class PolicyTests(unittest.TestCase):
    account = "123456789012"

    def test_templates(self):
        for name in POLICIES:
            with self.subTest(name=name):
                doc = render(name, self.account, "kinframe-state-example",
                             "arn:aws:iam::123456789012:role/Operator")
                for marker in ("ACCOUNT_ID", "STATE_BUCKET", "TRUSTED_PRINCIPAL_ARN", "API_ID"):
                    self.assertNotIn(marker, json.dumps(doc))
                if name != "trust":
                    for statement in doc["Statement"]:
                        self.assertNotIn("Principal", statement)
                        self.assertNotIn("secretsmanager:GetSecretValue", statement["Action"])
                        self.assertFalse(any("*" in a for a in statement["Action"]))

    def test_grants(self):
        storage = render("storage", self.account, "kinframe-state-example")
        deletes = [s["Resource"] for s in storage["Statement"] if "s3:DeleteObject" in s["Action"]]
        self.assertEqual(deletes, ["arn:aws:s3:::kinframe-state-example/kinframe/prod.tfstate.tflock"])
        compute = render("compute", self.account)
        passed = [s for s in compute["Statement"] if "iam:PassRole" in s["Action"]]
        self.assertEqual(len(passed), 2)
        for statement in passed:
            self.assertNotIn("*", json.dumps(statement))
            self.assertIn("iam:PassedToService", statement["Condition"]["StringEquals"])
        edge = render("edge-operations", self.account, api_id="abc123")
        self.assertIn("/apis/abc123/routes", json.dumps(edge))
        self.assertNotIn("/apis/*", json.dumps(edge))

    def test_reject_wildcards(self):
        for args in (("compute", "*"), ("storage", self.account, "*"),
                     ("trust", None, None, "arn:aws:iam::123456789012:role/*"),
                     ("edge-operations", self.account, None, None, "*")):
            with self.assertRaises(ValueError):
                render(*args)
