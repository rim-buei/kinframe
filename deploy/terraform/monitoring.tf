variable "alert_email" {
  type        = string
  default     = null
  description = "Operations mailbox. Defaults to the bootstrap administrator."
  validation {
    condition     = var.alert_email == null || can(regex("^[^@ ]+@[^@ ]+$", var.alert_email))
    error_message = "Enter an operations email address."
  }
}
locals {
  mailbox = coalesce(var.alert_email, var.admin_email)
  alarms = merge({
    for pair in setproduct(local.functions, toset(["Errors", "Throttles"])) :
    "${pair[0]}-${lower(pair[1])}" => {
      namespace  = "AWS/Lambda", metric = pair[1], stat = "Sum", threshold = 1
      dimensions = { FunctionName = aws_lambda_function.service[pair[0]].function_name }
    }
    }, {
    backlog = {
      namespace  = "AWS/SQS", metric = "ApproximateAgeOfOldestMessage", stat = "Maximum", threshold = 900
      dimensions = { QueueName = aws_sqs_queue.tasks.name }
    }
    dead = {
      namespace  = "AWS/SQS", metric = "ApproximateNumberOfMessagesVisible", stat = "Maximum", threshold = 1
      dimensions = { QueueName = aws_sqs_queue.dead.name }
    }
    responses = {
      namespace  = "AWS/ApiGateway", metric = "5xx", stat = "Sum", threshold = 1
      dimensions = { ApiId = aws_apigatewayv2_api.web.id }
    }
    exhausted = {
      namespace  = "Kinframe/${var.name}", metric = "Exhausted", stat = "Sum", threshold = 1
      dimensions = {}
    }
  })
}
resource "aws_sns_topic" "operations" { name = "${var.name}-operations" }
resource "aws_sns_topic_subscription" "operations" {
  topic_arn = aws_sns_topic.operations.arn
  protocol  = "email"
  endpoint  = local.mailbox
}
resource "aws_cloudwatch_log_metric_filter" "failed" {
  name           = "${var.name}-exhausted"
  pattern        = "\"task_exhausted\""
  log_group_name = aws_cloudwatch_log_group.service["worker"].name
  metric_transformation {
    namespace = "Kinframe/${var.name}"
    name      = "Exhausted"
    value     = "1"
  }
}
resource "aws_cloudwatch_metric_alarm" "operations" {
  for_each            = local.alarms
  alarm_name          = "${var.name}-${each.key}"
  comparison_operator = "GreaterThanOrEqualToThreshold"
  evaluation_periods  = 1
  period              = 300
  statistic           = each.value.stat
  metric_name         = each.value.metric
  namespace           = each.value.namespace
  dimensions          = each.value.dimensions
  threshold           = each.value.threshold
  treat_missing_data  = "notBreaching"
  alarm_actions       = [aws_sns_topic.operations.arn]
}
resource "aws_cloudwatch_event_rule" "backup_failure" {
  name = "${var.name}-backup-failure"
  event_pattern = jsonencode({
    source      = ["aws.backup"]
    detail-type = ["Backup Job State Change"]
    detail      = { resourceArn = [local.table], state = ["FAILED", "ABORTED", "EXPIRED", "PARTIAL"] }
  })
}
resource "aws_sns_topic_policy" "operations" {
  arn = aws_sns_topic.operations.arn
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "TopicOwner"
        Effect    = "Allow"
        Principal = { AWS = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:root" }
        # SNS rejects service wildcards in topic policies.
        Action = [
          "SNS:GetTopicAttributes", "SNS:SetTopicAttributes",
          "SNS:ListSubscriptionsByTopic", "SNS:Subscribe", "SNS:Publish"
        ]
        Resource = aws_sns_topic.operations.arn
      },
      {
        Sid       = "CloudWatchAlarmPublish"
        Effect    = "Allow"
        Principal = { Service = "cloudwatch.amazonaws.com" }
        Action    = "SNS:Publish"
        Resource  = aws_sns_topic.operations.arn
        Condition = { ArnLike = { "aws:SourceArn" = "arn:${data.aws_partition.current.partition}:cloudwatch:${var.region}:${data.aws_caller_identity.current.account_id}:alarm:${var.name}-*" } }
      },
      {
        Sid       = "EventBridgePublish"
        Effect    = "Allow"
        Principal = { Service = "events.amazonaws.com" }
        Action    = "SNS:Publish"
        Resource  = aws_sns_topic.operations.arn
      }
    ]
  })
}
resource "aws_cloudwatch_event_target" "backup_failure" {
  target_id = "${var.name}-backup-failure-topic"
  lifecycle { create_before_destroy = true }
  rule       = aws_cloudwatch_event_rule.backup_failure.name
  arn        = aws_sns_topic.operations.arn
  depends_on = [aws_sns_topic_policy.operations]
}
output "operations_topic" { value = aws_sns_topic.operations.arn }
