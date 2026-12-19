// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package pushover_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
)

// successResponse returns a minimal Pushover success JSON response body.
func successResponse(extra map[string]interface{}) string {
	base := map[string]interface{}{
		"status":  1,
		"request": "test-request-id",
	}
	for k, v := range extra {
		base[k] = v
	}
	b, _ := json.Marshal(base)
	return string(b)
}

// errorResponse returns a Pushover API error JSON response.
func errorResponse(errors ...string) string {
	b, _ := json.Marshal(map[string]interface{}{
		"status": 0,
		"errors": errors,
	})
	return string(b)
}

// ----- SendMessage -----

func TestSendMessage_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "test_token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("user") != "test_user" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if r.FormValue("message") != "hello world" {
			t.Errorf("unexpected message: %s", r.FormValue("message"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("test_token", srv.URL, srv.Client())
	resp, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:    "test_user",
		Message: "hello world",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("expected request id 'test-request-id', got %s", resp.Request)
	}
}

func TestSendMessage_WithAllFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		// Verify all optional fields are forwarded.
		checks := map[string]string{
			"title":     "My Title",
			"url":       "https://example.com",
			"url_title": "Click Here",
			"priority":  "1",
			"sound":     "pushover",
			"device":    "iphone",
			"html":      "1",
		}
		for field, want := range checks {
			if got := r.FormValue(field); got != want {
				t.Errorf("field %q: want %q, got %q", field, want, got)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:     "u",
		Message:  "test",
		Title:    "My Title",
		URL:      "https://example.com",
		URLTitle: "Click Here",
		Priority: 1,
		Sound:    "pushover",
		Device:   "iphone",
		HTML:     1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSendMessage_EmergencyFieldsForwarded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("priority") != "2" {
			t.Errorf("expected priority 2, got %s", r.FormValue("priority"))
		}
		if r.FormValue("retry") != "60" {
			t.Errorf("expected retry 60, got %s", r.FormValue("retry"))
		}
		if r.FormValue("expire") != "3600" {
			t.Errorf("expected expire 3600, got %s", r.FormValue("expire"))
		}
		if r.FormValue("callback") != "https://example.com/cb" {
			t.Errorf("unexpected callback: %s", r.FormValue("callback"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(map[string]interface{}{
			"receipt": "rcpt_abc123",
		})))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:     "u",
		Message:  "emergency",
		Priority: 2,
		Retry:    60,
		Expire:   3600,
		Callback: "https://example.com/cb",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Receipt != "rcpt_abc123" {
		t.Errorf("expected receipt rcpt_abc123, got %s", resp.Receipt)
	}
}

func TestSendMessage_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(errorResponse("application token is invalid", "user identifier is not a valid user, group, or unsubscribed user identifier")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("bad_token", srv.URL, srv.Client())
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:    "bad_user",
		Message: "test",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestSendMessage_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "override_token" {
			t.Errorf("expected override_token, got %s", r.FormValue("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		Token:   "override_token",
		User:    "u",
		Message: "test",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ----- SendMessage with attachments -----

func TestSendMessage_LocalAttachment(t *testing.T) {
	// Minimal valid-looking JPEG header bytes (content is irrelevant for the client).
	imageBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46}
	tmp, err := os.CreateTemp("", "pushover-attach-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(imageBytes); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		ct := r.Header.Get("Content-Type")
		if !strings.HasPrefix(ct, "multipart/form-data") {
			t.Errorf("expected multipart/form-data Content-Type, got %q", ct)
		}
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		if r.FormValue("token") != "test_token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("user") != "test_user" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if r.FormValue("message") != "with image" {
			t.Errorf("unexpected message: %s", r.FormValue("message"))
		}
		file, header, err := r.FormFile("attachment")
		if err != nil {
			t.Fatalf("FormFile attachment: %v", err)
		}
		defer func() { _ = file.Close() }()
		got, err := io.ReadAll(file)
		if err != nil {
			t.Fatalf("ReadAll attachment: %v", err)
		}
		if !bytes.Equal(got, imageBytes) {
			t.Errorf("attachment bytes mismatch: got %v, want %v", got, imageBytes)
		}
		if header.Header.Get("Content-Type") != "image/jpeg" {
			t.Errorf("unexpected attachment Content-Type: %s", header.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("test_token", srv.URL, srv.Client())
	resp, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "test_user",
		Message:    "with image",
		Attachment: tmp.Name(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("expected request id 'test-request-id', got %s", resp.Request)
	}
}

func TestSendMessage_RemoteAttachmentURL(t *testing.T) {
	imageBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A} // PNG signature

	// File server that serves the image.
	fileSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(imageBytes)
	}))
	defer fileSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		file, header, err := r.FormFile("attachment")
		if err != nil {
			t.Fatalf("FormFile attachment: %v", err)
		}
		defer func() { _ = file.Close() }()
		got, err := io.ReadAll(file)
		if err != nil {
			t.Fatalf("ReadAll: %v", err)
		}
		if !bytes.Equal(got, imageBytes) {
			t.Errorf("attachment bytes mismatch")
		}
		if header.Header.Get("Content-Type") != "image/png" {
			t.Errorf("unexpected Content-Type: %s", header.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer apiSrv.Close()

	client := pushover.NewClientWithBase("tok", apiSrv.URL, apiSrv.Client())
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "u",
		Message:    "remote image",
		Attachment: fileSrv.URL + "/graph.png",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSendMessage_AttachmentTypeOverride(t *testing.T) {
	imageBytes := []byte{0x00, 0x01, 0x02, 0x03}
	tmp, err := os.CreateTemp("", "pushover-attach-*.bin")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(imageBytes); err != nil {
		t.Fatalf("Write: %v", err)
	}
	_ = tmp.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Fatalf("ParseMultipartForm: %v", err)
		}
		_, header, err := r.FormFile("attachment")
		if err != nil {
			t.Fatalf("FormFile: %v", err)
		}
		if header.Header.Get("Content-Type") != "image/gif" {
			t.Errorf("expected image/gif, got %s", header.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err = client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:           "u",
		Message:        "typed",
		Attachment:     tmp.Name(),
		AttachmentType: "image/gif",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSendMessage_AttachmentTooLarge(t *testing.T) {
	// Create a file just over the 5 MiB limit without holding all of it in memory first.
	tmp, err := os.CreateTemp("", "pushover-large-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	// Truncate to MaxAttachmentBytes+1.
	if err := tmp.Truncate(int64(pushover.MaxAttachmentBytes) + 1); err != nil {
		t.Fatalf("Truncate: %v", err)
	}
	_ = tmp.Close()

	// API server should never be called.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("API should not be called for oversize attachment")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err = client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "u",
		Message:    "too big",
		Attachment: tmp.Name(),
	})
	if err == nil {
		t.Fatal("expected error for oversize attachment")
	}
	if !strings.Contains(err.Error(), "exceeds Pushover limit") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestSendMessage_AttachmentMissingFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("API should not be called for missing attachment")
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "u",
		Message:    "missing",
		Attachment: filepath.Join(os.TempDir(), "definitely-does-not-exist-pushover-xyz.jpg"),
	})
	if err == nil {
		t.Fatal("expected error for missing attachment file")
	}
}

func TestSendMessage_AttachmentRetrySuccess(t *testing.T) {
	tmp, err := os.CreateTemp("", "pushover-retry-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, _ = tmp.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	_ = tmp.Close()

	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"status":0,"errors":["server error"]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(2, 1, 2)
	client.SetSleepForTest(func(_ context.Context, _ time.Duration) error { return nil })

	resp, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "u",
		Message:    "retry test",
		Attachment: tmp.Name(),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if attempts != 2 {
		t.Errorf("expected 2 attempts, got %d", attempts)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("expected request id 'test-request-id', got %s", resp.Request)
	}
}

func TestSendMessage_AttachmentNonJSONError(t *testing.T) {
	tmp, err := os.CreateTemp("", "pushover-err-*.jpg")
	if err != nil {
		t.Fatalf("CreateTemp: %v", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, _ = tmp.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})
	_ = tmp.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<html><body>403 Forbidden</body></html>`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(0, 0, 0)

	_, err = client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:       "u",
		Message:    "error test",
		Attachment: tmp.Name(),
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "HTTP 403") {
		t.Errorf("expected error to mention HTTP 403, got %v", err)
	}
	if strings.Contains(err.Error(), "invalid character '<'") {
		t.Errorf("error leaked JSON parsing failure instead of HTTP status: %v", err)
	}
}

func TestSendMessage_AttachmentBase64_Success(t *testing.T) {
	var gotBase64, gotType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		gotBase64 = r.FormValue("attachment_base64")
		gotType = r.FormValue("attachment_type")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	rawB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	resp, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:             "u",
		Message:          "base64 image",
		AttachmentBase64: rawB64,
		AttachmentType:   "image/png",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("expected request id test-request-id, got %s", resp.Request)
	}
	if gotBase64 != rawB64 {
		t.Errorf("got base64 %q, want %q", gotBase64, rawB64)
	}
	if gotType != "image/png" {
		t.Errorf("got type %q, want %q", gotType, "image/png")
	}
}

func TestSendMessage_AttachmentConflict(t *testing.T) {
	client := pushover.NewClientWithBase("tok", "http://localhost", nil)
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:             "u",
		Message:          "both",
		Attachment:       "/path/to/file.jpg",
		AttachmentBase64: "dGVzdA==",
	})
	if err == nil {
		t.Fatal("expected error when both Attachment and AttachmentBase64 are set")
	}
	if !strings.Contains(err.Error(), "cannot specify both") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestSendMessage_AttachmentBase64_Invalid(t *testing.T) {
	client := pushover.NewClientWithBase("tok", "http://localhost", nil)
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:             "u",
		Message:          "bad b64",
		AttachmentBase64: "this is not base64!@#$%",
		AttachmentType:   "image/png",
	})
	if err == nil {
		t.Fatal("expected error on invalid base64")
	}
	if !strings.Contains(err.Error(), "invalid base64") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestSendMessage_AttachmentBase64_TooLarge(t *testing.T) {
	// Create base64 of size MaxAttachmentBytes + 10
	oversized := make([]byte, pushover.MaxAttachmentBytes+10)
	b64 := base64.StdEncoding.EncodeToString(oversized)

	client := pushover.NewClientWithBase("tok", "http://localhost", nil)
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:             "u",
		Message:          "oversized",
		AttachmentBase64: b64,
		AttachmentType:   "image/png",
	})
	if err == nil {
		t.Fatal("expected error on oversized base64 attachment")
	}
	if !strings.Contains(err.Error(), "exceeds Pushover limit") {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestSendMessage_AttachmentBase64_MissingType(t *testing.T) {
	client := pushover.NewClientWithBase("tok", "http://localhost", nil)
	_, err := client.SendMessage(context.Background(), &pushover.MessageRequest{
		User:             "u",
		Message:          "missing type",
		AttachmentBase64: "dGVzdA==",
	})
	if err == nil {
		t.Fatal("expected error when AttachmentType is missing")
	}
	if !strings.Contains(err.Error(), "attachment_type is required") {
		t.Errorf("unexpected error message: %v", err)
	}
}

// ----- GetSounds -----

func TestGetSounds_TokenOverride(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Query().Get("token"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","sounds":{"pushover":"Pushover (default)"}}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default tok", srv.URL, srv.Client())
	for _, tok := range [][]string{nil, {""}, {"other&app"}} {
		if _, err := client.GetSounds(context.Background(), tok...); err != nil {
			t.Fatalf("GetSounds(%v): %v", tok, err)
		}
	}
	want := []string{"default tok", "default tok", "other&app"}
	if len(got) != len(want) {
		t.Fatalf("tokens = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens = %q, want %q", got, want)
		}
	}
}

func TestGetSounds_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","sounds":{"pushover":"Pushover (default)","bike":"Bike","bugle":"Bugle"}}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	sounds, err := client.GetSounds(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sounds) != 3 {
		t.Errorf("expected 3 sounds, got %d", len(sounds))
	}

	// Verify all keys are present and sorted alphabetically.
	soundMap := make(map[string]string)
	for _, s := range sounds {
		soundMap[s.Key] = s.Name
	}
	if soundMap["pushover"] != "Pushover (default)" {
		t.Errorf("unexpected sound name for 'pushover': %s", soundMap["pushover"])
	}
	if soundMap["bike"] != "Bike" {
		t.Errorf("unexpected sound name for 'bike': %s", soundMap["bike"])
	}

	expectedKeys := []string{"bike", "bugle", "pushover"}
	for i, expected := range expectedKeys {
		if sounds[i].Key != expected {
			t.Errorf("expected sounds[%d].Key = %q, got %q", i, expected, sounds[i].Key)
		}
	}
}

func TestGetSounds_DeterministicOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{
			"status": 1,
			"request": "r1",
			"sounds": {
				"pushover": "Pushover (default)",
				"bike": "Bike",
				"bugle": "Bugle",
				"cashregister": "Cash Register",
				"classical": "Classical",
				"cosmic": "Cosmic",
				"falling": "Falling",
				"gamelan": "Gamelan",
				"incoming": "Incoming",
				"intermission": "Intermission",
				"magic": "Magic",
				"mechanical": "Mechanical",
				"pianobar": "Piano Bar",
				"siren": "Siren",
				"spacealarm": "Space Alarm",
				"tugboat": "Tug Boat",
				"alien": "Alien Alarm",
				"climb": "Climb",
				"persistent": "Persistent",
				"echo": "Pushover Echo",
				"updown": "Up Down",
				"none": "None"
			}
		}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())

	var firstKeys []string
	for iter := 0; iter < 20; iter++ {
		sounds, err := client.GetSounds(context.Background())
		if err != nil {
			t.Fatalf("iteration %d: unexpected error: %v", iter, err)
		}

		currentKeys := make([]string, len(sounds))
		for i, s := range sounds {
			currentKeys[i] = s.Key
			if i > 0 && currentKeys[i] < currentKeys[i-1] {
				t.Fatalf("iteration %d: sounds not sorted at index %d: %s < %s", iter, i, currentKeys[i], currentKeys[i-1])
			}
		}

		if firstKeys == nil {
			firstKeys = currentKeys
		} else {
			for i := range currentKeys {
				if currentKeys[i] != firstKeys[i] {
					t.Fatalf("iteration %d: key order mismatch at index %d: %q != %q", iter, i, currentKeys[i], firstKeys[i])
				}
			}
		}
	}
}

func TestGetSounds_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(errorResponse("application token is invalid")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("bad", srv.URL, srv.Client())
	_, err := client.GetSounds(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ----- GetLimits -----

func TestGetLimits_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/apps/limits.json" {
			t.Errorf("expected path /apps/limits.json, got %s", r.URL.Path)
		}
		if r.URL.Query().Get("token") != "default_tok" {
			t.Errorf("expected token default_tok, got %s", r.URL.Query().Get("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"req1","limit":10000,"remaining":7496,"reset":1393653600}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default_tok", srv.URL, srv.Client())
	limits, err := client.GetLimits(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if limits.Limit != 10000 {
		t.Errorf("expected limit 10000, got %d", limits.Limit)
	}
	if limits.Remaining != 7496 {
		t.Errorf("expected remaining 7496, got %d", limits.Remaining)
	}
	if limits.Reset != 1393653600 {
		t.Errorf("expected reset 1393653600, got %d", limits.Reset)
	}
}

func TestGetLimits_WithTokenOverride(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("token")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"req1","limit":5000,"remaining":4000,"reset":1393653600}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default_tok", srv.URL, srv.Client())
	limits, err := client.GetLimits(context.Background(), "override_tok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotToken != "override_tok" {
		t.Errorf("expected token 'override_tok', got %q", gotToken)
	}
	if limits.Limit != 5000 {
		t.Errorf("expected limit 5000, got %d", limits.Limit)
	}
}

func TestGetLimits_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(errorResponse("token is invalid")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("bad", srv.URL, srv.Client())
	_, err := client.GetLimits(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ----- ValidateUser -----

func TestValidateUser_RegularUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("user") != "valid_user_key" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","group":0,"devices":["iphone","android"],"licenses":["iOS","Android"]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.ValidateUser(context.Background(), &pushover.ValidateRequest{
		User: "valid_user_key",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.IsGroupKey() {
		t.Error("expected non-group key")
	}
	if len(resp.Devices) != 2 {
		t.Errorf("expected 2 devices, got %d", len(resp.Devices))
	}
	if resp.Devices[0] != "iphone" && resp.Devices[1] != "iphone" {
		t.Error("expected 'iphone' in devices")
	}
}

func TestValidateUser_GroupKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","group":1,"devices":[],"licenses":[]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.ValidateUser(context.Background(), &pushover.ValidateRequest{
		User: "group_key",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !resp.IsGroupKey() {
		t.Error("expected group key")
	}
}

func TestValidateUser_InvalidKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(errorResponse("user key is invalid")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.ValidateUser(context.Background(), &pushover.ValidateRequest{
		User: "invalid",
	})
	if err == nil {
		t.Fatal("expected error for invalid user key")
	}
}

func TestValidateUser_WithDeviceFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("device") != "iphone" {
			t.Errorf("expected device 'iphone', got %s", r.FormValue("device"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","group":0,"devices":["iphone"],"licenses":["iOS"]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.ValidateUser(context.Background(), &pushover.ValidateRequest{
		User:   "valid_user",
		Device: "iphone",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Devices) != 1 || resp.Devices[0] != "iphone" {
		t.Errorf("unexpected devices: %v", resp.Devices)
	}
}

// ----- GetReceipt -----

func TestGetReceipt_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","acknowledged":1,"acknowledged_at":1700000000,"acknowledged_by":"uABC","acknowledged_by_device":"iphone","last_delivered_at":1700000010,"expired":0,"expires_at":1700003600,"called_back":0,"called_back_at":0}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.GetReceipt(context.Background(), "receipt123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Acknowledged != 1 {
		t.Errorf("expected acknowledged=1, got %d", resp.Acknowledged)
	}
	if resp.AcknowledgedBy != "uABC" {
		t.Errorf("unexpected acknowledged_by: %s", resp.AcknowledgedBy)
	}
}

func TestGetReceipt_Expired(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","acknowledged":0,"acknowledged_at":0,"acknowledged_by":"","acknowledged_by_device":"","last_delivered_at":1700000010,"expired":1,"expires_at":1700003600,"called_back":0,"called_back_at":0}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.GetReceipt(context.Background(), "receipt456")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Expired != 1 {
		t.Errorf("expected expired=1, got %d", resp.Expired)
	}
}

// ----- CancelReceipt -----

func TestCancelReceipt_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.CancelReceipt(context.Background(), "receipt789")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != 1 {
		t.Errorf("expected status 1, got %d", resp.Status)
	}
}

func TestGetReceipt_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "custom_token" {
			t.Errorf("expected token custom_token, got %s", r.URL.Query().Get("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","acknowledged":0}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default_token", srv.URL, srv.Client())
	resp, err := client.GetReceiptWithToken(context.Background(), "rcpt123", "custom_token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != 1 {
		t.Errorf("expected status 1, got %d", resp.Status)
	}
}

func TestCancelReceipt_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "custom_token" {
			t.Errorf("expected token custom_token, got %s", r.FormValue("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default_token", srv.URL, srv.Client())
	resp, err := client.CancelReceiptWithToken(context.Background(), "rcpt123", "custom_token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != 1 {
		t.Errorf("expected status 1, got %d", resp.Status)
	}
}

// ----- Group -----

func TestGetGroup_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","name":"My Group","users":[{"user":"u1","device":"iphone","memo":"lead","disabled":false},{"user":"u2","device":"","memo":"","disabled":true}]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	resp, err := client.GetGroup(context.Background(), "group_key_abc")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Name != "My Group" {
		t.Errorf("expected 'My Group', got %s", resp.Name)
	}
	if len(resp.Users) != 2 {
		t.Fatalf("expected 2 users, got %d", len(resp.Users))
	}
	if resp.Users[0].User != "u1" {
		t.Errorf("expected u1, got %s", resp.Users[0].User)
	}
	if !resp.Users[1].Disabled {
		t.Error("expected u2 to be disabled")
	}
}

func TestGetGroup_WithTokenOverride(t *testing.T) {
	var gotToken string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("token")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":1,"request":"r1","name":"Custom App Group","users":[]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default_tok", srv.URL, srv.Client())
	resp, err := client.GetGroup(context.Background(), "group_123", "override_tok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotToken != "override_tok" {
		t.Errorf("expected query token 'override_tok', got %q", gotToken)
	}
	if resp.Name != "Custom App Group" {
		t.Errorf("expected 'Custom App Group', got %s", resp.Name)
	}
}

func TestAddGroupUser_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("user") != "new_user" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if r.FormValue("memo") != "test memo" {
			t.Errorf("unexpected memo: %s", r.FormValue("memo"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.AddGroupUser(context.Background(), "gkey", "new_user", "", "test memo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRemoveGroupUser_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.RemoveGroupUser(context.Background(), "gkey", "user1", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnableDisableGroupUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())

	if _, err := client.DisableGroupUser(context.Background(), "gkey", "u1", ""); err != nil {
		t.Fatalf("DisableGroupUser: %v", err)
	}
	if _, err := client.EnableGroupUser(context.Background(), "gkey", "u1", ""); err != nil {
		t.Fatalf("EnableGroupUser: %v", err)
	}
}

func TestRenameGroup_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("name") != "New Name" {
			t.Errorf("expected name 'New Name', got %s", r.FormValue("name"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.RenameGroup(context.Background(), "gkey", "New Name")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// ----- UpdateGlance -----

func TestUpdateGlance_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/glances.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "test_token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("user") != "test_user" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if r.FormValue("text") != "Garage door open" {
			t.Errorf("unexpected text: %s", r.FormValue("text"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("test_token", srv.URL, srv.Client())
	resp, err := client.UpdateGlance(context.Background(), &pushover.GlanceRequest{
		User: "test_user",
		DataFields: map[string]string{
			"text": "Garage door open",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("expected request id 'test-request-id', got %s", resp.Request)
	}
}

func TestUpdateGlance_AllFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		checks := map[string]string{
			"device":  "iphone",
			"title":   "Widgets Sold",
			"text":    "42 today",
			"subtext": "Goal: 100",
			"count":   "42",
			"percent": "42",
		}
		for field, want := range checks {
			if got := r.FormValue(field); got != want {
				t.Errorf("field %q: want %q, got %q", field, want, got)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.UpdateGlance(context.Background(), &pushover.GlanceRequest{
		User:   "u",
		Device: "iphone",
		DataFields: map[string]string{
			"title":   "Widgets Sold",
			"text":    "42 today",
			"subtext": "Goal: 100",
			"count":   "42",
			"percent": "42",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateGlance_ClearFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		// Empty string values must be present so the API clears the field.
		if _, ok := r.Form["text"]; !ok {
			t.Error("expected text field to be present for clear")
		}
		if r.FormValue("text") != "" {
			t.Errorf("expected empty text, got %q", r.FormValue("text"))
		}
		if r.FormValue("count") != "" {
			t.Errorf("expected empty count, got %q", r.FormValue("count"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	_, err := client.UpdateGlance(context.Background(), &pushover.GlanceRequest{
		User: "u",
		DataFields: map[string]string{
			"text":  "",
			"count": "",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateGlance_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "override_token" {
			t.Errorf("expected override_token, got %s", r.FormValue("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())
	_, err := client.UpdateGlance(context.Background(), &pushover.GlanceRequest{
		Token: "override_token",
		User:  "u",
		DataFields: map[string]string{
			"text": "hi",
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateGlance_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(errorResponse("application token is invalid")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("bad", srv.URL, srv.Client())
	_, err := client.UpdateGlance(context.Background(), &pushover.GlanceRequest{
		User: "u",
		DataFields: map[string]string{
			"text": "hi",
		},
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// ----- Subscription subscribers -----

func TestMigrateSubscriptionUser_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/subscriptions/migrate.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != "app-token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("subscription") != "alerts-a1b2c3" {
			t.Errorf("unexpected subscription: %s", r.FormValue("subscription"))
		}
		if r.FormValue("user") != "uQiRzpo4DXghDmr9QzzfQu27cmVRsG" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if r.FormValue("device_name") != "iphone" {
			t.Errorf("unexpected device_name: %s", r.FormValue("device_name"))
		}
		if r.FormValue("sound") != "pushover" {
			t.Errorf("unexpected sound: %s", r.FormValue("sound"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(map[string]interface{}{
			"subscribed_user_key": "sPfjsD2fGzEd9TR52DU31Hv4A61Vvk",
		})))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.MigrateSubscriptionUser(context.Background(), &pushover.SubscriptionMigrateRequest{
		Subscription: "alerts-a1b2c3",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
		DeviceName:   "iphone",
		Sound:        "pushover",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Status != 1 {
		t.Errorf("expected status 1, got %d", resp.Status)
	}
	if resp.SubscribedUserKey != "sPfjsD2fGzEd9TR52DU31Hv4A61Vvk" {
		t.Errorf("unexpected subscribed_user_key: %s", resp.SubscribedUserKey)
	}
	if resp.Request != "test-request-id" {
		t.Errorf("unexpected request id: %s", resp.Request)
	}
}

func TestMigrateSubscriptionUser_OmitsOptionalFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if _, ok := r.PostForm["device_name"]; ok {
			t.Errorf("device_name should be omitted, got %q", r.FormValue("device_name"))
		}
		if _, ok := r.PostForm["sound"]; ok {
			t.Errorf("sound should be omitted, got %q", r.FormValue("sound"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(map[string]interface{}{
			"subscribed_user_key": "sPfjsD2fGzEd9TR52DU31Hv4A61Vvk",
		})))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	if _, err := client.MigrateSubscriptionUser(context.Background(), &pushover.SubscriptionMigrateRequest{
		Subscription: "alerts-a1b2c3",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMigrateSubscriptionUser_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != "override-token" {
			t.Errorf("expected override token, got %q", r.FormValue("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(map[string]interface{}{
			"subscribed_user_key": "sKeyOverride000000000000000000",
		})))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default-token", srv.URL, srv.Client())
	resp, err := client.MigrateSubscriptionUser(context.Background(), &pushover.SubscriptionMigrateRequest{
		Token:        "override-token",
		Subscription: "alerts-a1b2c3",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.SubscribedUserKey != "sKeyOverride000000000000000000" {
		t.Errorf("unexpected subscribed_user_key: %s", resp.SubscribedUserKey)
	}
}

func TestMigrateSubscriptionUser_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(errorResponse("subscription not found")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	_, err := client.MigrateSubscriptionUser(context.Background(), &pushover.SubscriptionMigrateRequest{
		Subscription: "missing",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "subscription not found") {
		t.Errorf("expected subscription error, got %v", err)
	}
}

func TestMigrateSubscriptionUser_MissingSubscribedUserKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	_, err := client.MigrateSubscriptionUser(context.Background(), &pushover.SubscriptionMigrateRequest{
		Subscription: "alerts-a1b2c3",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	})
	if err == nil {
		t.Fatal("expected error when subscribed_user_key is missing")
	}
	if !strings.Contains(err.Error(), "subscribed_user_key") {
		t.Errorf("expected missing key error, got %v", err)
	}
}

func TestMigrateSubscriptionUser_RequiresSubscriptionAndUser(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := client.MigrateSubscriptionUser(ctx, nil); err == nil {
		t.Fatal("expected error for nil request")
	}
	if _, err := client.MigrateSubscriptionUser(ctx, &pushover.SubscriptionMigrateRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	}); err == nil {
		t.Fatal("expected error for empty subscription")
	}
	if _, err := client.MigrateSubscriptionUser(ctx, &pushover.SubscriptionMigrateRequest{
		Subscription: "   ",
		User:         "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	}); err == nil {
		t.Fatal("expected error for blank subscription")
	}
	if _, err := client.MigrateSubscriptionUser(ctx, &pushover.SubscriptionMigrateRequest{
		Subscription: "alerts-a1b2c3",
	}); err == nil {
		t.Fatal("expected error for empty user")
	}
	if called {
		t.Fatal("validation failures must not call the API")
	}
}

// ----- Teams -----

func TestGetTeam_Success(t *testing.T) {
	const teamToken = "team-token-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/teams.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("token") != teamToken {
			t.Errorf("team token was not sent as the query token")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status":1,
			"request":"req-team",
			"name":"my team",
			"users":[{
				"id":"user-id-1",
				"name":"Ada Lovelace",
				"email":"ada@example.com",
				"administrator":true,
				"devices":[{"name":"iphone","os":"iOS","os_version":"26","enabled":true,"administratively_disabled":false}]
			}]
		}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.GetTeam(context.Background(), teamToken)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Name != "my team" || resp.Request != "req-team" {
		t.Fatalf("name=%q request=%q", resp.Name, resp.Request)
	}
	if len(resp.Users) != 1 || resp.Users[0].ID != "user-id-1" || !resp.Users[0].Administrator {
		t.Fatalf("users: %#v", resp.Users)
	}
	if resp.Users[0].Email != "ada@example.com" {
		t.Fatalf("email: %s", resp.Users[0].Email)
	}
}

func TestGetTeam_RequiresToken(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	if _, err := client.GetTeam(context.Background(), "  "); err == nil {
		t.Fatal("expected error for blank team token")
	}
	if called {
		t.Fatal("validation failure must not call the API")
	}
}

func TestGetTeam_RedactsTokenFromTransportError(t *testing.T) {
	const teamToken = "team-token-value"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := srv.URL
	srv.Close()

	client := pushover.NewClientWithBase("app-token", base, srv.Client())
	_, err := client.GetTeam(context.Background(), teamToken)
	if err == nil {
		t.Fatal("expected transport error")
	}
	if strings.Contains(err.Error(), teamToken) {
		t.Fatal("transport error includes the team token")
	}
}

func TestAddTeamUser_Success(t *testing.T) {
	const teamToken = "team-token-value"
	const password = "not-a-real-password"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/teams/add_user.json" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != teamToken || r.FormValue("email") != "ada@example.com" {
			t.Errorf("identity fields mismatch")
		}
		if r.FormValue("name") != "Ada Lovelace" || r.FormValue("password") != password {
			t.Errorf("name or password mismatch")
		}
		if r.FormValue("instant") != "true" || r.FormValue("admin") != "true" || r.FormValue("group") != "Ops" {
			t.Errorf("flag or group mismatch")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.AddTeamUser(context.Background(), &pushover.AddTeamUserRequest{
		Token:    teamToken,
		Email:    "ada@example.com",
		Name:     "Ada Lovelace",
		Password: password,
		Instant:  true,
		Admin:    true,
		Group:    "Ops",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Request != "test-request-id" {
		t.Fatalf("request: %s", resp.Request)
	}
}

func TestAddTeamUser_OmitsOptionalFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		for _, key := range []string{"name", "password", "instant", "admin", "group"} {
			if _, ok := r.Form[key]; ok {
				t.Errorf("optional field %s was sent", key)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	if _, err := client.AddTeamUser(context.Background(), &pushover.AddTeamUserRequest{
		Token: "team-token-value",
		Email: "ada@example.com",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAddTeamUser_RequiresTokenAndEmail(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	ctx := context.Background()
	if _, err := client.AddTeamUser(ctx, nil); err == nil {
		t.Fatal("expected error for nil request")
	}
	if _, err := client.AddTeamUser(ctx, &pushover.AddTeamUserRequest{Email: "ada@example.com"}); err == nil {
		t.Fatal("expected error for missing token")
	}
	if _, err := client.AddTeamUser(ctx, &pushover.AddTeamUserRequest{Token: "team-token-value"}); err == nil {
		t.Fatal("expected error for missing email")
	}
	if called {
		t.Fatal("validation failures must not call the API")
	}
}

func TestRemoveTeamUser_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/teams/remove_user.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != "team-token-value" || r.FormValue("email") != "ada@example.com" {
			t.Errorf("identity fields mismatch")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(successResponse(nil)))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	if _, err := client.RemoveTeamUser(context.Background(), "team-token-value", "ada@example.com"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRevokeTeamInvitation_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/teams/revoke_invitation.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(errorResponse("team token is invalid")))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	_, err := client.RevokeTeamInvitation(context.Background(), "team-token-value", "ada@example.com")
	if err == nil {
		t.Fatal("expected API error")
	}
	if !strings.Contains(err.Error(), "team token is invalid") {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(err.Error(), "team-token-value") {
		t.Fatal("error includes the team token")
	}
}

// ----- Licensing -----

func TestGetLicenses_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.URL.Path != "/licenses.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.URL.Query().Get("token") != "app-token" {
			t.Errorf("unexpected token: %s", r.URL.Query().Get("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"credits":5,"request":"142f8378-fd19-4cb7-9ea2-b18b15a07431"}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.GetLicenses(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Credits != 5 {
		t.Errorf("expected 5 credits, got %d", resp.Credits)
	}
	if resp.Request != "142f8378-fd19-4cb7-9ea2-b18b15a07431" {
		t.Errorf("unexpected request id: %s", resp.Request)
	}
}

func TestGetLicenses_TokenOverride(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("token") != "override-token" {
			t.Errorf("expected override-token, got %s", r.URL.Query().Get("token"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"credits":12,"request":"req-lic-override"}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("default-token", srv.URL, srv.Client())
	resp, err := client.GetLicenses(context.Background(), "override-token")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Credits != 12 {
		t.Errorf("expected 12 credits, got %d", resp.Credits)
	}
}

func TestGetLicenses_RequiresToken(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("", srv.URL, srv.Client())
	if _, err := client.GetLicenses(context.Background()); err == nil {
		t.Fatal("expected error for empty token")
	}
	if called {
		t.Fatal("validation failure must not call the API")
	}
}

func TestAssignLicense_SuccessByUser(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.URL.Path != "/licenses/assign.json" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != "app-token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("user") != "uQiRzpo4DXghDmr9QzzfQu27cmVRsG" {
			t.Errorf("unexpected user: %s", r.FormValue("user"))
		}
		if _, ok := r.PostForm["email"]; ok {
			t.Errorf("email should be omitted, got %q", r.FormValue("email"))
		}
		if r.FormValue("os") != "iOS" {
			t.Errorf("unexpected os: %s", r.FormValue("os"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"credits":4,"request":"4f2a071d-fc2c-4d94-9cf2-68c069a599b4"}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.AssignLicense(context.Background(), &pushover.LicenseAssignRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
		OS:   "iOS",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Credits != 4 {
		t.Errorf("expected 4 credits, got %d", resp.Credits)
	}
	if resp.Request != "4f2a071d-fc2c-4d94-9cf2-68c069a599b4" {
		t.Errorf("unexpected request id: %s", resp.Request)
	}
}

func TestAssignLicense_SuccessByEmailWithoutOS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			return
		}
		if r.FormValue("token") != "override-token" {
			t.Errorf("unexpected token: %s", r.FormValue("token"))
		}
		if r.FormValue("email") != "ada@example.com" {
			t.Errorf("unexpected email: %s", r.FormValue("email"))
		}
		if _, ok := r.PostForm["user"]; ok {
			t.Errorf("user should be omitted")
		}
		if _, ok := r.PostForm["os"]; ok {
			t.Errorf("os should be omitted")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"credits":0,"request":"req-assign-email"}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	resp, err := client.AssignLicense(context.Background(), &pushover.LicenseAssignRequest{
		Token: "override-token",
		Email: "ada@example.com",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Credits != 0 {
		t.Errorf("expected 0 credits, got %d", resp.Credits)
	}
}

func TestAssignLicense_OutOfCreditsObjectError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":0,"request":"55f7df29-e2f3-4333-aeef-336334fafcee","errors":{"token":["is out of available license credits"]}}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	_, err := client.AssignLicense(context.Background(), &pushover.LicenseAssignRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	})
	if err == nil {
		t.Fatal("expected error when out of credits")
	}
	if !strings.Contains(err.Error(), "is out of available license credits") {
		t.Errorf("expected out of credits message, got %v", err)
	}
}

func TestAssignLicense_NeverRetriesOnServerError(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"status":0,"errors":["internal error"]}`))
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	client.SetRetryPolicy(3, time.Millisecond, 5*time.Millisecond)
	_, err := client.AssignLicense(context.Background(), &pushover.LicenseAssignRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	})
	if err == nil {
		t.Fatal("expected error on 500")
	}
	if attempts != 1 {
		t.Fatalf("expected AssignLicense to never retry, got %d attempts", attempts)
	}
}

func TestAssignLicense_ValidationErrorsDoNotCallAPI(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()

	client := pushover.NewClientWithBase("app-token", srv.URL, srv.Client())
	ctx := context.Background()

	if _, err := client.AssignLicense(ctx, nil); err == nil {
		t.Fatal("expected error for nil request")
	}
	if _, err := client.AssignLicense(ctx, &pushover.LicenseAssignRequest{}); err == nil {
		t.Fatal("expected error when neither user nor email is set")
	}
	if _, err := client.AssignLicense(ctx, &pushover.LicenseAssignRequest{
		User:  "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
		Email: "ada@example.com",
	}); err == nil {
		t.Fatal("expected error when both user and email are set")
	}
	if _, err := client.AssignLicense(ctx, &pushover.LicenseAssignRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
		OS:   "Windows",
	}); err == nil {
		t.Fatal("expected error for invalid os")
	}
	noTokenClient := pushover.NewClientWithBase("", srv.URL, srv.Client())
	if _, err := noTokenClient.AssignLicense(ctx, &pushover.LicenseAssignRequest{
		User: "uQiRzpo4DXghDmr9QzzfQu27cmVRsG",
	}); err == nil {
		t.Fatal("expected error for missing token")
	}
	if called {
		t.Fatal("validation failures must not call the API")
	}
}
