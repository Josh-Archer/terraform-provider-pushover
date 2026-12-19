// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// tokenCountingServer records every request so tests can prove the provider
// never reached the API with a fallback token.
func tokenCountingServer(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Value) {
	t.Helper()
	var calls atomic.Int64
	var lastToken atomic.Value
	lastToken.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		lastToken.Store(r.Form.Get("token"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","limit":10000,"remaining":9999,"reset":1767225600}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &calls, &lastToken
}

const unknownTokenConfig = `
resource "terraform_data" "token" {
  input = "app_token_from_resource"
}

provider "pushover" {
  api_token = terraform_data.token.output
}

data "pushover_limits" "this" {}
`

// Regression for #89: an api_token that is unknown at plan time must not fall
// back to PUSHOVER_API_TOKEN (a possibly different application).
func TestProvider_UnknownTokenDoesNotFallBackToEnv(t *testing.T) {
	srv, calls, lastToken := tokenCountingServer(t)
	t.Setenv("PUSHOVER_API_BASE_URL", srv.URL+"/1")
	t.Setenv("PUSHOVER_API_TOKEN", "other_app_env_token")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      unknownTokenConfig,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Unknown Pushover API Token`),
			},
		},
	})

	if n := calls.Load(); n != 0 {
		t.Fatalf("expected no API calls with an unknown api_token, got %d (last token %q)", n, lastToken.Load())
	}
}

// Without the env var, an unknown api_token must report the unknown value,
// not claim the attribute is missing.
func TestProvider_UnknownTokenWithoutEnvExplainsUnknown(t *testing.T) {
	t.Setenv("PUSHOVER_API_TOKEN", "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      unknownTokenConfig,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Unknown Pushover API Token`),
			},
		},
	})
}

func TestProvider_WhitespaceTokenIsMissing(t *testing.T) {
	t.Setenv("PUSHOVER_API_TOKEN", "")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "   " }

data "pushover_limits" "this" {}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Missing API Token`),
			},
		},
	})
}

// A statically known api_token still wins over PUSHOVER_API_TOKEN.
func TestProvider_KnownTokenOverridesEnv(t *testing.T) {
	srv, calls, lastToken := tokenCountingServer(t)
	t.Setenv("PUSHOVER_API_BASE_URL", srv.URL+"/1")
	t.Setenv("PUSHOVER_API_TOKEN", "other_app_env_token")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "configured_token" }

data "pushover_limits" "this" {}
`,
				Check: resource.TestCheckResourceAttr("data.pushover_limits.this", "remaining", "9999"),
			},
		},
	})

	if calls.Load() == 0 {
		t.Fatal("expected the limits data source to call the API")
	}
	if got := lastToken.Load(); got != "configured_token" {
		t.Fatalf("expected configured api_token to be sent, got %q", got)
	}
}
