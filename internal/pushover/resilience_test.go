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

func TestNewDefaultHTTPClientHasTimeout(t *testing.T) {
	c := pushover.NewDefaultHTTPClient()
	if c.Timeout <= 0 {
		t.Fatalf("default HTTP client has no timeout")
	}
	if c.Timeout != pushover.DefaultHTTPTimeout {
		t.Fatalf("Timeout = %s, want %s", c.Timeout, pushover.DefaultHTTPTimeout)
	}
}

// A server that accepts the connection but never answers must not hang the
// client: the per-attempt timeout ends the request.
func TestStalledServerTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})

	hc := srv.Client()
	hc.Timeout = 100 * time.Millisecond
	client := pushover.NewClientWithBase("tok", srv.URL, hc)
	client.SetRetryPolicy(0, 0, 0)

	done := make(chan error, 1)
	go func() {
		_, err := client.GetSounds(context.Background())
		done <- err
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected a timeout error from a stalled server")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request to a stalled server did not return within 5s")
	}
}

func statusServer(t *testing.T, status int, header map[string]string) (*httptest.Server, *int) {
	t.Helper()
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"status":0,"errors":["application has exceeded its message limit"]}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &attempts
}

func TestQuotaExhausted429IsNeverRetried(t *testing.T) {
	srv, attempts := statusServer(t, http.StatusTooManyRequests, map[string]string{
		"X-Limit-App-Reset": "1767225600", // 2026-01-01T00:00:00Z
		"Retry-After":       "1",
	})
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(3, time.Millisecond, 5*time.Millisecond)
	sleeps := recordSleeps(client)

	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{User: "u", Message: "m"})
	if err == nil {
		t.Fatal("expected an error for HTTP 429")
	}
	for _, want := range []string{"HTTP 429", "quota", "2026-01-01T00:00:00Z", "exceeded its message limit"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
	if *attempts != 1 || len(*sleeps) != 0 {
		t.Fatalf("attempts = %d, sleeps = %v; want 1 attempt and no sleep", *attempts, *sleeps)
	}

	// Reads are not retried on 429 either.
	*attempts = 0
	if _, err := client.GetSounds(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("GetSounds: unexpected error %v", err)
	}
	if *attempts != 1 {
		t.Fatalf("GetSounds attempts = %d, want 1", *attempts)
	}
}

func TestEmergencyMessageIsNotRetriedOnServerError(t *testing.T) {
	srv, attempts := statusServer(t, http.StatusInternalServerError, nil)
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(3, time.Millisecond, 5*time.Millisecond)
	sleeps := recordSleeps(client)

	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User: "u", Message: "m", Priority: 2, Retry: 60, Expire: 3600,
	})
	if err == nil {
		t.Fatal("expected an error on 500")
	}
	if *attempts != 1 || len(*sleeps) != 0 {
		t.Fatalf("attempts = %d, sleeps = %v; want 1 attempt and no sleep", *attempts, *sleeps)
	}
}

func TestEmergencyMessageWithAttachmentIsNotRetriedOnServerError(t *testing.T) {
	tmp, err := os.CreateTemp(t.TempDir(), "pushover-emergency-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	_, _ = tmp.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	_ = tmp.Close()

	srv, attempts := statusServer(t, http.StatusBadGateway, nil)
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(3, time.Millisecond, 5*time.Millisecond)
	sleeps := recordSleeps(client)

	_, err = client.SendMessage(context.Background(), &pushover.MessageRequest{
		User: "u", Message: "m", Priority: 2, Retry: 60, Expire: 3600, Attachment: tmp.Name(),
	})
	if err == nil {
		t.Fatal("expected an error on 502")
	}
	if *attempts != 1 || len(*sleeps) != 0 {
		t.Fatalf("attempts = %d, sleeps = %v; want 1 attempt and no sleep", *attempts, *sleeps)
	}
}

// With the default policy, a 5xx retry waits at least Pushover's documented
// 5s minimum, and a shorter Retry-After is raised to that minimum.
func TestDefaultServerErrorBackoffRespectsFiveSecondMinimum(t *testing.T) {
	srv, attempts := retryAfterServer(t, http.StatusServiceUnavailable, 10, "")
	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	sleeps := recordSleeps(client)

	if _, err := client.GetSounds(context.Background()); err == nil {
		t.Fatal("expected an error after retries are exhausted")
	}
	if *attempts != 4 {
		t.Fatalf("attempts = %d, want 4", *attempts)
	}
	want := []time.Duration{5 * time.Second, 8 * time.Second, 8 * time.Second}
	if len(*sleeps) != len(want) {
		t.Fatalf("sleeps = %v, want %v", *sleeps, want)
	}
	for i := range want {
		if (*sleeps)[i] != want[i] {
			t.Fatalf("sleeps = %v, want %v", *sleeps, want)
		}
	}

	srv2, _ := retryAfterServer(t, http.StatusServiceUnavailable, 1, "1")
	client2 := pushover.NewClientWithBase("tok", srv2.URL, srv2.Client())
	sleeps2 := recordSleeps(client2)
	if _, err := client2.GetSounds(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(*sleeps2) != 1 || (*sleeps2)[0] != 5*time.Second {
		t.Fatalf("sleeps = %v, want [5s]", *sleeps2)
	}
}

func TestGroupMutationsEscapeGroupKey(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query %q on %s", r.URL.RawQuery, r.URL.EscapedPath())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"r"}`))
	}))
	t.Cleanup(srv.Close)

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	ctx := context.Background()
	key := "g/x?y#z"
	_, _ = client.RenameGroup(ctx, key, "n")
	_, _ = client.AddGroupUser(ctx, key, "u", "", "")
	_, _ = client.RemoveGroupUser(ctx, key, "u", "")
	_, _ = client.EnableGroupUser(ctx, key, "u", "")
	_, _ = client.DisableGroupUser(ctx, key, "u", "")

	want := []string{"rename", "add_user", "delete_user", "enable_user", "disable_user"}
	if len(paths) != len(want) {
		t.Fatalf("paths = %v, want %d requests", paths, len(want))
	}
	for i, action := range want {
		exp := "/groups/g%2Fx%3Fy%23z/" + action + ".json"
		if paths[i] != exp {
			t.Errorf("path[%d] = %q, want %q", i, paths[i], exp)
		}
	}
}
