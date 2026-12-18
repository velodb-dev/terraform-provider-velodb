terraform {
  required_providers {
    aws = {
      source = "hashicorp/aws"
    }
    velodb = {
      source = "velodb-dev/velodb"
    }
  }
}

resource "aws_kms_key" "external" {
  description = "External KMS key for a mock-only plan"
}

module "new_vpc" {
  source = "../../modules/aws_byoc"

  region         = "us-east-1"
  zones          = ["us-east-1a"]
  name_prefix    = "kms-plan-test"
  bucket_name    = "kms-plan-test"
  admin_password = "TestOnlyPass123!"

  register_external_tde_key = true
  tde_kms_key_arn           = aws_kms_key.external.arn
  register_external_ebs_key = true
  ebs_kms_key_arn           = aws_kms_key.external.arn
}

module "existing_infrastructure" {
  source = "../../modules/aws_byoc_existing"

  region                    = "us-east-1"
  name_prefix               = "kms-plan-test"
  bucket_name               = "kms-plan-test"
  admin_password            = "TestOnlyPass123!"
  vpc_id                    = "vpc-test"
  subnet_ids_by_zone        = { "us-east-1a" = "subnet-test" }
  security_group_id         = "sg-test"
  endpoint_id               = "vpce-test"
  data_credential_arn       = "arn:aws:iam::111122223333:instance-profile/data"
  deployment_credential_arn = "arn:aws:iam::111122223333:role/deploy"

  register_external_tde_key = true
  tde_kms_key_arn           = aws_kms_key.external.arn
  register_external_ebs_key = true
  ebs_kms_key_arn           = aws_kms_key.external.arn
}

output "encryption_key_ids" {
  value = [
    module.new_vpc.tde_encryption_key_id,
    module.new_vpc.ebs_encryption_key_id,
    module.existing_infrastructure.tde_encryption_key_id,
    module.existing_infrastructure.ebs_encryption_key_id,
  ]
}
