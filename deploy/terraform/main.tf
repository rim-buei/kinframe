terraform {
  backend "s3" {
    encrypt      = true
    use_lockfile = true
  }

  required_version = ">= 1.10, < 2.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 6.75"
    }
  }
}

variable "region" {
  type    = string
  default = "ap-northeast-1"
}

variable "name" {
  type    = string
  default = "kinframe"
  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,27}[a-z0-9]$", var.name))
    error_message = "Use 3-29 lowercase letters, digits or hyphens, starting with a letter and ending with a letter or digit."
  }
}

variable "admin_email" {
  type = string
  validation {
    condition     = can(regex("^[^@ ]+@[^@ ]+$", var.admin_email))
    error_message = "Set the bootstrap administrator email."
  }
}

variable "login_secret" {
  type        = string
  default     = "kinframe/login"
  description = "Name of the existing Secrets Manager secret in this region."
}

provider "aws" {
  region = var.region
  default_tags {
    tags = { Application = var.name }
  }
}

data "aws_secretsmanager_secret" "login" {
  name = var.login_secret
}

variable "login_revision" {
  type        = string
  default     = "1"
  description = "Change to restart web Lambda environments after login secret rotation."
}
