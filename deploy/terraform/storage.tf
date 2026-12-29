resource "aws_dynamodb_table" "library" {
  name                        = var.name
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "PK"
  range_key                   = "SK"
  deletion_protection_enabled = true
  dynamic "attribute" {
    for_each = { PK = "S", SK = "S", Work = "S", Due = "N", Size = "N" }
    content {
      name = attribute.key
      type = attribute.value
    }
  }
  global_secondary_index {
    name = "DueWork"
    key_schema {
      attribute_name = "Work"
      key_type       = "HASH"
    }
    key_schema {
      attribute_name = "Due"
      key_type       = "RANGE"
    }
    projection_type = "KEYS_ONLY"
  }
  global_secondary_index {
    name = "OriginalSize"
    key_schema {
      attribute_name = "Size"
      key_type       = "HASH"
    }
    projection_type    = "INCLUDE"
    non_key_attributes = ["Space", "SHA256"]
  }
  ttl {
    attribute_name = "Expires"
    enabled        = true
  }
  point_in_time_recovery { enabled = true }
  lifecycle { prevent_destroy = true }
}

resource "aws_s3_bucket" "media" {
  bucket = "${var.name}-media-${data.aws_caller_identity.current.account_id}-${var.region}"
  lifecycle {
    prevent_destroy = true
    # Changing a bucket name would replace the library's object store.
    ignore_changes = [bucket, bucket_prefix]
  }
}

resource "aws_s3_bucket_public_access_block" "media" {
  bucket                  = aws_s3_bucket.media.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_notification" "media" {
  bucket      = aws_s3_bucket.media.id
  eventbridge = true
}

resource "aws_s3_bucket_cors_configuration" "media" {
  bucket = aws_s3_bucket.media.id
  cors_rule {
    allowed_origins = [local.public_origin]
    allowed_methods = ["GET", "POST"]
    allowed_headers = ["*"]
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "media" {
  bucket = aws_s3_bucket.media.id
  dynamic "rule" {
    for_each = toset(["incoming", "exports"])
    content {
      id     = "expire-${rule.value}"
      status = "Enabled"
      filter { prefix = "${rule.value}/" }
      expiration { days = 1 }
    }
  }
}
