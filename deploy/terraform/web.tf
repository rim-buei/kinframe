resource "aws_apigatewayv2_api" "web" {
  name          = var.name
  protocol_type = "HTTP"
}
resource "aws_apigatewayv2_stage" "web" {
  api_id      = aws_apigatewayv2_api.web.id
  name        = "$default"
  auto_deploy = true
  default_route_settings {
    throttling_burst_limit = 100
    throttling_rate_limit  = 50
  }
}
resource "aws_apigatewayv2_integration" "web" {
  api_id                 = aws_apigatewayv2_api.web.id
  integration_type       = "AWS_PROXY"
  integration_uri        = aws_lambda_function.service["web"].invoke_arn
  payload_format_version = "2.0"
}
resource "aws_apigatewayv2_route" "web" {
  api_id    = aws_apigatewayv2_api.web.id
  route_key = "$default"
  target    = "integrations/${aws_apigatewayv2_integration.web.id}"
}
resource "aws_lambda_permission" "web" {
  statement_id  = "${var.name}-apigateway-invoke-web"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.service["web"].function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.web.execution_arn}/*"
}

resource "aws_cloudfront_distribution" "site" {
  enabled      = true
  http_version = "http2and3"
  origin {
    origin_id   = "web"
    domain_name = trimprefix(aws_apigatewayv2_api.web.api_endpoint, "https://")
    custom_origin_config {
      http_port              = 80
      https_port             = 443
      origin_protocol_policy = "https-only"
      origin_ssl_protocols   = ["TLSv1.2"]
    }
  }
  default_cache_behavior {
    target_origin_id       = "web"
    viewer_protocol_policy = "redirect-to-https"
    allowed_methods        = ["GET", "HEAD", "OPTIONS", "PUT", "PATCH", "POST", "DELETE"]
    cached_methods         = ["GET", "HEAD"]
    # CachingDisabled + AllViewerExceptHostHeader for private HTTP API traffic.
    cache_policy_id          = "4135ea2d-6df8-44a3-9df3-4b5a84be39ad"
    origin_request_policy_id = "b689b0a8-53d0-40ab-baf2-68738e2966ac"
  }
  restrictions {
    geo_restriction { restriction_type = "none" }
  }
  viewer_certificate { cloudfront_default_certificate = true }
}
output "site" { value = local.site }
output "google_callback" { value = "${local.site}/auth/callback/google" }
output "bucket" { value = aws_s3_bucket.media.id }
output "table" { value = aws_dynamodb_table.library.name }

variable "public_base_url" {
  type        = string
  default     = ""
  description = "Optional external HTTPS origin and path served by a reverse proxy, without a trailing slash."
  validation {
    condition     = var.public_base_url == "" || can(regex("^https://[a-z0-9.-]+(/[a-zA-Z0-9_-]+)*$", var.public_base_url))
    error_message = "Use an HTTPS URL such as https://example.com/photos without a trailing slash."
  }
}

locals {
  site          = var.public_base_url == "" ? "https://${aws_cloudfront_distribution.site.domain_name}" : var.public_base_url
  public_origin = "https://${split("/", local.site)[2]}"
}

output "cloudfront_host" { value = aws_cloudfront_distribution.site.domain_name }
