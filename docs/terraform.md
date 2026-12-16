# Deploy kinframe with Terraform

This is a standalone deployment of the [serverless runtime](serverless.md).
Terraform creates a new distribution, library table and private bucket. It does not migrate existing resources or photos.

## Prerequisites

Use an existing **AWS administrator profile** for the first deployment.
[Select and verify the profile](../deploy/iam/README.md) if needed. Keep
that profile active for all commands below. No dedicated role is required.

- Terraform 1.10 or newer in the 1.x series, Bash, AWS CLI v2, Docker
  with Buildx and a running daemon. Run from a trusted local checkout.
  The build targets Linux amd64. Other hosts need compatible emulation.
- Use the same AWS account and region for the CLI and Terraform. If you
  prefer a separate deployment role, follow the [optional IAM guide](../deploy/iam/dedicated-role.md).
- A Google OAuth web client and an existing Secrets Manager secret in the
  deployment region. Follow [the login secret instructions](serverless.md#login-secret). Use the default Secrets Manager key. The JSON fields are
  `client_id`, `client_secret` and `session_secret`. The session key must be
  at least 32 bytes. The secret **name** is the only secret input to
  Terraform. The Web function reads its value at cold start.

## First deployment

From the repository root:

```sh
export AWS_REGION=ap-northeast-1
aws sts get-caller-identity
cd deploy/terraform
cp -n terraform.tfvars.example terraform.tfvars
```

Edit `terraform.tfvars`. Set `admin_email` to the verified Gmail or Google
Workspace account for first sign-in. Set `region` explicitly if using a
different region. The default name is `kinframe`. Choose a unique name
for each environment and use separate state. Keep the name, account and
region stable after deployment.

New installations use predictable S3 names. With the defaults they are
`kinframe-state-<account-id>-ap-northeast-1` and
`kinframe-media-<account-id>-ap-northeast-1`. Use one state bucket per
account and region with a separate key for each library. Terraform keeps
existing bucket names to avoid replacing stored data.

Review the [production checklist](operations.md) and set the operations
mailbox and account budget. Media is not backed up. Existing invitations from
releases without issuer tracking must be reissued.

### Bootstrap state

**Already created the state bucket?** If `library.tfbackend` exists and you
verified the S3 backend, skip to [Deploy the application](#deploy-the-application).
Keep the same backend key.

The application requires an S3 backend with native lock files. From
`deploy/terraform`, create the state bucket **once** with the separate
bootstrap root. Keep its small local state encrypted and backed up off-host.
If using an existing private, versioned bucket, skip bootstrap and supply
`bucket` and `region` in `library.tfbackend` instead.

```sh
export TF_VAR_region="$AWS_REGION"
terraform -chdir=../state init
terraform -chdir=../state plan -out=state.tfplan
```

Check the plan for one state bucket and its settings. The next command
creates the resources immediately.

```sh
terraform -chdir=../state apply state.tfplan
terraform -chdir=../state output -raw backend > library.tfbackend
```

Use a unique, stable key per environment. Never commit backend
inputs, state, plans or credentials. Keep Lambda roles out of this bucket.
For an existing local deployment, back up state, add `-migrate-state` to
the application init command and verify the resulting plan before applying.
Do not initialize a second, empty state for an existing library.

### Deploy the application

```sh
terraform init -backend-config=library.tfbackend -backend-config=key=kinframe/prod.tfstate
terraform validate
terraform plan -out=deploy.tfplan
```

Review IAM changes and costs. Apply the saved plan only if the account,
region and changes match your expectations.

```sh
terraform apply deploy.tfplan
terraform output -raw google_callback
terraform output -raw site
```

Use the same working directory and unchanged sources for plan and apply.
Apply creates an immutable ECR repository and runs [publish.sh](../deploy/terraform/publish.sh)
locally. It builds and pushes one image, then deploys both functions by
digest. CloudFront propagation may take several minutes.

Register the exact `google_callback` output as a Google authorized redirect
URI. Open `site` and sign in. Complete the
[acceptance checklist](serverless.md#acceptance-checklist) with disposable
media and complete the [recovery drill](operations.md#recovery-drill) before importing originals. The `bucket`, `table` and `image` outputs
identify the deployed resources.

### Google reports redirect_uri_mismatch

Start a fresh sign-in from the CloudFront site. On Google's error page,
compare the request's `client_id` with the web client in
[Google Auth Platform](https://console.cloud.google.com/auth/clients).
Check **Authorized redirect URIs** on that exact client against the output
of `terraform output -raw google_callback`, including the path and trailing
slash. The callback ends in `/auth/callback/google` with no final slash.
[Google advises allowing time for changes to propagate](https://support.google.com/cloud/answer/15549257).
If you changed the client credentials in Secrets Manager, follow the
rotation steps below. Editing only the URI requires no Lambda update.

## Updates and recovery

If a previous deployment created a separate media backup bucket, stop if
the plan proposes deleting it. Transfer that bucket and its configuration
out of the application state before applying. Preserve its access controls
and review retention separately. Fresh deployments need no migration.

- Repeat the application init command with the same backend and repeat the plan and apply steps after updating
  the checkout. Source changes produce a new image tag. Change
  `build_revision` in the variable file to rebuild unchanged sources with
  newer base images. Keep the previous image for rollback.
- After rotating the login secret in place, increment `login_revision`
  and apply to refresh Web Lambda environments. Changing the session key
  invalidates pending sign-ins.
- For rollback, review a plan from the previous compatible checkout with
  the same state and build revision. The publisher reuses existing tags.
  Do not delete images referenced by deployments or rollbacks.
- The bucket, DynamoDB table and ECR repository have Terraform
  `prevent_destroy` guards. The table also has AWS deletion protection
  and point-in-time recovery. Removing resource blocks can bypass Terraform
  guards. Metadata recovery cannot restore deleted media.
  Do not destroy the stack to upgrade it.

## Local checks

After initialization, `terraform fmt -check -recursive`, `terraform validate`,
`terraform test` and `bash tests/publish.sh` check the module and publisher
without creating AWS resources. The test plan uses a mock AWS provider.
