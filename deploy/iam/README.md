# Terraform deployment role

These are IAM policy templates for the default kinframe deployment in
`ap-northeast-1`, with secret `kinframe/login`, state key
`kinframe/prod.tfstate`, and the default Terraform workspace. They do
not create resources. If you change those defaults, adjust the ARNs,
conditions and state paths before attaching policies.

Use a dedicated AWS account and a trusted short-lived session. The deployer
can edit inline policies and trust on three execution roles, change Lambda
code and push images. Treat this as administrative access even though the
policies omit direct secret-value and media-object reads. Restrict who can
assume it, require MFA at the source and use organization guardrails for
shared accounts. Do not grant this role to untrusted CI or pull requests.

## Generate JSON

The renderer uses only Bash builtins. Run `bash deploy/iam/render.sh --help`
for options or `bash deploy/iam/test_render.sh` to test the templates.

Run from the repository root. Use the target account ID and the exact
existing IAM user or role ARN that will assume the deployment role. Do not
use an STS session ARN, account root, an access key or a secret.

```sh
ACCOUNT=123456789012
SOURCE="arn:aws:iam::${ACCOUNT}:role/YourOperatorRole"
OUT=$(mktemp -d)
echo "$OUT"
bash deploy/iam/render.sh trust --principal "$SOURCE" > "$OUT/trust.json"
bash deploy/iam/render.sh bootstrap --account "$ACCOUNT" > "$OUT/bootstrap.json"
```

1. In IAM, create a role named `KinframeTerraform` using the generated
   `trust.json` as the custom trust policy. The source identity may need
   `sts:AssumeRole` on `arn:aws:iam::<ACCOUNT>:role/KinframeTerraform`.
   If using an IAM user directly, skip the trust policy and attach the
   permissions to that user. Never install the trust policy as permissions.
2. Create a separate customer managed policy from each generated permission
   file and attach it to the role. Start with **bootstrap** only for
   [state bucket creation](../../docs/terraform.md#bootstrap-state).
   Detach it after bootstrap. Skip it if using an existing state bucket.
3. Get the exact bucket name from `library.tfbackend`. Generate and attach
   **storage**, **compute** and **edge-operations** for plan and apply.
   The renderer prints JSON to stdout and makes no AWS calls.

```sh
BUCKET=kinframe-state-replace-with-the-actual-name
for policy in storage compute edge-operations; do
  bash deploy/iam/render.sh "$policy" --account "$ACCOUNT" --bucket "$BUCKET" > "$OUT/$policy.json" || break
done
```

Only if setting `anomaly_monitor_arn`, also generate and attach
`bash deploy/iam/render.sh optional-anomalies --account "$ACCOUNT"`.
The regular USD 5 budget is already in edge-operations.

## Run and tighten

For role-based access, add a profile to `~/.aws/config`. Replace the
example account number and source profile. Use the same profile for
Terraform and the local ECR publisher.

```ini
[profile kinframe]
role_arn = arn:aws:iam::123456789012:role/KinframeTerraform
source_profile = operator
region = ap-northeast-1
```

Verify `aws sts get-caller-identity --profile kinframe` before continuing
with the [deployment guide](../../docs/terraform.md). Create the Google
secret separately and enable DynamoDB backups in the region. The deployer
can describe the secret and read its resource policy. It cannot provision
the secret or configure account-wide AWS Backup preferences.

Before the first apply, API Gateway route, integration, stage and tag
permissions span API IDs in the region. HTTP API child resources cannot
rely on REST API tag inheritance. After apply, use the API ID from
`terraform -chdir=deploy/terraform state show aws_apigatewayv2_api.web`
and replace the edge-operations policy with the output of:

```sh
bash deploy/iam/render.sh edge-operations --account "$ACCOUNT" --api-id "$API_ID"
```

Review generated policies with IAM Access Analyzer and test a real plan
and apply in isolation. These policies target creation and updates, not
general destruction, manual restores, SNS test publishing or arbitrary
resource replacements. Review denials against CloudTrail and any account
policies before changing grants. The default state bucket uses SSE-S3.
A custom KMS key or cross-account bucket needs separate access.
