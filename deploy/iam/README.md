# Use your AWS administrator account

For the first deployment, use your existing AWS administrator permissions
directly. You can skip IAM Identity Center, custom IAM policies and the
`KinframeTerraform` role. Terraform creates the application's own execution
roles. Your administrator credentials stay on your computer.

If an Identity Center sign-in page is open from an earlier attempt, close
it and cancel the waiting terminal command with **Ctrl+C**. Leave existing
AWS profiles and resources in place.

## 1. Select your administrator profile

Run the following in the same terminal you will use for Terraform.

```bash
export AWS_REGION=ap-northeast-1
aws configure list-profiles
```

**Already have a working administrator profile?** Replace `admin` below with
its name (for example, `default`), then skip to [step 2](#2-check-the-account).

```bash
export AWS_PROFILE=admin
```

**Only signed in to the AWS console?** Use [AWS CLI browser sign-in](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sign-in.html)
with AWS CLI v2.32.0 or later. Use an IAM administrator with console access
and MFA. Avoid using the root account for deployment. The administrator
must be allowed to sign in for local development. Use fresh profile names
if either name below already appears in your profile list.

```bash
aws --version
aws login --profile kinframe-console
```

In the browser, select the same administrator account you use in the AWS
console. Complete MFA and approve the request. Choose Tokyo
(`ap-northeast-1`) if prompted for a region.

Run these commands once to let Terraform and the image publisher use the
temporary browser session, including with older Terraform versions.

```bash
aws configure set credential_process 'aws configure export-credentials --profile kinframe-console --format process' --profile kinframe-admin
aws configure set region ap-northeast-1 --profile kinframe-admin
export AWS_PROFILE=kinframe-admin
```

## 2. Check the account

```bash
aws sts get-caller-identity
```

Compare `Account` with the 12-digit ID in the AWS console account menu.
Confirm that `Arn` identifies the intended administrator. If the account is
wrong or the ARN ends in `:root`, stop before running Terraform. This
command identifies the caller but does not test every permission.

## 3. Continue to deployment

Open the [Terraform guide](../../docs/terraform.md#prerequisites) in the same
checkout. Keep this terminal open and use the profile you just verified.
Create the Google login secret, then follow the state bucket and application
steps. The `admin_email` setting is the Google account that will administer
kinframe, independent of the AWS administrator.

When using browser sign-in, run `aws logout --profile kinframe-console`
after deployment.

## Resume after a break

If you used browser sign-in and see `NoRegion` or an expired session,
set the region before signing in again. The console profile needs it
when refreshing credentials. Run these commands in the same terminal:

```bash
export AWS_REGION=ap-northeast-1
aws login --profile kinframe-console
export AWS_PROFILE=kinframe-admin
aws sts get-caller-identity
```

Verify the account again. If you already initialized the application
backend, keep its state bucket and key. From the repository root, review
the current changes without overwriting a saved plan:

```bash
terraform -chdir=deploy/terraform plan
```

Use a trusted checkout because Terraform can execute local scripts with
your AWS privileges. For a separate deployment identity later, see the
[optional role guide](dedicated-role.md). Keep the same account, state
bucket and backend key when switching profiles.
