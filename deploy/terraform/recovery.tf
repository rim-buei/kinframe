# Back up new media before any storage class transition. The web role has no access.
resource "aws_s3_bucket" "recovery" {
  bucket_prefix = "${var.name}-recovery-"
  lifecycle { prevent_destroy = true }
}
resource "aws_s3_bucket_public_access_block" "recovery" {
  bucket                  = aws_s3_bucket.recovery.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}
resource "aws_s3_bucket_versioning" "recovery" {
  bucket = aws_s3_bucket.recovery.id
  versioning_configuration { status = "Enabled" }
}
resource "aws_s3_bucket_lifecycle_configuration" "recovery" {
  bucket = aws_s3_bucket_versioning.recovery.bucket
  rule {
    id     = "retain-replaced-and-purged-media"
    status = "Enabled"
    filter { prefix = "spaces/" }
    noncurrent_version_expiration { noncurrent_days = 45 }
    expiration { expired_object_delete_marker = true }
  }
}
output "recovery_bucket" { value = aws_s3_bucket.recovery.id }

resource "aws_backup_vault" "library" {
  name = var.name
  lifecycle { prevent_destroy = true }
}
resource "aws_backup_plan" "library" {
  name = var.name
  rule {
    rule_name         = "daily-metadata"
    target_vault_name = aws_backup_vault.library.name
    schedule          = "cron(0 3 * * ? *)"
    lifecycle { delete_after = 35 }
  }
}
resource "aws_iam_role" "backup" {
  name = "${var.name}-metadata-backup"
  assume_role_policy = jsonencode({
    Version   = "2012-10-17"
    Statement = [{ Effect = "Allow", Action = "sts:AssumeRole", Principal = { Service = "backup.amazonaws.com" } }]
  })
}
resource "aws_iam_role_policy" "backup" {
  role = aws_iam_role.backup.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["dynamodb:DescribeTable", "dynamodb:CreateBackup", "dynamodb:ListTagsOfResource"], Resource = local.table },
      { Effect = "Allow", Action = ["dynamodb:DescribeBackup", "dynamodb:DeleteBackup"], Resource = "${local.table}/backup/*" }
    ]
  })
}
resource "aws_backup_selection" "library" {
  name         = var.name
  plan_id      = aws_backup_plan.library.id
  iam_role_arn = aws_iam_role.backup.arn
  resources    = [local.table]
  depends_on   = [aws_iam_role_policy.backup]
}
