locals {
  functions = toset(["web", "worker"])
  bucket    = aws_s3_bucket.media.arn
  table     = aws_dynamodb_table.library.arn
  permissions = {
    web = [
      { Action = ["secretsmanager:GetSecretValue"], Resource = [data.aws_secretsmanager_secret.login.arn] },
      { Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:DeleteItem"], Resource = [local.table] },
      { Action = ["sqs:SendMessage"], Resource = [aws_sqs_queue.tasks.arn] },
      { Action = ["s3:PutObject"], Resource = ["${local.bucket}/incoming/*"] },
      { Action = ["s3:GetObject"], Resource = ["${local.bucket}/spaces/*", "${local.bucket}/exports/*"] }
    ]
    worker = [
      { Action = ["s3:PutObject", "s3:DeleteObject"], Resource = ["${aws_s3_bucket.recovery.arn}/spaces/*"] },
      { Action = ["dynamodb:GetItem", "dynamodb:Query", "dynamodb:PutItem", "dynamodb:UpdateItem"], Resource = [local.table, "${local.table}/index/DueWork"] },
      { Action = ["sqs:SendMessage", "sqs:GetQueueAttributes", "sqs:ReceiveMessage", "sqs:DeleteMessage"], Resource = [aws_sqs_queue.tasks.arn] },
      { Action = ["s3:GetObject"], Resource = ["${local.bucket}/incoming/*"] },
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
  architectures = ["x86_64"]
  role          = aws_iam_role.service[each.key].arn
  timeout       = each.key == "web" ? 28 : 300
  memory_size   = each.key == "web" ? 512 : 2048
  environment {
    variables = merge({
      TABLE_NAME                                = aws_dynamodb_table.library.name
      QUEUE_URL                                 = aws_sqs_queue.tasks.url
      BUCKET_NAME                               = aws_s3_bucket.media.id
      MODE                                      = each.key
      }, each.key == "worker" ? { BACKUP_BUCKET = aws_s3_bucket.recovery.id } : {}, each.key == "web" ? {
      ADMIN_EMAIL                               = var.admin_email
      LOGIN_SECRET_ARN                          = data.aws_secretsmanager_secret.login.arn
      LOGIN_REVISION                            = var.login_revision
      PUBLIC_BASE_URL                           = local.site
    } : {})
  }
  depends_on = [aws_s3_bucket_versioning.recovery, aws_iam_role_policy.service, aws_ecr_repository_policy.lambda]
}
