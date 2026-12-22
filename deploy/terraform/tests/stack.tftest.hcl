mock_provider "aws" {}
variables { admin_email = "owner@example.com" }
run "fresh_stack" {
  assert {
    condition     = anytrue([for grant in local.permissions.worker : contains(grant.Action, "dynamodb:ConditionCheckItem")])
    error_message = "The worker checks album revisions when writing migrated media details."
  }
  assert {
    condition     = alltrue([for fn in aws_lambda_function.service : fn.environment[0].variables["MAX_UPLOAD_MIB"] == "100" && fn.ephemeral_storage[0].size == 512])
    error_message = "Keep the default limit and storage allocation."
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "123456789012" }
  }
  assert {
    condition     = aws_s3_bucket.media.bucket == "kinframe-media-123456789012-ap-northeast-1"
    error_message = "Use a predictable media bucket name."
  }
  assert {
    condition     = aws_budgets_budget.monthly.limit_amount == "5"
    error_message = "Default monthly budget must be USD 5."
  }
  command = plan
  assert {
    condition     = alltrue([for fn in aws_lambda_function.service : one(fn.architectures) == "arm64"])
    error_message = "Web and worker must use the ARM64 release image."
  }
  assert {
    condition     = aws_dynamodb_table.library.deletion_protection_enabled && aws_dynamodb_table.library.billing_mode == "PAY_PER_REQUEST"
    error_message = "Keep the library on demand and protected."
  }
  assert {
    condition     = aws_lambda_function.service["worker"].timeout * 6 <= aws_sqs_queue.tasks.visibility_timeout_seconds
    error_message = "Queue visibility must cover retries."
  }
  assert {
    condition     = aws_s3_bucket_public_access_block.media.block_public_policy && aws_s3_bucket_public_access_block.media.restrict_public_buckets
    error_message = "The media bucket must remain private."
  }
  assert {
    condition     = length(aws_s3_bucket_lifecycle_configuration.media.rule) == 2 && alltrue([for rule in aws_s3_bucket_lifecycle_configuration.media.rule : contains(["exports/", "incoming/"], one(rule.filter).prefix)])
    error_message = "Only exports and staging objects may expire."
  }
}

run "operational_guards" {
  command = plan
  variables {
    alert_email         = "ops@example.com"
    monthly_budget_usd  = 12
    anomaly_monitor_arn = "arn:aws:ce::123456789012:anomalymonitor/11111111-1111-4111-8111-111111111111"
  }
  assert {
    condition     = one(one(aws_backup_plan.library.rule).lifecycle).delete_after == 35
    error_message = "Retain daily metadata backups for 35 days."
  }
  assert {
    condition     = length(aws_cloudwatch_metric_alarm.operations) == 8 && aws_cloudwatch_metric_alarm.operations["dead"].threshold == 1 && aws_cloudwatch_metric_alarm.operations["exhausted"].metric_name == aws_cloudwatch_log_metric_filter.failed.metric_transformation[0].name && aws_sns_topic_subscription.operations.endpoint == "ops@example.com"
    error_message = "Monitor transport and application failures."
  }
  assert {
    condition     = aws_budgets_budget.monthly.limit_amount == "12" && length(aws_budgets_budget.monthly.notification) == 3 && length(aws_ce_anomaly_subscription.daily) == 1 && jsondecode(aws_ecr_lifecycle_policy.untagged.policy).rules[0].selection.tagStatus == "untagged"
    error_message = "Keep alerts configurable and tagged deployment images safe."
  }
  assert {
    condition     = !contains(flatten([for p in local.permissions.worker : p.Action]), "s3:DeleteObjectVersion") && !contains(flatten([for p in local.permissions.worker : p.Action]), "secretsmanager:GetSecretValue") && !contains(flatten([for p in local.permissions.web : p.Action]), "s3:DeleteObject")
    error_message = "Keep worker and web permissions separate."
  }
}
run "reject_bad_budget" {
  command = plan
  variables { monthly_budget_usd = 0 }
  expect_failures = [var.monthly_budget_usd]
}

run "topic_policy" {
  command = plan
  assert {
    condition = length(distinct(compact([
      for statement in jsondecode(aws_sns_topic_policy.operations.policy).Statement :
      try(trimspace(statement.Sid), "")
    ]))) == length(jsondecode(aws_sns_topic_policy.operations.policy).Statement)
    error_message = "Each SNS topic policy statement must have a unique nonempty Sid."
  }
  override_resource {
    target          = aws_sns_topic.operations
    override_during = plan
    values          = { arn = "arn:aws:sns:ap-northeast-1:123456789012:kinframe-operations" }
  }
  assert {
    condition = alltrue([
      for statement in jsondecode(aws_sns_topic_policy.operations.policy).Statement :
      alltrue([for action in flatten([statement.Action]) : contains([
        "SNS:GetTopicAttributes", "SNS:SetTopicAttributes", "SNS:ListSubscriptionsByTopic", "SNS:Subscribe", "SNS:Publish"
      ], action)])
    ])
    error_message = "SNS requires explicit topic actions."
  }
}

run "stable_identifiers" {
  command = plan
  variables { name = "family" }
  assert {
    condition = (
      aws_iam_role_policy.backup.name == "family-metadata-backup" &&
      aws_cloudwatch_event_target.uploads.target_id == "family-uploads-queue" &&
      aws_cloudwatch_event_target.recover.target_id == "family-recovery-worker" &&
      aws_cloudwatch_event_target.backup_failure.target_id == "family-backup-failure-topic" &&
      aws_lambda_permission.web.statement_id == "family-apigateway-invoke-web" &&
      aws_lambda_permission.recover.statement_id == "family-eventbridge-invoke-worker"
    )
    error_message = "Use the deployment name for every policy name, target ID and Lambda permission statement ID."
  }
}

run "browser_originals" {
  command = plan
  variables { public_base_url = "https://example.com/photos" }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "123456789012" }
  }
  assert {
    condition = alltrue([
      for rule in aws_s3_bucket_cors_configuration.media.cors_rule :
      contains(rule.allowed_methods, "GET") && contains(rule.allowed_methods, "POST") &&
      one(rule.allowed_origins) == "https://example.com"
    ])
    error_message = "Allow signed browser transfers only from the configured origin."
  }
}

run "large_uploads" {
  command = plan
  variables { max_upload_mib = 4096 }
  assert {
    condition     = alltrue([for fn in aws_lambda_function.service : fn.environment[0].variables["MAX_UPLOAD_MIB"] == "4096"]) && aws_lambda_function.service["worker"].ephemeral_storage[0].size == 4352 && aws_lambda_function.service["web"].ephemeral_storage[0].size == 512
    error_message = "Both functions must enforce 4 GiB and only worker storage should grow."
  }
  assert {
    condition     = aws_lambda_function.service["worker"].memory_size == 2048 && aws_lambda_function.service["web"].memory_size == 512
    error_message = "Upload limits must not change Lambda memory."
  }
}

run "reject_large_upload_limit" {
  command = plan
  variables { max_upload_mib = 4097 }
  expect_failures = [var.max_upload_mib]
}

run "reject_fractional_upload_limit" {
  command = plan
  variables { max_upload_mib = 1.5 }
  expect_failures = [var.max_upload_mib]
}
