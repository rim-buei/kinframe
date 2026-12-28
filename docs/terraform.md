# Deploy kinframe with Terraform

For a new library, follow the steps below in order. For an existing library,
go to [Updates and recovery](#updates-and-recovery). The application stack
creates its own resources and starts with an empty library.

## Prerequisites

- Follow the [AWS account setup](../deploy/iam/README.md) to select an
  administrator profile. Keep the same profile and shell for all steps.
  A [dedicated deployment role](../deploy/iam/dedicated-role.md) is optional.
- Install Terraform 1.10 or later in the 1.x series, AWS CLI v2, Bash and
  Docker with Buildx. Start the Docker daemon. The web and worker functions both run on
  Linux ARM64. Use an ARM64 Docker builder or one with linux/arm64
  emulation. The architecture is part of the immutable image tag, so
  the first ARM64 deployment builds a new image even for unchanged Go code.
- Create a Google OAuth **Web application** client. Follow
  [Login secret](serverless.md#login-secret) to store its credentials in
  AWS Secrets Manager in the deployment region. You will register the
  callback once Terraform reports the public URL.

## First deployment

### Configure the library

Run these commands from the repository root. Replace the region if needed.
Check the account ID and identity before creating resources.

```sh
export AWS_REGION=ap-northeast-1
aws sts get-caller-identity
cd deploy/terraform
cp -n terraform.tfvars.example terraform.tfvars
```

Edit `terraform.tfvars`. The CLI, secret and Terraform must use the same
account and region. Keep credentials and secret values out of this file.

| Setting | What to enter |
| --- | --- |
| `admin_email` | Verified Gmail or Google Workspace address for the [first login](serverless.md#first-login). |
| `name`, `region` | Defaults are `kinframe` and `ap-northeast-1`. Choose a unique name per environment and keep both values stable. |
| `login_secret` | Name of the regional secret. Defaults to `kinframe/login`. |
| `alert_email` | Optional operations mailbox. Defaults to `admin_email`. |
| `monthly_budget_usd` | Account-wide alert threshold. Defaults to USD 5. See [Costs](operations.md#costs). |
| `public_base_url` | Leave unset for CloudFront. See [Custom URL](#custom-url) for an existing reverse proxy. |

### Upload limit

Set `max_upload_mib` in `deploy/terraform/terraform.tfvars` to a whole number
from 1 to 4096. The default is 100 MiB per photo or video across all spaces.
To allow 4 GiB files, add the following line and run `terraform apply`.

```hcl
max_upload_mib = 4096
```

Worker temporary storage is the larger of 512 MiB and the upload limit plus
256 MiB. At 4 GiB this reserves 4352 MiB. Lambda memory, timeouts, image
resolution limits, ZIP exports and mobile sharing limits stay unchanged.
Test a representative large video before relying on the higher limit. A slow
transfer or processing timeout can still interrupt the import. Wait for
pending uploads to finish before lowering the limit.

### Bootstrap state

**Already have a state bucket?** Use its existing `library.tfbackend` file
and the correct key. Skip to [Deploy the application](#deploy-the-application).
A new key makes Terraform see an empty environment.

The bootstrap module creates a private, versioned state bucket once per
account and region. Its own state stays local. Keep an encrypted backup
of that state off the deployment machine. From `deploy/terraform`, run:

```sh
export TF_VAR_region="$AWS_REGION"
terraform -chdir=../state init
terraform -chdir=../state plan -out=state.tfplan
```

Expect one bucket named `kinframe-state-<account-id>-<region>` and its
settings. Review the plan before applying. Applying a saved plan starts
immediately.

```sh
terraform -chdir=../state apply state.tfplan
terraform -chdir=../state output -raw backend > library.tfbackend
```

Use a separate key per library. Keep backend files, plans and state out
of Git. Lambda execution roles should have no access to the state bucket.

### Deploy the application

Continue in `deploy/terraform`. The application uses the S3 backend with
native state locking. Keep the same key on subsequent runs.

```sh
terraform init -backend-config=library.tfbackend -backend-config=key=kinframe/prod.tfstate
terraform validate
terraform plan -out=deploy.tfplan
```

Review the account, region, IAM changes, storage and costs. The default
media bucket name is `kinframe-media-<account-id>-<region>`. Terraform
preserves the names of existing managed buckets. Investigate unexpected
replacements before proceeding.

Keep the checkout unchanged between plan and apply. Terraform runs
[publish.sh](../deploy/terraform/publish.sh) locally to build and push
one immutable image to ECR. Both Lambda functions use the same digest.
After deployment, Terraform automatically [prunes old releases](operations.md#costs).
The first apply with this change also prunes existing tagged images.

```sh
terraform apply deploy.tfplan
terraform output -raw google_callback
echo
terraform output -raw site
echo
```

1. In [Google Auth Platform](https://console.cloud.google.com/auth/clients),
   select the web client from the login secret. Add the exact
   `google_callback` value to **Authorized redirect URIs**.
2. Open the `site` URL and sign in with the configured administrator
   account. Allow a few minutes for the distribution to become available.
3. Run the [acceptance checklist](serverless.md#acceptance-checklist) and
   [recovery drill](operations.md#recovery-drill) with disposable media.

### Custom URL

To serve kinframe at `https://example.com/photos/`, first deploy with the
default URL. Configure your existing HTTPS reverse proxy separately.
Terraform configures the application's public URL, OAuth callback and S3
CORS origin. It leaves DNS, TLS and proxy routing to you.

1. Use `terraform output -raw cloudfront_host` as the HTTPS upstream.
   Use the upstream hostname for the upstream Host header and TLS.
2. Redirect `/photos` to `/photos/` with the query string intact. Strip
   the prefix when forwarding, so `/photos/healthz` reaches `/healthz`
   and `/photos/s/<code>` reaches `/s/<code>`.
   Preserve methods, bodies, query strings, the browser's Origin header
   and kinframe cookies. Pass through Set-Cookie and redirects. Disable
   shared caching. Only use a host whose other applications you trust.
3. Verify that `https://example.com/photos/healthz` returns HTTP 204.
   Add `https://example.com/photos/auth/callback/google` to the Google
   client before switching. Keep the old callback during the rollout.
4. Set `public_base_url = "https://example.com/photos"` **without** a
   trailing slash. Repeat the plan and apply steps. Check `site` and
   `google_callback`, sign in again and test an upload and a shared link.

Use the new site for sign-in and uploads. The browser origin for this
example is `https://example.com`. Only the callback and application URLs
include the path. To roll back, unset `public_base_url` and apply again
before removing the proxy route.

### Google reports redirect_uri_mismatch

Compare the failing request's `client_id` with the web client you edited.
Compare its redirect URI with `terraform output -raw google_callback`.
The path ends in `/auth/callback/google` with no final slash. Allow time for
[Google to propagate changes](https://support.google.com/cloud/answer/15549257),
then start a new sign-in from `site`. A URI-only change in Google needs
no Lambda update. For changed credentials, rotate the secret as below.

## Updates and recovery

Use the same AWS account, region, backend and key. Repeat the
[application deployment](#deploy-the-application) commands with a new
plan. Never destroy the stack to upgrade it.

| Task | Action |
| --- | --- |
| Update code or assets | Plan from the new checkout. Build inputs determine the image tag. |
| Refresh the base image | Increment `build_revision` to rebuild unchanged sources. |
| Rotate credentials | Update the secret in place, increment `login_revision` and apply. Changing the session key invalidates pending sign-ins. |
| Roll back code | Plan from the previous compatible checkout with its build revision. Keep the old digest available for reuse. |
| Migrate local state | Back it up first. Add `-migrate-state` to the application init command and verify the resulting plan. |

If an older deployment has a separate media backup bucket, stop if Terraform
proposes deleting it. Preserve its access controls and retention settings
and transfer it out of the application state before upgrading. Reissue any
invitations created before issuer tracking.

The application bucket, table and ECR repository have `prevent_destroy`
guards. Removing resource blocks can bypass those guards. The table also
has deletion protection and point-in-time recovery. See the
[recovery drill](operations.md#recovery-drill) for data recovery.

## Local checks

After initialization, run these in `deploy/terraform`. Tests use a mock
AWS provider and a simulated publisher.

```sh
terraform fmt -check -recursive
terraform validate
terraform test
bash tests/publish.sh
bash tests/prune_images.sh
```
