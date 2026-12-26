---
page_title: "pushover_group Resource - pushover"
subcategory: ""
description: |-
  Manages the name of an existing Pushover delivery group.
---

# pushover_group (Resource)

Manages the name of an existing Pushover delivery group. Create the group first in the Pushover dashboard or through the Pushover API. This resource renames that group when created and when `name` changes.

Destroying the resource only stops Terraform from managing the group. Pushover does not provide a group deletion endpoint, so the group and its members remain in Pushover.

## Example Usage

```terraform
resource "pushover_group" "operations" {
  group_key = var.pushover_group_key
  name      = "Operations"
}

resource "pushover_group_user" "on_call" {
  group_key = pushover_group.operations.group_key
  user_key  = var.pushover_user_key
}
```

## Schema

### Required

- `group_key` (String) — Key of the existing Pushover delivery group. **(Forces replacement)**
- `name` (String) — Desired group name. Changes rename the group in place.

### Optional

- `api_token` (String, Sensitive) — Override the provider-level application API token for this resource. Pushover groups belong to the account that owns the token, so set this when the group is owned by a different application or account than the provider token. Changing it updates in place; the group is not touched.

### Read-Only

- `id` (String) — Same as `group_key`.

## Import

Import an existing group using its group key. Terraform reads the current group name after import.

Import reads the group with the provider-level token, because `api_token` is not in state until the next apply. To import a group that the provider token can't read, import with a provider block (or alias) configured with the owning token.

```shell
terraform import pushover_group.operations gYourGroupKey
```
