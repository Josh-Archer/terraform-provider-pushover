// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestParseGroupUserImportID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		id         string
		wantGroup  string
		wantUser   string
		wantDevice string
		wantErr    bool
	}{
		{
			name:      "group and user only",
			id:        "gKey/uKey",
			wantGroup: "gKey",
			wantUser:  "uKey",
		},
		{
			name:       "with device",
			id:         "gKey/uKey/iphone",
			wantGroup:  "gKey",
			wantUser:   "uKey",
			wantDevice: "iphone",
		},
		{
			name:    "empty",
			id:      "",
			wantErr: true,
		},
		{
			name:    "too few parts",
			id:      "onlygroup",
			wantErr: true,
		},
		{
			name:    "too many parts",
			id:      "a/b/c/d",
			wantErr: true,
		},
		{
			name:    "empty user",
			id:      "gKey/",
			wantErr: true,
		},
		{
			name:    "empty device segment",
			id:      "gKey/uKey/",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			g, u, d, err := parseGroupUserImportID(tt.id)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for id %q", tt.id)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if g != tt.wantGroup || u != tt.wantUser || d != tt.wantDevice {
				t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)",
					g, u, d, tt.wantGroup, tt.wantUser, tt.wantDevice)
			}
		})
	}
}

func TestGroupUserResourceID(t *testing.T) {
	t.Parallel()
	if got := groupUserResourceID("g", "u", ""); got != "g/u" {
		t.Errorf("without device: got %q", got)
	}
	if got := groupUserResourceID("g", "u", "iphone"); got != "g/u/iphone" {
		t.Errorf("with device: got %q", got)
	}
}

func TestFindGroupMember_NotFound(t *testing.T) {
	t.Parallel()

	members := []pushover.GroupMember{
		{User: "u1", Device: "", Disabled: false, Memo: "a"},
		{User: "u2", Device: "iphone", Disabled: true, Memo: "b"},
	}

	// Missing user entirely.
	if _, found := findGroupMember(members, "missing", ""); found {
		t.Fatal("expected missing user not found")
	}

	// Same user, wrong device — device-scoped membership must not match bare membership.
	if _, found := findGroupMember(members, "u2", ""); found {
		t.Fatal("expected device-scoped member not to match empty device lookup")
	}

	// Bare membership must not match a device-scoped query.
	if _, found := findGroupMember(members, "u1", "iphone"); found {
		t.Fatal("expected empty-device member not to match device lookup")
	}
}

func TestFindGroupMember_FoundAndDisabledDrift(t *testing.T) {
	t.Parallel()

	members := []pushover.GroupMember{
		{User: "u1", Device: "", Disabled: true, Memo: "on leave"},
		{User: "u2", Device: "pixel", Disabled: false, Memo: ""},
	}

	m, found := findGroupMember(members, "u1", "")
	if !found {
		t.Fatal("expected to find u1")
	}
	if !m.Disabled {
		t.Error("expected disabled=true from remote membership")
	}
	if m.Memo != "on leave" {
		t.Errorf("unexpected memo: %q", m.Memo)
	}

	m, found = findGroupMember(members, "u2", "pixel")
	if !found {
		t.Fatal("expected to find u2/pixel")
	}
	if m.Disabled {
		t.Error("expected disabled=false")
	}
}

func TestApplyGroupMemberToModel_SyncsDisabledAndMemo(t *testing.T) {
	t.Parallel()

	data := &GroupUserResourceModel{
		GroupKey: types.StringValue("g"),
		UserKey:  types.StringValue("u"),
		Disabled: types.BoolValue(false),
		Memo:     types.StringValue("old memo"),
	}

	applyGroupMemberToModel(data, pushover.GroupMember{
		User:     "u",
		Disabled: true,
		Memo:     "new memo",
	})

	if !data.Disabled.ValueBool() {
		t.Error("expected disabled synced to true")
	}
	if data.Memo.ValueString() != "new memo" {
		t.Errorf("expected memo synced, got %q", data.Memo.ValueString())
	}

	// Remote memo cleared.
	applyGroupMemberToModel(data, pushover.GroupMember{
		User:     "u",
		Disabled: false,
		Memo:     "",
	})
	if !data.Memo.IsNull() {
		t.Errorf("expected memo null after remote clear, got %#v", data.Memo)
	}
	if data.Disabled.ValueBool() {
		t.Error("expected disabled synced to false")
	}
}

func TestIsGroupNotFoundError(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"pushover API error: group not found":                true,
		"pushover API error: no such group":                  true,
		"pushover API error: invalid group":                  true,
		"pushover API error: not found":                      false,
		"pushover API returned HTTP 404: 404 page not found": false,
		"pushover API returned HTTP 404: 404 Not Found":      false,
		"pushover API returned HTTP 404":                     false,
		"pushover API error: user not found":                 false,
		"pushover API error: token not found":                false,
		"pushover API error: rate limited":                   false,
		"":                                                   false,
	}
	for msg, want := range cases {
		var err error
		if msg != "" {
			err = &testError{msg: msg}
		}
		if got := isGroupNotFoundError(err); got != want {
			t.Errorf("isGroupNotFoundError(%q)=%v, want %v", msg, got, want)
		}
	}
}

type testError struct{ msg string }

func (e *testError) Error() string { return e.msg }

// TestGroupUserResource_Read_RemovesMissingMembership verifies Read drops state
// when the user is no longer a member of the group (external removal).
func TestGroupUserResource_Read_RemovesMissingMembership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]interface{}{
			"status":  1,
			"request": "req-1",
			"name":    "ops",
			// Target user is absent — membership was removed outside Terraform.
			"users": []map[string]interface{}{
				{"user": "other_user", "device": "", "memo": "", "disabled": false},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	r := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema errors: %v", schemaResp.Diagnostics)
	}

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, "note"),
			"disabled":  tftypes.NewValue(tftypes.Bool, false),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}

	resp := &resource.ReadResponse{State: state}
	r.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatal("expected state to be removed when membership is missing")
	}
}

// TestGroupUserResource_Read_SyncsDisabledDrift verifies enable/disable changes
// made outside Terraform are reflected on refresh.
func TestGroupUserResource_Read_SyncsDisabledDrift(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := json.Marshal(map[string]interface{}{
			"status":  1,
			"request": "req-2",
			"name":    "ops",
			"users": []map[string]interface{}{
				{"user": "uKey", "device": "", "memo": "remote memo", "disabled": true},
			},
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	res := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, "local memo"),
			"disabled":  tftypes.NewValue(tftypes.Bool, false),
			"api_token": tftypes.NewValue(tftypes.String, nil), // local says enabled
		}),
	}

	resp := &resource.ReadResponse{State: state}
	res.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if resp.State.Raw.IsNull() {
		t.Fatal("expected state to remain when membership exists")
	}

	var got GroupUserResourceModel
	diags := resp.State.Get(context.Background(), &got)
	if diags.HasError() {
		t.Fatalf("state get errors: %v", diags)
	}
	if !got.Disabled.ValueBool() {
		t.Error("expected disabled=true after refresh of remote disable")
	}
	if got.Memo.ValueString() != "remote memo" {
		t.Errorf("expected remote memo, got %q", got.Memo.ValueString())
	}
}

// TestGroupUserResource_Read_GroupNotFoundRemovesState treats a missing group
// as absent membership.
func TestGroupUserResource_Read_GroupNotFoundRemovesState(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":0,"errors":["group not found"],"request":"r"}`))
	}))
	defer srv.Close()

	res := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, nil),
			"disabled":  tftypes.NewValue(tftypes.Bool, false),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}

	resp := &resource.ReadResponse{State: state}
	res.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if !resp.State.Raw.IsNull() {
		t.Fatal("expected state removed when group not found")
	}
}

// TestGroupUserResource_Read_UnrelatedHTTP404RetainsStateWithError verifies that
// an unrelated HTTP 404 response (e.g. from an intermediary or HTML error body)
// does not remove membership from state, but reports an error diagnostic instead.
func TestGroupUserResource_Read_UnrelatedHTTP404RetainsStateWithError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("404 page not found"))
	}))
	defer srv.Close()

	res := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, nil),
			"disabled":  tftypes.NewValue(tftypes.Bool, false),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}

	resp := &resource.ReadResponse{State: state}
	res.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostic error for unrelated HTTP 404, got none")
	}
	if resp.State.Raw.IsNull() {
		t.Fatal("expected state to be retained on unrelated HTTP 404 error, but it was removed")
	}
}

// TestGroupUserResource_Read_UnrelatedAPIErrorRetainsStateWithError verifies that
// unrelated API errors containing substring 'not found' (like user not found or token not found)
// do not remove membership from state, but report an error diagnostic instead.
func TestGroupUserResource_Read_UnrelatedAPIErrorRetainsStateWithError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":0,"errors":["token not found"],"request":"r"}`))
	}))
	defer srv.Close()

	res := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, nil),
			"disabled":  tftypes.NewValue(tftypes.Bool, false),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}

	resp := &resource.ReadResponse{State: state}
	res.Read(context.Background(), resource.ReadRequest{State: state}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected diagnostic error for unrelated API error, got none")
	}
	if resp.State.Raw.IsNull() {
		t.Fatal("expected state to be retained on unrelated API error, but it was removed")
	}
}

// TestGroupUserResource_Update_ReDisablesAfterMemoChange verifies that updating
// memo on a disabled group member re-applies the disable API call since Pushover's
// add_user endpoint automatically re-enables users.
func TestGroupUserResource_Update_ReDisablesAfterMemoChange(t *testing.T) {
	t.Parallel()

	var addCalled, disableCalled bool
	var postedMemo string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/add_user.json"):
			addCalled = true
			_ = r.ParseForm()
			postedMemo = r.FormValue("memo")
			_, _ = w.Write([]byte(`{"status":1,"request":"req-add"}`))
		case r.Method == http.MethodPost && strings.Contains(r.URL.Path, "/disable_user.json"):
			disableCalled = true
			_, _ = w.Write([]byte(`{"status":1,"request":"req-dis"}`))
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":0,"errors":["not found"]}`))
		}
	}))
	defer srv.Close()

	res := &GroupUserResource{
		client: pushover.NewClientWithBase("tok", srv.URL, srv.Client()),
	}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)

	plan := tfsdk.Plan{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, "new memo"),
			"disabled":  tftypes.NewValue(tftypes.Bool, true),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}
	state := tfsdk.State{
		Schema: schemaResp.Schema,
		Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, "old memo"),
			"disabled":  tftypes.NewValue(tftypes.Bool, true),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}

	resp := &resource.UpdateResponse{State: state}
	res.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	if !addCalled {
		t.Error("expected AddGroupUser to be called for memo change")
	}
	if postedMemo != "new memo" {
		t.Errorf("expected memo %q, got %q", "new memo", postedMemo)
	}
	if !disableCalled {
		t.Error("expected DisableGroupUser to be called to re-disable member after memo update")
	}
}

func groupUserCreate(t *testing.T, disabled bool, h http.HandlerFunc) resource.CreateResponse {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	client := pushover.NewClientWithBase("tok", srv.URL, srv.Client())
	client.SetRetryPolicy(0, 0, 0)
	res := &GroupUserResource{client: client}

	schemaResp := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatalf("schema errors: %v", schemaResp.Diagnostics)
	}
	sch := schemaResp.Schema
	plan := tfsdk.Plan{
		Schema: sch,
		Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), map[string]tftypes.Value{
			"id":        tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			"group_key": tftypes.NewValue(tftypes.String, "gKey"),
			"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
			"device":    tftypes.NewValue(tftypes.String, nil),
			"memo":      tftypes.NewValue(tftypes.String, nil),
			"disabled":  tftypes.NewValue(tftypes.Bool, disabled),
			"api_token": tftypes.NewValue(tftypes.String, nil),
		}),
	}
	resp := resource.CreateResponse{State: tfsdk.State{
		Schema: sch,
		Raw:    tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil),
	}}
	res.Create(context.Background(), resource.CreateRequest{Plan: plan}, &resp)
	return resp
}

// A failed follow-up disable must not orphan the member that add_user created:
// state is kept with disabled = false so the next plan corrects it.
func TestGroupUserResource_Create_DisableFailureKeepsTrackedState(t *testing.T) {
	t.Parallel()

	var disableCalls int
	resp := groupUserCreate(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/groups/gKey/add_user.json":
			_, _ = w.Write([]byte(`{"status":1,"request":"r1"}`))
		case "/groups/gKey/disable_user.json":
			disableCalls++
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":0,"errors":["disable failed"],"request":"r2"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic when disable fails")
	}
	if disableCalls != 1 {
		t.Fatalf("disable calls = %d, want 1", disableCalls)
	}
	if resp.State.Raw.IsNull() {
		t.Fatal("expected state to be saved after add_user succeeded")
	}
	var got GroupUserResourceModel
	if diags := resp.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("state get: %v", diags)
	}
	if got.Disabled.ValueBool() {
		t.Fatal("expected disabled = false in state after the disable call failed")
	}
	if got.ID.ValueString() != "gKey/uKey" {
		t.Fatalf("id = %q", got.ID.ValueString())
	}
}

func TestGroupUserResource_Create_DisabledSuccess(t *testing.T) {
	t.Parallel()

	resp := groupUserCreate(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"r"}`))
	})
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var got GroupUserResourceModel
	if diags := resp.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("state get: %v", diags)
	}
	if !got.Disabled.ValueBool() {
		t.Fatal("expected disabled = true in state")
	}
}

func TestGroupUserResource_Create_EnabledSkipsDisable(t *testing.T) {
	t.Parallel()

	resp := groupUserCreate(t, false, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/disable_user.json") {
			t.Errorf("disable_user must not be called when disabled = false")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":1,"request":"r"}`))
	})
	if resp.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", resp.Diagnostics)
	}
	var got GroupUserResourceModel
	if diags := resp.State.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("state get: %v", diags)
	}
	if got.Disabled.ValueBool() {
		t.Fatal("expected disabled = false in state")
	}
}
