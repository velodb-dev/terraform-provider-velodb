mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "111122223333" }
  }
  mock_resource "aws_kms_key" {
    defaults = {
      arn = "arn:aws:kms:us-east-1:111122223333:key/00000000-0000-0000-0000-000000000001"
    }
  }
}

mock_provider "velodb" {
  mock_data "velodb_aws_data_access_assume_role_policy" {
    defaults = { json = "{}" }
  }
  mock_data "velodb_aws_assume_role_policy" {
    defaults = { json = "{}" }
  }
  mock_data "velodb_aws_crossaccount_policy" {
    defaults = { json = "{}" }
  }
  mock_data "velodb_aws_data_access_policy" {
    defaults = { json = "{}" }
  }
  mock_data "velodb_byoc_prerequisites" {
    defaults = {
      deployment_assumer_role_arn = "arn:aws:iam::111122223333:role/deploy"
      endpoint_service_name       = "com.amazonaws.vpce.us-east-1.vpce-svc-test"
      external_id                 = "kms-plan-test"
    }
  }
  mock_resource "velodb_encryption_key" {
    defaults = { id = 1 }
  }
}

run "same_apply_external_key" {
  command = apply

  # Exercise the registration dependency graph without provisioning a warehouse.
  plan_options {
    target = [
      module.new_vpc.velodb_encryption_key.tde[0],
      module.new_vpc.velodb_encryption_key.ebs[0],
      module.existing_infrastructure.velodb_encryption_key.tde[0],
      module.existing_infrastructure.velodb_encryption_key.ebs[0],
    ]
  }

  assert {
    condition     = output.encryption_key_ids == [1, 1, 1, 1]
    error_message = "Both BYOC modules must register the same-apply key for the selected uses."
  }
}
