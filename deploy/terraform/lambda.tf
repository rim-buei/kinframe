variable "max_upload_mib" {
  type        = number
  description = "Maximum size of one photo or video in MiB, shared by all spaces."
  default     = 100
  nullable    = false
  validation {
    condition     = var.max_upload_mib >= 1 && var.max_upload_mib <= 4096 && floor(var.max_upload_mib) == var.max_upload_mib
    error_message = "max_upload_mib must be a whole number from 1 to 4096."
  }
}

locals {
  functions = toset(["web", "worker"])
  bucket    = aws_s3_bucket.media.arn
  table     = aws_dynamodb_table.library.arn
  permissions = {
    web = [
      { Action = ["secretsmanager:GetSecretValue"], Resource = [data.aws_secretsmanager_secret.login.arn] },
      { Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem", "dynamodb:ConditionCheckItem"], Resource = [local.table] },
      { Action = ["sqs:SendMessage"], Resource = [aws_sqs_queue.tasks.arn] },
      { Action = ["s3:PutObject"], Resource = ["${local.bucket}/incoming/*"] },
      { Action = ["s3:GetObject"], Resource = ["${local.bucket}/spaces/*", "${local.bucket}/exports/*"] },
      { Action = ["dynamodb:Query"], Resource = ["${local.table}/index/OriginalSize"] }
    ]
    worker = [
      { Action = ["dynamodb:ConditionCheckItem"], Resource = [local.table] },
      { Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"], Resource = [local.table, "${local.table}/index/DueWork"] },
      { Action = ["dynamodb:Query"], Resource = ["${local.table}/index/OriginalSize"] },
      { Action = ["sqs:SendMessage", "sqs:GetQueueAttributes", "sqs:ReceiveMessage", "sqs:DeleteMessage"], Resource = [aws_sqs_queue.tasks.arn] },
      { Action = ["s3:GetObject", "s3:DeleteObject"], Resource = ["${local.bucket}/incoming/*"] },
      { Action = ["s3:ListBucket"], Resource = [local.bucket], Condition = { StringLike = { "s3:prefix" = "incoming/*" } } },
      { Action = ["s3:PutObject"], Resource = ["${local.bucket}/exports/*"] },
      { Action = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:RestoreObject"], Resource = ["${local.bucket}/spaces/*"] }
    ]
  }
}
resource "aws_cloudwatch_log_group" "service" {
  for_each          = local.functions
  name              = "/aws/lambda/${var.name}-${each.key}"
  retention_in_days = 30
}
resource "aws_iam_role" "service" {
  for_each = local.functions
  name     = "${var.name}-${each.key}"
  assume_role_policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "lambda.amazonaws.com" } }]
  })
}
resource "aws_iam_role_policy" "service" {
  for_each = local.functions
  name     = var.name
  role     = aws_iam_role.service[each.key].id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [for permission in concat(local.permissions[each.key], [
      { Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = ["${aws_cloudwatch_log_group.service[each.key].arn}:*"] }
    ]) : merge(permission, { Effect = "Allow" })]
  })
}
resource "aws_lambda_function" "service" {
  for_each      = local.functions
  function_name = "${var.name}-${each.key}"
  package_type  = "Image"
  image_uri     = local.image
  architectures = [local.architecture]
  role          = aws_iam_role.service[each.key].arn
  timeout       = each.key == "web" ? 28 : 300
  memory_size   = each.key == "web" ? 512 : 2048
  # The worker stages one original on disk before creating derivatives.
  ephemeral_storage {
    size = each.key == "worker" ? max(512, var.max_upload_mib + 256) : 512
  }
  environment {
    variables = merge({
      MAX_UPLOAD_MIB = tostring(var.max_upload_mib)
      TABLE_NAME     = aws_dynamodb_table.library.name
      QUEUE_URL      = aws_sqs_queue.tasks.url
      BUCKET_NAME    = aws_s3_bucket.media.id
      MODE           = each.key
      }, each.key == "web" ? {
      ADMIN_EMAIL      = var.admin_email
      LOGIN_SECRET_ARN = data.aws_secretsmanager_secret.login.arn
      LOGIN_REVISION   = var.login_revision
      PUBLIC_BASE_URL  = local.site
    } : {})
  }
  depends_on = [aws_iam_role_policy.service, aws_ecr_repository_policy.lambda]
}
