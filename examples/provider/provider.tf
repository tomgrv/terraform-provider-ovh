terraform {
  required_version = ">= 1.11.0"

  required_providers {
    ovh  = { source = "ovh/ovh" }
    ovhx = { source = "tomgrv/ovhx" }
  }
}

# Both providers read OVH_ENDPOINT, OVH_APPLICATION_KEY, OVH_APPLICATION_SECRET and OVH_CONSUMER_KEY.
provider "ovh" {}
provider "ovhx" {}

data "ovhx_mxplan_service" "mail" {
  domain = "example.org"
}

resource "random_password" "jane" {
  length = 30
}

resource "ovhx_email_account" "jane" {
  service_path     = data.ovhx_mxplan_service.mail.service_path
  email            = "jane.doe@example.org"
  display_name     = "Jane Doe"
  password         = random_password.jane.result
  password_version = 1

  lifecycle {
    prevent_destroy = true # destroying deletes the mailbox and its content
  }
}
