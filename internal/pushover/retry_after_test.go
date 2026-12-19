package pushover_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
)

// retryAfterServer answers the first `limited` requests with status and the
// given Retry-After header, then succeeds.
func retryAfterServer(t *testing.T, status, limited int, retryAfter string) (*httptest.Server, *int) {
	t.Helper()
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts <= limited {
			w.Header().Set("Retry-After", retryAfter)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"status":0,"errors":["slow down"]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	t.Cleanup(srv.Close)
	return srv, &attempts
}

func recordSleeps(client *pushover.Client) *[]time.Duration {
	var sleeps []time.Duration
	client.SetSleepForTest(func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	})
	return &sleeps
}

func TestRetryAfterWithinCapIsHonored(t *testing.T) {
	srv, attempts := retryAfterServer(t, http.StatusServiceUnavailable, 1, "3")
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(3, 10*time.Millisecond, 8*time.Second)
	sleeps := recordSleeps(client)

	if _, err := client.SendMessage(context.Background(), &pushover.MessageRequest{User: "u", Message: "m"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if *attempts != 2 {
		t.Fatalf("attempts = %d, want 2", *attempts)
	}
	if len(*sleeps) != 1 || (*sleeps)[0] != 3*time.Second {
		t.Fatalf("sleeps = %v, want [3s]", *sleeps)
	}
}

func TestRetryAfterSecondsAboveCapFailsWithoutSleeping(t *testing.T) {
	srv, attempts := retryAfterServer(t, http.StatusServiceUnavailable, 10, "3600")
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(3, 10*time.Millisecond, 8*time.Second)
	sleeps := recordSleeps(client)

	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{User: "u", Message: "m"})
	if err == nil {
		t.Fatal("expected an error for a Retry-After above the cap")
	}
	for _, want := range []string{"HTTP 503", "1h0m0s", "8s retry limit"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	if *attempts != 1 {
		t.Fatalf("attempts = %d, want 1", *attempts)
	}
	if len(*sleeps) != 0 {
		t.Fatalf("slept %v, want no sleep", *sleeps)
	}
}

func TestRetryAfterHTTPDateAboveCapFailsOnServerError(t *testing.T) {
	when := time.Now().Add(2 * time.Hour).UTC().Format(http.TimeFormat)
	srv, attempts := retryAfterServer(t, http.StatusServiceUnavailable, 10, when)
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	sleeps := recordSleeps(client) // default policy: 3 retries, 8s cap

	_, err := client.GetSounds(context.Background())
	if err == nil {
		t.Fatal("expected an error for an HTTP-date Retry-After above the cap")
	}
	if !strings.Contains(err.Error(), "HTTP 503") || !strings.Contains(err.Error(), "retry limit") {
		t.Errorf("unexpected error: %v", err)
	}
	if *attempts != 1 || len(*sleeps) != 0 {
		t.Fatalf("attempts = %d, sleeps = %v; want 1 attempt and no sleep", *attempts, *sleeps)
	}
}

func TestRetryAfterAboveCapFailsForAttachmentUpload(t *testing.T) {
	tmp, err := os.CreateTemp(t.TempDir(), "pushover-retry-after-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	_, _ = tmp.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	_ = tmp.Close()

	srv, attempts := retryAfterServer(t, http.StatusServiceUnavailable, 10, "600")
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	sleeps := recordSleeps(client)

	_, err = client.SendMessage(context.Background(), &pushover.MessageRequest{User: "u", Message: "m", Attachment: tmp.Name()})
	if err == nil || !strings.Contains(err.Error(), "10m0s") {
		t.Fatalf("expected a Retry-After error naming 10m0s, got %v", err)
	}
	if *attempts != 1 || len(*sleeps) != 0 {
		t.Fatalf("attempts = %d, sleeps = %v; want 1 attempt and no sleep", *attempts, *sleeps)
	}
}

func TestRetriesStillExhaustWithoutRetryAfter(t *testing.T) {
	srv, attempts := retryAfterServer(t, http.StatusBadGateway, 10, "")
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(2, time.Second, 8*time.Second)
	sleeps := recordSleeps(client)

	_, err := client.GetSounds(context.Background())
	if err == nil || !strings.Contains(err.Error(), "HTTP 502 after 3 attempts") {
		t.Fatalf("unexpected error: %v", err)
	}
	if *attempts != 3 {
		t.Fatalf("attempts = %d, want 3", *attempts)
	}
	if len(*sleeps) != 2 || (*sleeps)[0] != time.Second || (*sleeps)[1] != 2*time.Second {
		t.Fatalf("sleeps = %v, want [1s 2s]", *sleeps)
	}
}
