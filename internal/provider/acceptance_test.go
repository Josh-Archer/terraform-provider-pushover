// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	accMessagePriority = -2
	accMessageSound    = "none"
)

type limitsSnapshot struct {
	Limit     int64
	Remaining int64
	Reset     int64
}

func captureLimits(resourceName string, dst *limitsSnapshot, logFn func(string, ...any), label string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("resource %s not found in state", resourceName)
		}
		attrs := rs.Primary.Attributes
		if attrs["id"] != "limits" {
			return fmt.Errorf("expected %s id 'limits', got %q", resourceName, attrs["id"])
		}

		limit, err := strconv.ParseInt(attrs["limit"], 10, 64)
		if err != nil {
			return fmt.Errorf("parse %s limit %q: %w", resourceName, attrs["limit"], err)
		}
		remaining, err := strconv.ParseInt(attrs["remaining"], 10, 64)
		if err != nil {
			return fmt.Errorf("parse %s remaining %q: %w", resourceName, attrs["remaining"], err)
		}
		reset, err := strconv.ParseInt(attrs["reset"], 10, 64)
		if err != nil {
			return fmt.Errorf("parse %s reset %q: %w", resourceName, attrs["reset"], err)
		}

		if limit <= 0 {
			return fmt.Errorf("expected %s limit > 0, got %d", resourceName, limit)
		}
		if remaining < 0 {
			return fmt.Errorf("expected %s remaining >= 0, got %d", resourceName, remaining)
		}
		if reset <= 0 {
			return fmt.Errorf("expected %s reset > 0, got %d", resourceName, reset)
		}

		*dst = limitsSnapshot{
			Limit:     limit,
			Remaining: remaining,
			Reset:     reset,
		}
		if logFn != nil {
			logFn("pushover_limits (%s): limit=%d remaining=%d reset=%d", label, limit, remaining, reset)
		}
		return nil
	}
}

func checkLimitsAfterSend(before, after *limitsSnapshot, logFn func(string, ...any)) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if after.Limit <= 0 {
			return fmt.Errorf("expected after limit > 0, got %d", after.Limit)
		}
		if after.Remaining < 0 {
			return fmt.Errorf("expected after remaining >= 0, got %d", after.Remaining)
		}
		if after.Reset <= 0 {
			return fmt.Errorf("expected after reset > 0, got %d", after.Reset)
		}

		used := before.Remaining - after.Remaining
		if logFn != nil {
			logFn("pushover_limits quota delta: before_remaining=%d after_remaining=%d used=%d (limit=%d reset=%d)",
				before.Remaining, after.Remaining, used, after.Limit, after.Reset)
		}

		switch {
		case after.Reset == before.Reset:
			if after.Remaining >= before.Remaining {
				return fmt.Errorf("expected remaining quota to decrement after sending message: before=%d after=%d", before.Remaining, after.Remaining)
			}
		case after.Reset > before.Reset:
			if logFn != nil {
				logFn("pushover_limits monthly quota reset occurred between before (reset=%d) and after (reset=%d)", before.Reset, after.Reset)
			}
			if after.Remaining >= after.Limit {
				return fmt.Errorf("expected remaining (%d) < limit (%d) after monthly reset and message send", after.Remaining, after.Limit)
			}
		default:
			return fmt.Errorf("expected reset timestamp not to move backwards: before=%d after=%d", before.Reset, after.Reset)
		}

		return nil
	}
}

func runMessageAndLimitsSteps(t *testing.T, userKey string, unitTest bool) (limitsSnapshot, limitsSnapshot) {
	t.Helper()

	var before, after limitsSnapshot

	messageBlock := fmt.Sprintf(`
resource "pushover_message" "acc_quiet" {
  user_key = %q
  title    = "terraform-provider-pushover CI"
  message  = "Automated live acceptance test (lowest priority, silent)."
  priority = %d
  sound    = %q
}
`, userKey, accMessagePriority, accMessageSound)

	tc := resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" {}

data "pushover_limits" "before" {}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.pushover_limits.before", "id", "limits"),
					captureLimits("data.pushover_limits.before", &before, t.Logf, "before"),
					func(_ *terraform.State) error {
						if before.Remaining <= 0 {
							return fmt.Errorf("expected remaining quota > 0 before sending message, got %d", before.Remaining)
						}
						return nil
					},
				),
			},
			{
				Config: `
provider "pushover" {}
` + messageBlock,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("pushover_message.acc_quiet", "request_id"),
					resource.TestCheckResourceAttr("pushover_message.acc_quiet", "priority", strconv.Itoa(accMessagePriority)),
					resource.TestCheckResourceAttr("pushover_message.acc_quiet", "sound", accMessageSound),
				),
			},
			{
				Config: `
provider "pushover" {}
` + messageBlock + `
data "pushover_limits" "after" {}
`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.pushover_limits.after", "id", "limits"),
					captureLimits("data.pushover_limits.after", &after, t.Logf, "after"),
					checkLimitsAfterSend(&before, &after, t.Logf),
				),
			},
		},
	}

	if unitTest {
		resource.UnitTest(t, tc)
	} else {
		resource.Test(t, tc)
	}

	return before, after
}

// TestAccMessage_LowPriorityQuietAndLimits sends a single lowest-priority
// silent notification to the configured recipient and verifies pushover_limits
// before and after so quota consumption is visible and asserted in CI logs.
func TestAccMessage_LowPriorityQuietAndLimits(t *testing.T) {
	userKey := requireAcceptanceUserKey(t)
	runMessageAndLimitsSteps(t, userKey, false)
}

func TestMessageLowPriorityQuietAndLimits_MockHTTP(t *testing.T) {
	var remaining atomic.Int64
	remaining.Store(10000)
	var sends atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/apps/limits.json"):
			_, _ = fmt.Fprintf(w, `{"status":1,"request":"req-limits","limit":10000,"remaining":%d,"reset":1893456000}`, remaining.Load())
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages.json"):
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if got := r.FormValue("priority"); got != "-2" {
				t.Errorf("expected priority -2, got %q", got)
			}
			if got := r.FormValue("sound"); got != "none" {
				t.Errorf("expected sound none, got %q", got)
			}
			sends.Add(1)
			remaining.Add(-1)
			_, _ = w.Write([]byte(`{"status":1,"request":"req-msg-1"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":0,"errors":["not found"]}`))
		}
	}))
	t.Cleanup(srv.Close)

	t.Setenv("PUSHOVER_API_BASE_URL", srv.URL)
	t.Setenv("PUSHOVER_API_TOKEN", "mock-acc-token")

	before, after := runMessageAndLimitsSteps(t, "uMockAcceptanceUser0000000001", true)

	if got := sends.Load(); got != 1 {
		t.Fatalf("expected exactly 1 message send, got %d", got)
	}
	if before.Remaining != 10000 {
		t.Fatalf("expected before.Remaining=10000, got %d", before.Remaining)
	}
	if after.Remaining != 9999 {
		t.Fatalf("expected after.Remaining=9999, got %d", after.Remaining)
	}
}

func TestCheckLimitsAfterSend(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		before  limitsSnapshot
		after   limitsSnapshot
		wantErr bool
	}{
		{
			name:    "normal decrement",
			before:  limitsSnapshot{Limit: 10000, Remaining: 10000, Reset: 1893456000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 9999, Reset: 1893456000},
			wantErr: false,
		},
		{
			name:    "unchanged remaining fails",
			before:  limitsSnapshot{Limit: 10000, Remaining: 9995, Reset: 1893456000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 9995, Reset: 1893456000},
			wantErr: true,
		},
		{
			name:    "increased remaining without reset fails",
			before:  limitsSnapshot{Limit: 10000, Remaining: 9995, Reset: 1893456000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 9996, Reset: 1893456000},
			wantErr: true,
		},
		{
			name:    "monthly quota reset rollover passes when below limit",
			before:  limitsSnapshot{Limit: 10000, Remaining: 5, Reset: 1893456000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 9999, Reset: 1896048000},
			wantErr: false,
		},
		{
			name:    "monthly quota reset rollover fails when not decremented below limit",
			before:  limitsSnapshot{Limit: 10000, Remaining: 5, Reset: 1893456000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 10000, Reset: 1896048000},
			wantErr: true,
		},
		{
			name:    "backwards reset timestamp fails",
			before:  limitsSnapshot{Limit: 10000, Remaining: 10000, Reset: 1896048000},
			after:   limitsSnapshot{Limit: 10000, Remaining: 9999, Reset: 1893456000},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			before := tc.before
			after := tc.after
			err := checkLimitsAfterSend(&before, &after, nil)(nil)
			if tc.wantErr && err == nil {
				t.Fatalf("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
