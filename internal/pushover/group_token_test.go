// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package pushover_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
)

type groupCall struct {
	path  string
	token string
}

func groupRecorder(t *testing.T) (*httptest.Server, func() []groupCall) {
	t.Helper()
	var mu sync.Mutex
	var calls []groupCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		mu.Lock()
		calls = append(calls, groupCall{path: r.URL.EscapedPath(), token: r.FormValue("token")})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"req"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []groupCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]groupCall(nil), calls...)
	}
}

func groupWrites(ctx context.Context, c *pushover.Client, key string, token ...string) []error {
	var errs []error
	_, err := c.RenameGroup(ctx, key, "Ops", token...)
	errs = append(errs, err)
	_, err = c.AddGroupUser(ctx, key, "uKey", "", "memo", token...)
	errs = append(errs, err)
	_, err = c.DisableGroupUser(ctx, key, "uKey", "", token...)
	errs = append(errs, err)
	_, err = c.EnableGroupUser(ctx, key, "uKey", "", token...)
	errs = append(errs, err)
	_, err = c.RemoveGroupUser(ctx, key, "uKey", "", token...)
	errs = append(errs, err)
	return errs
}

func TestGroupWrites_TokenOverrideAndFallback(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		token []string
		want  string
	}{
		{"fallback", nil, "provider_token"},
		{"empty override falls back", []string{""}, "provider_token"},
		{"override", []string{"group_owner_token"}, "group_owner_token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv, calls := groupRecorder(t)
			c := pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())
			for i, err := range groupWrites(context.Background(), c, "gKey", tc.token...) {
				if err != nil {
					t.Fatalf("call %d: %v", i, err)
				}
			}
			got := calls()
			wantPaths := []string{
				"/groups/gKey/rename.json",
				"/groups/gKey/add_user.json",
				"/groups/gKey/disable_user.json",
				"/groups/gKey/enable_user.json",
				"/groups/gKey/delete_user.json",
			}
			if len(got) != len(wantPaths) {
				t.Fatalf("calls = %+v", got)
			}
			for i, c := range got {
				if c.path != wantPaths[i] || c.token != tc.want {
					t.Errorf("call %d = %+v, want path %s token %s", i, c, wantPaths[i], tc.want)
				}
			}
		})
	}
}

// A group key with path metacharacters must stay inside the group's own
// endpoint instead of steering the request to another API path.
func TestGroupWrites_EscapeGroupKey(t *testing.T) {
	t.Parallel()
	srv, calls := groupRecorder(t)
	c := pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())
	for i, err := range groupWrites(context.Background(), c, "../../messages?x=#") {
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	for i, call := range calls() {
		want := "/groups/..%2F..%2Fmessages%3Fx=%23/"
		if len(call.path) < len(want) || call.path[:len(want)] != want {
			t.Errorf("call %d path = %q, want prefix %q", i, call.path, want)
		}
	}
}
