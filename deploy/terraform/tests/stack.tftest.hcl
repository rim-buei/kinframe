mock_provider "aws" {}
variables { admin_email = "owner@example.com" }
run "fresh_stack" {
  command = plan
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
