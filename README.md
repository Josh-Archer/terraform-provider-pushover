# Terraform / OpenTofu Provider for Pushover

[![Tests](https://github.com/Josh-Archer/terraform-provider-pushover/actions/workflows/test.yml/badge.svg)](https://github.com/Josh-Archer/terraform-provider-pushover/actions/workflows/test.yml)

The Pushover provider lets you send push notifications, manage delivery groups, manage team membership, migrate users onto application subscriptions, and manage pre-paid license credits through [Pushover](https://pushover.net) directly from Terraform or OpenTofu.

## Features

- **Send notifications** (`pushover_message`) – Full Pushover message API including priority levels, sounds, HTML formatting, URL attachments, per-device targeting, TTL, and emergency messages with retry/expire/callback.
- **Emergency receipt lifecycle** (`pushover_receipt`) – Track acknowledgement/expiry of priority-2 messages and cancel outstanding retries when the incident is resolved.
- **Manage group membership** (`pushover_group_user`) – Add, remove, enable, or disable users in Pushover delivery groups.
- **Manage team membership** (`pushover_team_user`) – Add or remove users on a Pushover team. Refresh reads the team listing and drops a member who was removed outside Terraform.
- **Manage subscription subscribers** (`pushover_subscription_subscriber`) – Migrate an existing user key onto an application subscription and store the returned subscription user key.
- **Manage license credits** (`pushover_licenses`, `pushover_license_assignment`) – Query remaining pre-paid license credits (read-only) and explicitly assign license credits to users or email addresses.
- **Manage delivery group names** (`pushover_group`) – Rename existing Pushover delivery groups and track their names.
- **Update glance widgets** (`pushover_glances`) – Push short text or numeric data to smartwatch/lock-screen widgets via the Glances API.
- **List available sounds** (`pushover_sounds`) – Query all notification sounds available to your application.
- **Validate recipients** (`pushover_validate_user`) – Verify a user or group key and enumerate its registered devices.
- **Resilient HTTP client** – Every request has a 30s per-attempt timeout. Transient HTTP 5xx responses are retried up to 3 times, waiting at least 5s as Pushover asks (5s, 8s, 8s); `Retry-After` is honored up to the 8s cap, and a longer requested wait fails fast with a clear error. HTTP 429 (application message quota exhausted) is never retried. Emergency (priority 2) messages are never re-sent, so a server error cannot create a second, untracked emergency receipt.

## Requirements

| Tool       | Version  |
|------------|----------|
| Go         | ≥ 1.22   |
| Terraform  | ≥ 1.5    |
| OpenTofu   | ≥ 1.6    |

## Quick Start

The provider is published on the [OpenTofu registry](https://registry.opentofu.org/providers/josh-archer/pushover/latest).
It is not yet published on `registry.terraform.io`
(manual namespace step, see [#51](https://github.com/Josh-Archer/terraform-provider-pushover/issues/51)),
so Terraform configurations must use the explicit OpenTofu registry hostname below.

```hcl
# Works under both OpenTofu and Terraform.
terraform {
  required_providers {
    pushover = {
      source  = "registry.opentofu.org/josh-archer/pushover"
      version = "~> 0.0.3"
    }
  }
}

# OpenTofu only: the short source also resolves via the default registry.
# terraform {
#   required_providers {
#     pushover = {
#       source  = "josh-archer/pushover"
#       version = "~> 0.0.3"
#     }
#   }
# }

provider "pushover" {
  # Set via PUSHOVER_API_TOKEN env var or inline:
  api_token = var.pushover_api_token
}

resource "pushover_message" "deploy_notification" {
  user_key = var.pushover_user_key
  message  = "Deploy of ${var.app_name} completed successfully."
  title    = "Deployment Complete"
  priority = 1
  sound    = "magic"
  url      = "https://my-app.example.com"
  url_title = "Open Application"
}
```

## Local development install

Build from source and point the CLI at it without touching the registry:

```bash
go build -o terraform-provider-pushover .
```

```hcl
# ~/.terraformrc (Terraform) or ~/.tofurc (OpenTofu)
provider_installation {
  dev_overrides {
    "registry.opentofu.org/josh-archer/pushover" = "/path/to/build/dir"
  }
  direct {}
}
```

## Provider Configuration

| Attribute   | Type   | Required | Description |
|-------------|--------|----------|-------------|
| `api_token` | string | Yes*     | Pushover application API token. Can also be set via `PUSHOVER_API_TOKEN`. |

## Resources

### `pushover_message`

Sends a Pushover notification when created. Message configuration changes force replacement (the message is re-sent); `cancel_on_destroy` is an in-place lifecycle setting. It defaults to `false`, so destroying or replacing an emergency message does not cancel its retries unless you opt in. Protect against accidental re-sends from plan churn with the lifecycle patterns below (see also [`examples/resources/message_oneshot`](examples/resources/message_oneshot)).

```hcl
resource "pushover_message" "alert" {
  user_key  = "uYourUserOrGroupKey"
  message   = "Server CPU is at 95%"
  title     = "⚠️ High CPU Alert"
  priority  = 1
  sound     = "siren"
  url       = "https://grafana.example.com/dashboards"
  url_title = "Open Grafana"
  html      = true
}
```

**Emergency messages** (priority `2`) require `retry` and `expire`. Pair with `pushover_receipt` to track status and cancel retries when resolved:

```hcl
resource "pushover_message" "outage" {
  user_key = "uYourUserOrGroupKey"
  message  = "Production database is DOWN"
  title    = "🔴 OUTAGE"
  priority = 2
  retry    = 60     # Re-send every 60 s until acknowledged
  expire   = 3600   # Stop re-sending after 1 h
  callback = "https://ops.example.com/ack"
  # Set true to cancel retries if this message resource is destroyed.
  # Defaults to false, so destroy or replacement leaves the alert active.
  cancel_on_destroy = true
}

resource "pushover_receipt" "outage" {
  receipt = pushover_message.outage.receipt
  # destroy cancels outstanding emergency retries (default)
}

output "outage_acknowledged" {
  value = pushover_receipt.outage.acknowledged
}
```

#### Avoiding accidental re-sends

| Pattern | When to use |
|---------|-------------|
| `lifecycle { ignore_changes = all }` | True one-shot: send once, never again on plan churn |
| `idempotency_key` + `ignore_changes` on content | Re-send only when you rotate an intentional key (e.g. release version) |
| `lifecycle.replace_triggered_by` | Re-send only when another resource/value changes |
| `terraform apply -replace=…` | Manual one-off re-send |

```hcl
# One-shot: never re-send after the first apply
resource "pushover_message" "bootstrap" {
  user_key = var.pushover_user_key
  message  = "Bootstrap finished"
  lifecycle { ignore_changes = all }
}

# Version-gated: re-send only when app_version changes
resource "pushover_message" "release" {
  user_key        = var.pushover_user_key
  message         = "Release ${var.app_version} is live"
  idempotency_key = var.app_version
  lifecycle {
    ignore_changes = [message, title, priority, sound, device, url, url_title, html, monospace, ttl, timestamp, retry, expire, callback, api_token, user_key]
  }
}
```

#### Attributes

| Attribute         | Type   | Required | Description |
|-------------------|--------|----------|-------------|
| `user_key`        | string | ✅        | Pushover user or group key |
| `message`         | string | ✅        | Message body (1–1024 chars; HTML supported) |
| `api_token`       | string | –        | Per-message API token override |
| `title`           | string | –        | Message title (≤ 250 chars) |
| `url`             | string | –        | Supplementary URL (≤ 512 chars) |
| `url_title`       | string | –        | URL label (≤ 100 chars) |
| `priority`        | int    | –        | `-2` lowest · `-1` low · `0` normal · `1` high · `2` emergency |
| `sound`           | string | –        | Notification sound key |
| `device`          | string | –        | Deliver only to this device |
| `timestamp`       | int    | –        | Override message timestamp (Unix) |
| `html`            | bool   | –        | Enable HTML in message body |
| `monospace`       | bool   | –        | Display in monospace font |
| `ttl`             | int    | –        | Seconds before Pushover deletes the message (≥ 1) |
| `retry`           | int    | ✅ if priority=2 | Re-send interval in seconds (≥ 30) |
| `expire`          | int    | ✅ if priority=2 | Stop re-sending after this many seconds (1–10800) |
| `callback`        | string | –        | URL to ping when emergency message is acknowledged |
| `idempotency_key` | string | –        | Opaque key; change forces replace. Not sent to API. Use with `ignore_changes` |
| `cancel_on_destroy` | bool | – | Cancel emergency retries when destroyed (default: `false`; mutable in place) |
| `receipt`         | string | computed | Emergency receipt token |
| `request_id`      | string | computed | Pushover API request ID |

---

### `pushover_receipt`

Tracks an emergency message receipt and cancels outstanding retries when destroyed (incident resolved).

```hcl
resource "pushover_receipt" "outage" {
  receipt           = pushover_message.outage.receipt
  cancel_on_destroy = true # default
}
```

#### Attributes

| Attribute                | Type   | Required | Description |
|--------------------------|--------|----------|-------------|
| `receipt`                | string | ✅        | Emergency receipt from `pushover_message.receipt` |
| `cancel_on_destroy`      | bool   | –        | Cancel retries on destroy (default: `true`) |
| `acknowledged`           | bool   | computed | Whether any recipient acknowledged |
| `acknowledged_at`        | int    | computed | Unix time of first acknowledgement |
| `acknowledged_by`        | string | computed | Acknowledging user key |
| `acknowledged_by_device` | string | computed | Acknowledging device |
| `last_delivered_at`      | int    | computed | Last delivery attempt |
| `expired`                | bool   | computed | Whether the retry window ended |
| `expires_at`             | int    | computed | Expiry Unix timestamp |
| `called_back`            | bool   | computed | Whether callback URL was invoked |
| `called_back_at`         | int    | computed | Callback Unix timestamp |
| `request_id`             | string | computed | Last receipts API request ID |
| `id`                     | string | computed | Same as `receipt` |

---

### `pushover_group_user`

Adds a user to an existing Pushover delivery group. The group key must already exist in Pushover (create it in the [Pushover dashboard](https://pushover.net)).

```hcl
resource "pushover_group_user" "ops_team" {
  group_key = "gYourGroupKey"
  user_key  = "uYourUserKey"
  memo      = "On-call engineer"
}
```

#### Attributes

| Attribute   | Type   | Required | Description |
|-------------|--------|----------|-------------|
| `group_key` | string | ✅        | Pushover delivery group key |
| `user_key`  | string | ✅        | Pushover user key |
| `device`    | string | –        | Restrict to a specific device |
| `memo`      | string | –        | Note about this member |
| `disabled`  | bool   | –        | Disable notifications without removing (default: `false`) |
| `api_token` | string | –        | Per-resource application API token override (sensitive; changing it updates in place) |
| `id`        | string | computed | `group_key/user_key[/device]` |

---

### `pushover_team_user`

Adds a user to an existing [Pushover team](https://pushover.net/api/teams). `token` is the team API token from the team settings page (sensitive). It is separate from the provider application token. Destroying the resource removes the member (or revokes a pending invitation). Refresh treats a pending invitation (`user_id` not yet assigned) as present so plans settle, and drops a confirmed member (`user_id` assigned) when that user is no longer in the team listing.

```hcl
resource "pushover_team_user" "ada" {
  token = var.pushover_team_token
  email = "ada@example.com"
  name  = "Ada Lovelace"
  group = "Ops"
}
```

#### Attributes

| Attribute   | Type   | Required | Description |
|-------------|--------|----------|-------------|
| `token`     | string | ✅        | Team API token (sensitive) |
| `email`     | string | ✅        | Email address of the team member |
| `name`      | string | –        | Full name |
| `password`  | string | –        | Initial password (sensitive; sent only on create, retained from config in state because `terraform-plugin-framework` v1.13 lacks `WriteOnly`, `null` when omitted or imported) |
| `instant`   | bool   | –        | Include an Instant Login link in the welcome email (default: `false`) |
| `admin`     | bool   | –        | Team administrator (default: `false`) |
| `group`     | string | –        | Delivery group name (created if missing) |
| `user_id`   | string | computed | User id from the team listing (`null` while invitation is pending) |
| `id`        | string | computed | `team_token/user_id` or `team_token/email` while pending (sensitive) |

Import with `team_token/user_id`. See [docs/resources/team_user.md](docs/resources/team_user.md).

---

### `pushover_subscription_subscriber`

Migrates an existing user key onto an application subscription that already exists in the [Pushover dashboard](https://pushover.net). Destroy removes Terraform state only; Pushover has no unsubscribe API.

```hcl
resource "pushover_subscription_subscriber" "alice" {
  subscription = "your-subscription-code"
  user_key     = "uYourUserKey"
  device_name  = "iphone"
  sound        = "pushover"
}

output "alice_subscribed_user_key" {
  value     = pushover_subscription_subscriber.alice.subscribed_user_key
  sensitive = true
}
```

#### Attributes

| Attribute              | Type   | Required | Description |
|------------------------|--------|----------|-------------|
| `subscription`         | string | ✅        | Subscription code (`https://pushover.net/subscribe/CODE`) |
| `user_key`             | string | ✅        | Existing user key to migrate |
| `device_name`          | string | –        | Limit the subscription to this device |
| `sound`                | string | –        | Preferred default sound |
| `api_token`            | string | –        | Per-resource API token override |
| `subscribed_user_key`  | string | computed | Key returned by the migration API |
| `request_id`           | string | computed | Migration request ID |
| `id`                   | string | computed | `subscription/user_key[/device_name]` |

---

### `pushover_glances`

Updates a [Pushover Glances](https://pushover.net/api/glances) widget (e.g. Apple Watch complication) with short text or numeric data. This does not send a push notification.

```hcl
resource "pushover_glances" "sales" {
  user_key    = "uYourUserKey"
  title       = "Widgets Sold"
  text        = "42 today"
  badge_count = 42
  percent     = 42
}
```

#### Attributes

| Attribute     | Type   | Required | Description |
|---------------|--------|----------|-------------|
| `user_key`    | string | ✅        | Pushover user key |
| `title`       | string | –*       | Description of the data (≤ 100 chars) |
| `text`        | string | –*       | Main line of data (≤ 100 chars) |
| `subtext`     | string | –*       | Secondary line (≤ 100 chars) |
| `badge_count` | int    | –*       | Integer count (API field `count`; may be negative) |
| `percent`     | int    | –*       | Progress 0–100 |
| `device`      | string | –        | Restrict to widget on this device |
| `api_token`   | string | –        | Per-resource API token override |
| `id`          | string | computed | `user_key` or `user_key/device` |
| `request_id`  | string | computed | Latest Glances API request ID |

\* At least one of `title`, `text`, `subtext`, `badge_count`, or `percent` is required.

---

### `pushover_license_assignment`

Permanently assigns one pre-paid [Pushover license credit](https://pushover.net/api/licensing) to a user account (`user_key`) or email address (`email`).

> **Cost & Destroy Warning:** Creating or replacing this resource permanently consumes **1 non-refundable license credit**. Assignment never runs during `terraform plan` or `terraform refresh` (no network call is made on `Read`). Destroying this resource is a state-only no-op with a warning diagnostic and does not revoke the license or refund the credit.

```hcl
data "pushover_licenses" "pool" {}

resource "pushover_license_assignment" "alice" {
  user_key = "uYourUserKey"
  os       = "iOS"

  lifecycle {
    precondition {
      condition     = data.pushover_licenses.pool.credits > 0
      error_message = "No Pushover license credits remaining on this application."
    }
  }
}
```

#### Attributes

| Attribute    | Type   | Required | Description |
|--------------|--------|----------|-------------|
| `user_key`   | string | –*       | Pushover user key of the recipient (forces replacement) |
| `email`      | string | –*       | Email address of the recipient (forces replacement) |
| `os`         | string | –        | Platform restriction: `Android`, `iOS`, or `Desktop` (forces replacement) |
| `api_token`  | string | –        | Per-resource application API token override (sensitive; changing it updates in place and spends no credit) |
| `credits`    | int    | computed | Remaining license credits immediately after assignment |
| `request_id` | string | computed | Licensing API request ID |
| `id`         | string | computed | `user:<user_key>[/<os>]` or `email:<email>[/<os>]` |

\* Exactly one of `user_key` or `email` is required.

---

## Data Sources

### `pushover_sounds`

Returns all notification sounds available to your application.

```hcl
data "pushover_sounds" "available" {}

output "sound_keys" {
  value = data.pushover_sounds.available.keys
}
```

| Attribute | Type        | Description |
|-----------|-------------|-------------|
| `sounds`  | map(string) | Sound key → human-readable name |
| `keys`    | list(string)| List of sound keys (for use in `pushover_message.sound`) |

---

### `pushover_validate_user`

Validates a user or group key and returns registered devices and licenses.

```hcl
data "pushover_validate_user" "recipient" {
  user_key = var.pushover_user_key
}

output "recipient_devices" {
  value = data.pushover_validate_user.recipient.devices
}
```

| Attribute  | Type         | Description |
|------------|--------------|-------------|
| `user_key` | string       | Key to validate |
| `device`   | string       | Optional: filter to specific device |
| `api_token`| string       | Optional: per-request token override |
| `is_group` | bool         | `true` if key belongs to a group |
| `devices`  | list(string) | Registered device names |
| `licenses` | list(string) | Active license types |

---

### `pushover_licenses`

Retrieves the number of unassigned pre-paid license credits remaining on the application (`GET /1/licenses.json`). Read-only; never consumes credits.

```hcl
data "pushover_licenses" "current" {}

output "remaining_license_credits" {
  value = data.pushover_licenses.current.credits
}
```

| Attribute    | Type   | Description |
|--------------|--------|-------------|
| `api_token`  | string | Optional: per-request application token override (sensitive) |
| `credits`    | int    | Remaining unassigned license credits |
| `request_id` | string | Licensing API request ID |
| `id`         | string | Static identifier (`licenses`) |

---

## Environment Variables

| Variable              | Description |
|-----------------------|-------------|
| `PUSHOVER_API_TOKEN`  | Pushover application API token (required for live acceptance tests) |
| `PUSHOVER_USER_KEY`   | Recipient user or delivery group key (required for live acceptance tests) |
| `PUSHOVER_DEVICE`     | Optional device name override for the `pushover_validate_user` device-filter acceptance test |

## Development

```bash
# Build
go build ./...

# Unit tests, including the lifecycle contract against Terraform on PATH.
# No API key and no TF_ACC.
go test ./... -count=1 -timeout 300s

# Lifecycle contract only. The path must be absolute. OpenTofu 1.11 is
# selected by a binary whose name starts with "tofu"; the suite then sets
# TF_ACC_PROVIDER_HOST=registry.opentofu.org. These tests use httptest.
TF_ACC_TERRAFORM_PATH="$(command -v terraform)" \
  go test ./internal/provider -count=1 -timeout 300s -run '^TestLifecycleContract'
TF_ACC_TERRAFORM_PATH="$(command -v tofu)" \
  go test ./internal/provider -count=1 -timeout 300s -run '^TestLifecycleContract'

# Live acceptance tests. TF_ACC=1 requires PUSHOVER_API_TOKEN and
# PUSHOVER_USER_KEY (missing credentials fail rather than skip). Paid license
# tests stay skipped unless PUSHOVER_ALLOW_PAID_TESTS=1. See docs/lifecycle-contract.md.
TF_ACC=1 PUSHOVER_API_TOKEN=your_token PUSHOVER_USER_KEY=your_key \
  go test ./... -count=1 -timeout 300s

# Build release binaries
goreleaser build --snapshot --clean
```

`make test` runs the unit suite. `make test-lifecycle-terraform` and `make test-lifecycle-tofu` run the lifecycle filter. `make testacc` is the live acceptance command above.

### Live Acceptance Tests in CI

The `acceptance-tests` job in [`.github/workflows/test.yml`](.github/workflows/test.yml) runs weekly on a schedule and on manual `workflow_dispatch` (never on `push` or `pull_request`) to stay well within Pushover's free monthly message quota.

Required GitHub Actions secrets, read by the `acceptance-tests` job through its `acceptance` environment:

- `PUSHOVER_API_TOKEN`: Application API token for a dedicated CI Pushover application.
- `PUSHOVER_USER_KEY`: User or delivery group key for a throwaway CI recipient.

`PUSHOVER_ALLOW_PAID_TESTS` is intentionally left unset in CI so paid license assignment tests stay skipped. The job fails immediately in its first step if either required secret is missing, sends only lowest-priority (`-2`) silent (`none`) test messages while asserting `pushover_limits` before and after, and upserts one tracking issue on scheduled failure (closing it automatically when a subsequent scheduled run succeeds).

## Publishing

Every merge to `main` whose CI (`Tests`) passes is tagged and released automatically by `.github/workflows/auto-release.yml` (next patch version, or next minor for a `type!:` / `BREAKING CHANGE` commit while the major version is 0). Merges that only touch docs, Markdown, `.github/`, `examples/` or Go tests are not released; see `scripts/next-release-version.sh`.

The `release.yml` workflow publishes one tag and is started by auto-release on the tag it has just created. Pushing a `v*` tag by hand does not publish. To run it manually, start it from the tag (`gh workflow run release.yml --ref v0.0.1 -f release_tag=v0.0.1`). GoReleaser writes the release notes from the commits since the previous tag, leaving out `docs:`, `test:` and `chore:` commits.

A published release is never overwritten. Before the signing key is imported, `scripts/check-release-state.sh` looks at the GitHub release for the tag: a complete one makes the run a no-op, a missing one is built, and a partial one (some assets, or a draft with assets) fails the run. To finish a partial release, delete its leftover assets and run the workflow again.

The release assets are generated in Terraform/OpenTofu registry-compatible format (including `terraform-registry-manifest.json`, checksums, and detached checksum signature).

Required GitHub Actions secrets, read by the release job through its `release` environment:

- `GPG_PRIVATE_KEY`: ASCII-armored private key used to sign checksum files.
- `PASSPHRASE`: Passphrase for `GPG_PRIVATE_KEY` (`GPG_PASSPHRASE` is also supported for backward compatibility).

See [`.github/workflows/release.yml`](.github/workflows/release.yml) for the full workflow.
