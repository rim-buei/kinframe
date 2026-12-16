mock_provider "aws" {}
run "protected_state" {
  command = plan
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "123456789012" }
  }
  assert {
    condition     = aws_s3_bucket.state.bucket == "kinframe-state-123456789012-ap-northeast-1"
    error_message = "Use a predictable state bucket name."
  }
  assert {
    condition     = one(aws_s3_bucket_versioning.state.versioning_configuration).status == "Enabled" && aws_s3_bucket_public_access_block.state.block_public_policy && one(one(aws_s3_bucket_server_side_encryption_configuration.state.rule).apply_server_side_encryption_by_default).sse_algorithm == "AES256"
    error_message = "State must be private, versioned and encrypted."
  }
}
