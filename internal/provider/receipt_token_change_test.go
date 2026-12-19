// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"net/http"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Changing api_token on a live receipt must be an in-place update. A
// replacement would run Delete, which cancels the emergency notification
// while the incident is still open (issue #81).
func TestReceiptResource_APITokenChangeIsInPlaceAndNeverCancels(t *testing.T) {
	const rotated = "rotated-app-token"
	var mu sync.Mutex
	var cancels int
	readTokens := map[string]int{}
	cancelTokens := map[string]int{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/receipts/"+lifecycleReceipt+".json":
			mu.Lock()
			readTokens[r.URL.Query().Get("token")]++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-receipt","acknowledged":0,"acknowledged_at":0,"acknowledged_by":"","acknowledged_by_device":"","last_delivered_at":10,"expired":0,"expires_at":4102444800,"called_back":0,"called_back_at":0}`)
		case r.Method == http.MethodPost && r.URL.Path == "/receipts/"+lifecycleReceipt+"/cancel.json":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			mu.Lock()
			cancels++
			cancelTokens[r.FormValue("token")]++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-cancel"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}

	base := lifecycleProviderHCL + `
resource "pushover_receipt" "outage" {
  receipt = "` + lifecycleReceipt + `"
}
`
	// Same token moved from the provider block into the resource.
	sameToken := lifecycleProviderHCL + `
resource "pushover_receipt" "outage" {
  receipt   = "` + lifecycleReceipt + `"
  api_token = "` + lifecycleAppToken + `"
}
`
	rotatedToken := lifecycleProviderHCL + `
resource "pushover_receipt" "outage" {
  receipt   = "` + lifecycleReceipt + `"
  api_token = "` + rotated + `"
}
`

	runLifecycle(t, handler, []resource.TestStep{
		{Config: base},
		{
			Config: sameToken,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pushover_receipt.outage", plancheck.ResourceActionUpdate),
				},
			},
		},
		{
			Config: rotatedToken,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pushover_receipt.outage", plancheck.ResourceActionUpdate),
				},
			},
			Check: func(_ *terraform.State) error {
				mu.Lock()
				defer mu.Unlock()
				if cancels != 0 {
					t.Errorf("cancel calls before destroy = %d, want 0 (token change must not cancel the emergency)", cancels)
				}
				if readTokens[rotated] == 0 {
					t.Errorf("receipt was never re-read with the rotated token; reads by token: %v", readTokens)
				}
				return nil
			},
		},
		{
			Config:             rotatedToken,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
	})
	if cancels != 1 || cancelTokens[rotated] != 1 {
		t.Fatalf("destroy cancels = %d by token %v, want exactly 1 with the rotated token", cancels, cancelTokens)
	}
}
