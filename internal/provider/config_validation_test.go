// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// Regression tests for issue #79: cross-attribute rules must fail at
// validate/plan time (PlanOnly, no API calls) rather than during apply.

const configValidationProvider = `
provider "pushover" { api_token = "fake_token_for_validation_test" }
`

func planOnlyExpectError(t *testing.T, body string, want string) {
	t.Helper()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      configValidationProvider + body,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(want),
		}},
	})
}

func planOnlyExpectOK(t *testing.T, body string) {
	t.Helper()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:             configValidationProvider + body,
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		}},
	})
}

func TestMessageValidateConfig_EmergencyMissingRetryAndExpire(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  message  = "x"
  priority = 2
}`, `Missing Emergency Fields`)
}

func TestMessageValidateConfig_EmergencyMissingExpireOnly(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  message  = "x"
  priority = 2
  retry    = 60
}`, `(?s)Missing Emergency Fields.*expire`)
}

func TestMessageValidateConfig_EmergencyComplete(t *testing.T) {
	t.Parallel()
	planOnlyExpectOK(t, `
resource "pushover_message" "m" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  message  = "x"
  priority = 2
  retry    = 60
  expire   = 3600
  callback = "https://example.com/ack"
}`)
}

func TestMessageValidateConfig_EmergencyFieldsUnknownAtPlan(t *testing.T) {
	t.Parallel()
	// terraform_data output is unknown during the first plan; validation must not
	// treat the unknown priority as an error.
	planOnlyExpectOK(t, `
resource "terraform_data" "p" { input = 2 }
resource "pushover_message" "m" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  message  = "x"
  priority = terraform_data.p.output
  retry    = 60
  expire   = 3600
}`)
}

func TestMessageValidateConfig_EmergencyFieldsIgnoredWarningOnly(t *testing.T) {
	t.Parallel()
	// retry/expire/callback on a non-emergency message is a warning, not an error.
	planOnlyExpectOK(t, `
resource "pushover_message" "m" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  message  = "x"
  priority = 1
  retry    = 60
  expire   = 3600
}`)
}

func TestMessageValidateConfig_HTMLAndMonospace(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key  = "utest1234567890abcdefghijklmnopqr"
  message   = "x"
  html      = true
  monospace = true
}`, `html and monospace cannot both be true`)
}

func TestMessageValidateConfig_HTMLWithMonospaceFalse(t *testing.T) {
	t.Parallel()
	planOnlyExpectOK(t, `
resource "pushover_message" "m" {
  user_key  = "utest1234567890abcdefghijklmnopqr"
  message   = "<b>x</b>"
  html      = true
  monospace = false
}`)
}

func TestMessageValidateConfig_BothAttachments(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key          = "utest1234567890abcdefghijklmnopqr"
  message           = "x"
  attachment        = "/tmp/img.png"
  attachment_base64 = "aGVsbG8="
  attachment_type   = "image/png"
}`, `Only one of attachment or attachment_base64`)
}

func TestMessageValidateConfig_AttachmentTypeAlone(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key        = "utest1234567890abcdefghijklmnopqr"
  message         = "x"
  attachment_type = "image/png"
}`, `attachment_type requires either attachment or attachment_base64`)
}

func TestMessageValidateConfig_Base64WithoutType(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_message" "m" {
  user_key          = "utest1234567890abcdefghijklmnopqr"
  message           = "x"
  attachment_base64 = "aGVsbG8="
}`, `attachment_type is required when attachment_base64 is set`)
}

func TestMessageValidateConfig_Base64WithType(t *testing.T) {
	t.Parallel()
	planOnlyExpectOK(t, `
resource "pushover_message" "m" {
  user_key          = "utest1234567890abcdefghijklmnopqr"
  message           = "x"
  attachment_base64 = "aGVsbG8="
  attachment_type   = "image/png"
}`)
}

func TestGlancesValidateConfig_NoDataFields(t *testing.T) {
	t.Parallel()
	planOnlyExpectError(t, `
resource "pushover_glances" "g" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  device   = "watch"
}`, `Missing Glance Data`)
}

func TestGlancesValidateConfig_UnknownFieldCountsAsSet(t *testing.T) {
	t.Parallel()
	planOnlyExpectOK(t, `
resource "terraform_data" "t" { input = "42 today" }
resource "pushover_glances" "g" {
  user_key = "utest1234567890abcdefghijklmnopqr"
  text     = terraform_data.t.output
}`)
}
