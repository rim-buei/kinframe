# Optional deployment role with IAM Identity Center

Use this alternative if you want a separate Terraform role. For the simpler
first deployment, follow [administrator access](README.md) instead. If
you already created the state bucket, skip step 6 and reuse the existing
`deploy/terraform/library.tfbackend` in step 7.

This guide assumes one dedicated AWS account, **Asia Pacific (Tokyo)**,
the default name `kinframe` and a new library. If you already have a
deployment, keep its state and follow [the update guide](../../docs/terraform.md#updates-and-recovery).
For an organization-managed account, ask its administrator for an approved
sign-in and deployment role before changing IAM.

| Where | What you use it for |
| --- | --- |
| AWS console in your browser | Sign in as the administrator and manage access. |
| Terminal on your computer | Run commands from the folder containing the kinframe README and `deploy/`. |
| `operator` | A local AWS CLI profile for your administrator sign-in. |
| `kinframe` | A second profile that temporarily assumes the Terraform role. |

The AWS sign-in here is separate from Google sign-in for family members.
AWS resources can cost money. The default USD 5 budget sends alerts only
after the application is deployed. It does not cap spending.

## 1. Create your administrator sign-in

**Browser**

1. [Create an AWS account](https://docs.aws.amazon.com/accounts/latest/reference/manage-acct-creating.html)
   if necessary. Complete email, payment and phone verification and wait for activation.
2. Sign in as the account owner (root user). Open **Security credentials**
   from the account menu and register multi-factor authentication (MFA).
   Keep root access for account recovery. Do not create root access keys.
3. Select **Asia Pacific (Tokyo)** in the region menu. Search for **IAM
   Identity Center**, choose **Enable** and use an **organization instance**
   for AWS account access. On a standalone account this involves creating
   an AWS Organization. If an organization already exists, check with its
   administrator before proceeding.
4. Follow the [AWS administrator walkthrough](https://docs.aws.amazon.com/singlesignon/latest/userguide/quick-start-default-idc.html)
   to create your user, add it to the administrator group, create the
   `AdminAccess` permission set and assign that group to your AWS account.
   Accept the invitation email, set your password and configure MFA.
5. Sign out of root. Open the **AWS access portal** from the invitation.
   Under **Accounts**, expand your account and choose **AdminAccess**.
   Keep this console tab open. In the portal, choose **Access keys** next
   to that permission set and find **SSO start URL** and **SSO region**.
   These two settings are enough. Leave the temporary credentials alone.

**Checkpoint** — You can open the console from the portal and see the
intended 12-digit account ID in the account menu. If no account appears,
check the group membership and account assignment in step 4.

## 2. Connect your terminal to AWS

**Terminal** — Start Bash by running `bash` and keep this terminal open through step 7. Install
[AWS CLI v2](https://docs.aws.amazon.com/cli/latest/userguide/getting-started-install.html)
and [Terraform 1.10 or later in the 1.x series](https://developer.hashicorp.com/terraform/install).
The JSON generator uses only Bash builtins.

```bash
aws --version
terraform version
bash deploy/iam/render.sh --help
aws configure sso --profile operator
```

Use these answers in the [CLI sign-in wizard](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sso.html).
Approve the browser prompt on your own computer.

| Prompt | Answer |
| --- | --- |
| SSO session name | `kinframe-login` |
| SSO start URL and SSO region | Copy both from the portal. The SSO region may differ from Tokyo. |
| SSO registration scopes | Press Enter to accept `sso:account:access`. |
| AWS account and role | Choose your account and `AdminAccess` if prompted. |
| Default client region | `ap-northeast-1` |
| Output format | `json` |

```bash
aws sts get-caller-identity --profile operator
```

**Checkpoint** — Compare `Account` with the console. The `Arn` should contain
`assumed-role/AWSReservedSSO_AdminAccess_`. Stop if the account differs.
If you already use AWS, choose unused profile names or back up your local
configuration before changing existing profiles.

## 3. Generate the first two JSON files

**Terminal** — A trust policy identifies **who** can use a role. A permissions
policy specifies **what** the role can do. The following commands find the
[permanent IAM role ARN](https://docs.aws.amazon.com/singlesignon/latest/userguide/referencingpermissionsets.html)
behind your temporary sign-in and write both files to a temporary directory.

```bash
ACCOUNT=$(aws sts get-caller-identity --profile operator --query Account --output text)
SESSION=$(aws sts get-caller-identity --profile operator --query Arn --output text)
ROLE_NAME=${SESSION#*/}
ROLE_NAME=${ROLE_NAME%%/*}
SOURCE=$(aws iam get-role --profile operator --role-name "$ROLE_NAME" --query Role.Arn --output text)
OUT=$(mktemp -d)
printf 'Account: %s\nTrusted role: %s\nFiles: %s\n' "$ACCOUNT" "$SOURCE" "$OUT"
```

Check that the trusted role begins with `arn:aws:iam::`, includes your
account ID and contains `role/aws-reserved/sso.amazonaws.com/`. If a command
fails, stop and fix it before continuing.

```bash
bash deploy/iam/render.sh trust --principal "$SOURCE" > "$OUT/trust.json"
bash deploy/iam/render.sh bootstrap --account "$ACCOUNT" > "$OUT/bootstrap.json"
cat "$OUT/trust.json"
```

Use the generated files in `$OUT`. The JSON files in the repository still
contain placeholders. Anyone with the trusted permission set in this
account can assume the role. Keep that assignment restricted.

## 4. Create the Terraform role

**Browser** — In the administrator console, search for **IAM**. This is
a different service from IAM Identity Center.

1. Choose **Policies → Create policy → JSON**. In your terminal run
   `cat "$OUT/bootstrap.json"`. Replace the entire editor contents with
   the JSON from the first `{` to the last `}`.
2. Review the [policy editor](https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_create-console.html)
   findings, choose **Next**, name it `KinframeBootstrap` and choose
   **Create policy**. This policy is for the initial bucket only.
3. Choose **Roles → Create role → Custom trust policy**. Replace the editor
   contents with the output of `cat "$OUT/trust.json"`. Choose **Next**.
4. Search for `KinframeBootstrap`, select the checkbox and choose **Next**.
   Name the role `KinframeTerraform`, review the trust and permissions,
   then choose **Create role**.

**Checkpoint** — Open **Roles → KinframeTerraform**. The **Permissions** tab
should show `KinframeBootstrap`. **Trust relationships** should show the
role from step 3. Never attach `AdministratorAccess` to the Terraform role.

## 5. Test the deployment profile

**Terminal** — These commands save the role name and source profile in
`~/.aws/config`. You do not need to generate long-lived access keys.

```bash
aws configure set role_arn "arn:aws:iam::${ACCOUNT}:role/KinframeTerraform" --profile kinframe
aws configure set source_profile operator --profile kinframe
aws configure set region ap-northeast-1 --profile kinframe
export AWS_PROFILE=kinframe
export AWS_REGION=ap-northeast-1
aws sts get-caller-identity
```

**Checkpoint** — The account must still match and the ARN must contain
`assumed-role/KinframeTerraform/`. If it shows your administrator session,
stop. Check for old AWS credential environment variables in your shell.

## 6. Create the Terraform state bucket once

**Terminal** — Terraform keeps a record of the AWS resources it manages
called *state*. This step creates a private, encrypted, versioned S3
bucket to hold the application state. Photos go into a separate bucket later.

```bash
export TF_VAR_region="$AWS_REGION"
terraform -chdir=deploy/state init
terraform -chdir=deploy/state plan -out=state.tfplan
```

**Review before continuing.** Expect five additions for one bucket and
its settings, with no changes or deletions. The next command creates real
AWS resources immediately because it uses a saved plan.

```bash
terraform -chdir=deploy/state apply state.tfplan
terraform -chdir=deploy/state output -raw backend > deploy/terraform/library.tfbackend
cat deploy/terraform/library.tfbackend
```

You should see a bucket name starting with `kinframe-state-` and the region
`ap-northeast-1`. Save an encrypted off-host copy of
`deploy/state/terraform.tfstate`. This small local file tracks the state
bucket itself. Never commit it. **Do not repeat bootstrap** for this library.

## 7. Switch to the regular deployment permissions

**Terminal** — Read the bucket name directly from the file created in step 6.
Check that it matches the value printed above.

```bash
IFS='"' read -r field BUCKET rest < deploy/terraform/library.tfbackend
printf "State bucket: %s\n" "$BUCKET"
bash deploy/iam/render.sh storage --account "$ACCOUNT" --bucket "$BUCKET" > "$OUT/storage.json"
bash deploy/iam/render.sh compute --account "$ACCOUNT" > "$OUT/compute.json"
bash deploy/iam/render.sh edge-operations --account "$ACCOUNT" > "$OUT/edge-operations.json"
```

**Browser** — Repeat **IAM → Policies → Create policy → JSON** from step 4
for each row. Create three separate customer managed policies.

| Show the JSON in your terminal | Name to enter in IAM |
| --- | --- |
| `cat "$OUT/storage.json"` | `KinframeStorage` |
| `cat "$OUT/compute.json"` | `KinframeCompute` |
| `cat "$OUT/edge-operations.json"` | `KinframeEdgeOperations` |

1. Open **IAM → Roles → KinframeTerraform → Permissions**.
2. Choose **Add permissions → Attach policies**. Select all three policies
   above and choose **Add permissions**.
3. Select `KinframeBootstrap` on the role and choose **Remove** or **Detach**.
   This removes the temporary permission and leaves the bucket intact.

**Terminal** — Verify that Terraform can connect to the state bucket.

```bash
terraform -chdir=deploy/terraform init -backend-config=library.tfbackend -backend-config=key=kinframe/prod.tfstate
terraform -chdir=deploy/terraform validate
```

**Checkpoint** — Look for successful S3 backend initialization and a valid
configuration. This checks the backend and syntax. AWS service permissions
still need to be tested during deployment.

## 8. Continue to the application

Use the administrator console to create the [Google login secret](../../docs/serverless.md#login-secret)
in Tokyo and enable DynamoDB in **AWS Backup → Settings → Service opt-in**.
Install Docker with Buildx and start Docker. Continue at
[First deployment](../../docs/terraform.md#first-deployment) to set your
administrator email, review the plan and launch kinframe. Skip the state
bootstrap section. The default USD 5 budget needs no extra policy.

## Troubleshooting and later changes

- **Expired login** — Run `aws sso login --profile operator` and then
  `aws sts get-caller-identity --profile kinframe`. In a new shell, also
  export `AWS_PROFILE=kinframe` and `AWS_REGION=ap-northeast-1`.
- **Lost terminal variables** — Repeat step 3 to regenerate the files.
  Reuse the existing bucket name in `deploy/terraform/library.tfbackend`.
- **Invalid principal** — Use the full IAM role ARN returned by
  `get-role`. An ARN beginning with `arn:aws:sts:` is temporary. If the
  Identity Center assignment was recreated, refresh the trust policy.
- **AccessDenied** — Check the profile, account, role and attached policies.
  Allow time for IAM changes to propagate. Review the denied action and
  resource in CloudTrail before adding permissions.
- **Optional anomaly alerts** — Only when setting `anomaly_monitor_arn`,
  create and attach a fourth policy from
  `bash deploy/iam/render.sh optional-anomalies --account "$ACCOUNT"`.
- **Restrict API access after deployment** — Before the API ID exists,
  route, integration, stage and tag permissions span API IDs in Tokyo.
  Find the `id` in `terraform -chdir=deploy/terraform state show aws_apigatewayv2_api.web`.
  Set `API_ID` to that value and update `KinframeEdgeOperations` with
  `bash deploy/iam/render.sh edge-operations --account "$ACCOUNT" --api-id "$API_ID"`.

Refresh the compute policy before enabling image pruning. It grants
`ecr:BatchDeleteImage` on the dedicated repository and `lambda:ListFunctions`.
If the region has other image-based functions, the deployer also needs
`lambda:GetFunction` on those functions and their versions to verify references.
Review this access carefully. Cleanup stops if it cannot inspect a version.

The deployer can edit three execution roles, change Lambda code and push
images. Treat access as administrative. Never give it to untrusted CI or
pull requests. The templates cover setup and updates, not general destroy,
manual restores or custom account layouts. Review the ARNs and conditions
if you change the region, resource names, encryption key or state path.
