variable "monthly_budget_usd" {
  type        = number
  description = "Monthly account-wide budget in USD. Alerts do not limit spend."
  default     = 25
  validation {
    condition     = var.monthly_budget_usd > 0
    error_message = "Budget must be positive."
  }
}
resource "aws_budgets_budget" "monthly" {
  name         = "${var.name}-account-monthly"
  budget_type  = "COST"
  time_unit    = "MONTHLY"
  limit_unit   = "USD"
  limit_amount = tostring(var.monthly_budget_usd)
  dynamic "notification" {
    for_each = { actual80 = ["ACTUAL", 80], actual100 = ["ACTUAL", 100], forecast = ["FORECASTED", 100] }
    content {
      comparison_operator        = "GREATER_THAN"
      notification_type          = notification.value[0]
      threshold_type             = "PERCENTAGE"
      threshold                  = notification.value[1]
      subscriber_email_addresses = [local.mailbox]
    }
  }
}

# Reuse an existing account monitor. Never take ownership of a shared monitor.
variable "anomaly_monitor_arn" {
  type        = string
  default     = null
  description = "Existing Cost Anomaly Detection monitor for optional daily alerts."
}
resource "aws_ce_anomaly_subscription" "daily" {
  count            = var.anomaly_monitor_arn == null ? 0 : 1
  name             = "${var.name}-anomalies"
  frequency        = "DAILY"
  monitor_arn_list = [var.anomaly_monitor_arn]
  subscriber {
    type    = "EMAIL"
    address = local.mailbox
  }
  threshold_expression {
    dimension {
      key           = "ANOMALY_TOTAL_IMPACT_ABSOLUTE"
      match_options = ["GREATER_THAN_OR_EQUAL"]
      values        = ["5"]
    }
  }
}

# An age-based tagged rule could delete a live Lambda digest.
resource "aws_ecr_lifecycle_policy" "untagged" {
  repository = aws_ecr_repository.lambda.name
  policy = jsonencode({ rules = [{
    rulePriority = 1
    description  = "Remove untagged images after 14 days"
    selection    = { tagStatus = "untagged", countType = "sinceImagePushed", countUnit = "days", countNumber = 14 }
    action       = { type = "expire" }
  }] })
}
