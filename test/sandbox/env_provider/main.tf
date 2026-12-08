terraform {
  required_providers {
    velodb = {
      source  = "velodb-dev/velodb"
      version = ">= 1.3.0"
    }
  }
}

provider "velodb" {}

variable "warehouse_name" {
  type = string
}

data "velodb_warehouses" "env" {
  name            = var.warehouse_name
  cloud_provider  = "aws"
  region          = "us-east-1"
  deployment_mode = "SaaS"
}

output "total" {
  value = data.velodb_warehouses.env.total
}
