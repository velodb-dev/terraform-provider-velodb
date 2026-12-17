mock_provider "aws" {
  mock_resource "aws_kms_key" {
    defaults = {
      arn = "arn:aws:kms:us-east-1:111122223333:key/00000000-0000-0000-0000-000000000001"
    }
  }
}

mock_provider "velodb" {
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
    condition = alltrue([
      module.new_vpc.tde_encryption_key_id == 1,
      module.new_vpc.ebs_encryption_key_id == 1,
      module.existing_infrastructure.tde_encryption_key_id == 1,
      module.existing_infrastructure.ebs_encryption_key_id == 1,
    ])
    error_message = "Both BYOC modules must register the same-apply key for the selected uses."
  }
}
