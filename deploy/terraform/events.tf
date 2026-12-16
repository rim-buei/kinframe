resource "aws_sqs_queue" "dead" {
  name                      = "${var.name}-dead"
  message_retention_seconds = 1209600
}
resource "aws_sqs_queue" "tasks" {
  name                       = "${var.name}-tasks"
  visibility_timeout_seconds = 1800
  redrive_policy             = jsonencode({ deadLetterTargetArn = aws_sqs_queue.dead.arn, maxReceiveCount = 5 })
}
resource "aws_cloudwatch_event_rule" "uploads" {
  name = "${var.name}-uploads"
  event_pattern = jsonencode({
    source      = ["aws.s3"]
    detail-type = ["Object Created"]
    detail      = { bucket = { name = [aws_s3_bucket.media.id] }, object = { key = [{ prefix = "incoming/" }] } }
  })
}
resource "aws_sqs_queue_policy" "uploads" {
  queue_url = aws_sqs_queue.tasks.url
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "events.amazonaws.com" }
      Action    = "sqs:SendMessage"
      Resource  = aws_sqs_queue.tasks.arn
      Condition = { ArnEquals = { "aws:SourceArn" = aws_cloudwatch_event_rule.uploads.arn } }
    }]
  })
}
resource "aws_cloudwatch_event_target" "uploads" {
  target_id = "${var.name}-uploads-queue"
  lifecycle { create_before_destroy = true }
  rule       = aws_cloudwatch_event_rule.uploads.name
  arn        = aws_sqs_queue.tasks.arn
  input_path = "$.detail.object.key"
  depends_on = [aws_sqs_queue_policy.uploads]
}
resource "aws_lambda_event_source_mapping" "tasks" {
  function_name    = aws_lambda_function.service["worker"].arn
  event_source_arn = aws_sqs_queue.tasks.arn
  batch_size       = 1
  scaling_config { maximum_concurrency = 4 }
}
resource "aws_cloudwatch_event_rule" "recover" {
  name                = "${var.name}-recover"
  schedule_expression = "rate(5 minutes)"
}
resource "aws_lambda_permission" "recover" {
  statement_id  = "${var.name}-eventbridge-invoke-worker"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.service["worker"].function_name
  principal     = "events.amazonaws.com"
  source_arn    = aws_cloudwatch_event_rule.recover.arn
}
resource "aws_cloudwatch_event_target" "recover" {
  target_id = "${var.name}-recovery-worker"
  lifecycle { create_before_destroy = true }
  rule       = aws_cloudwatch_event_rule.recover.name
  arn        = aws_lambda_function.service["worker"].arn
  depends_on = [aws_lambda_permission.recover]
}
