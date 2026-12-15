# kinframe

A private family photo and video library with Google sign-in, invitation
links and album-level Glacier archiving. Keep thumbnails and previews
available while originals are in cold storage.

## AWS serverless

[Deploy with Terraform](docs/terraform.md) · [Architecture and operations](docs/serverless.md)

The new runtime uses CloudFront, API Gateway, Go Lambda, DynamoDB, S3,
EventBridge and SQS. Start with a fresh stack and disposable photos.
Real AWS deployment and recovery testing are still pending.

Choose one deployment method. For Terraform, create the login secret and
set the administrator address as described in the [setup guide](docs/terraform.md).
Then run the following from the repository root to preview the deployment.

```sh
terraform -chdir=deploy/terraform init
terraform -chdir=deploy/terraform plan
```
