# terraform-provider-ovh (`ovhx`)

Terraform provider for the OVHcloud API calls that the official [`ovh/ovh`](https://github.com/ovh/terraform-provider-ovh) provider has no resource for.
It is used next to the official one, not instead of it. Resources are prefixed `ovhx_` so that the two never collide.

| Resource                      | Covers                                                    |
| ----------------------------- | --------------------------------------------------------- |
| `ovhx_email_account`          | MX Plan (new generation) and Exchange mailboxes           |
| `ovhx_email_alias`            | Their aliases                                             |
| `ovhx_email_object`           | Exchange shared mailboxes, mailing lists and resources    |
| `ovhx_email_permission`       | Full access, send as, list membership                     |
| `ovhx_zimbra_organization`    | Zimbra organizations (APIv2)                              |
| `ovhx_zimbra_domain`          | Zimbra mail domains                                       |
| `ovhx_zimbra_account`         | Zimbra mailboxes                                          |
| `ovhx_api_call`               | Any other call, such as deleting a DNS record             |
| Data source `ovhx_mxplan_service` | The MX Plan that holds a domain                       |
| Data source `ovhx_api_call`   | Any `GET`                                                 |

Arguments of each are in [`docs/`](./docs). Nothing is ever ordered: mailboxes go on accounts already paid for.

**Destroying a mailbox resource deletes the mailbox and its content.**

## Use

Terraform 1.11 or later. The provider is not on the Terraform Registry: build it into the local plugin folder, with Go.

```sh
dir="$HOME/.terraform.d/plugins/registry.terraform.io/tomgrv/ovh/0.0.1/$(go env GOOS)_$(go env GOARCH)"
CGO_ENABLED=0 go build -trimpath -o "$dir/terraform-provider-ovh_v0.0.1" .
```

See [`examples/provider/provider.tf`](./examples/provider/provider.tf).

## Moving from `local-exec` scripts

Mailboxes, shared objects, aliases and rights are **adopted** when they exist: the first apply creates nothing and changes no password.

A `terraform_data` with a `when = destroy` provisioner **deletes the real object** when it is removed from the configuration.
Take it out of the state without running the provisioner, in the same change that adds the new resources:

```hcl
removed {
  from = terraform_data.deletion
  lifecycle { destroy = false }
}
```

## Develop

```sh
go vet ./...
TF_ACC=1 go test ./...   # fake OVHcloud API, no account needed
go generate ./...        # docs/
```

Request and response shapes come from the scripts this provider replaces and from the sources of the OVHcloud control panel.
They have not been run against a live account: check the first plan and apply of each resource.

## Also in this repository

The repository was created from the [Dev Container template](./src/default), which is still published from `src/`.
