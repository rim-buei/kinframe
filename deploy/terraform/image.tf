resource "aws_ecr_repository" "lambda" {
  name                 = var.name
  image_tag_mutability = "IMMUTABLE"
  lifecycle { prevent_destroy = true }
}

variable "build_revision" {
  type        = string
  description = "Bump to rebuild unchanged sources after base image updates."
  default     = "1"
}

locals {
  architecture = "arm64"
  root         = abspath("${path.module}/../..")
  sources = sort(tolist(setunion(
    fileset(local.root, "cmd/cloud/*.go"),
    fileset(local.root, "internal/**/*.html"),
    fileset(local.root, "internal/**/*.css"),
    fileset(local.root, "internal/**/*.png"),
    fileset(local.root, "internal/**/*.webmanifest"),
    fileset(local.root, "internal/**/*.js"),
    fileset(local.root, "internal/**/*.go"),
    toset(["go.mod", "go.sum", "Dockerfile.lambda", ".dockerignore"])
  )))
  tag = sha256(jsonencode([local.architecture, var.build_revision, { for file in local.sources : file => filesha256("${local.root}/${file}") if !endswith(file, "_test.go") }]))
}

resource "terraform_data" "publish" {
  triggers_replace = [aws_ecr_repository.lambda.repository_url, local.tag]
  provisioner "local-exec" {
    working_dir = local.root
    command     = "bash deploy/terraform/publish.sh"
    environment = {
      PLATFORM      = "linux/${local.architecture}"
      TARGET_REGION = var.region
      REPOSITORY    = aws_ecr_repository.lambda.repository_url
      TAG           = local.tag
    }
  }
}

data "aws_ecr_image" "release" {
  repository_name = aws_ecr_repository.lambda.name
  image_tag       = local.tag
  depends_on      = [terraform_data.publish]
}
locals {
  image = "${aws_ecr_repository.lambda.repository_url}@${data.aws_ecr_image.release.image_digest}"
}
output "image" { value = local.image }

data "aws_caller_identity" "current" {}
data "aws_partition" "current" {}

# Permit only this deployment's Lambda functions to fetch image layers.
resource "aws_ecr_repository_policy" "lambda" {
  repository = aws_ecr_repository.lambda.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "LambdaECRImageRetrievalPolicy"
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
      Action    = ["ecr:BatchGetImage", "ecr:GetDownloadUrlForLayer"]
      Condition = {
        ArnLike = {
          "aws:SourceArn" = [for fn in local.functions : "arn:${data.aws_partition.current.partition}:lambda:${var.region}:${data.aws_caller_identity.current.account_id}:function:${var.name}-${fn}"]
        }
      }
    }]
  })
}

# Run under the Terraform state lock, after both Lambda updates succeed.
# ECR lifecycle rules cannot check which digests a Lambda still references.
resource "terraform_data" "prune_images" {
  triggers_replace = [local.image, local.tag, filesha256("${path.module}/prune_images.py")]
  depends_on       = [aws_lambda_function.service]

  provisioner "local-exec" {
    working_dir = path.module
    command     = "python3 prune_images.py"
    environment = {
      TARGET_REGION = var.region
      RELEASE_IMAGE = local.image
      FUNCTIONS     = jsonencode([for fn in aws_lambda_function.service : fn.function_name])
    }
  }
}
