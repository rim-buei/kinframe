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
  name = "${var.name}-metadata-backup"
  lifecycle { create_before_destroy = true }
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
