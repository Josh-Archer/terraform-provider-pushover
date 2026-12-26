// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// groupTokenServer answers every Groups API call and records the token used.
func groupTokenServer(t *testing.T) (*httptest.Server, func() map[string][]string) {
	t.Helper()
	var mu sync.Mutex
	tokens := map[string][]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		mu.Lock()
		tokens[r.Method+" "+r.URL.Path] = append(tokens[r.Method+" "+r.URL.Path], r.FormValue("token"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"status":1,"request":"req","name":"Ops","users":[{"user":"uKey","device":"","memo":"m","disabled":false}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":1,"request":"req"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() map[string][]string {
		mu.Lock()
		defer mu.Unlock()
		out := map[string][]string{}
		for k, v := range tokens {
			out[k] = append([]string(nil), v...)
		}
		return out
	}
}

func groupUserRaw(s schema.Schema, disabled bool, token interface{}) tftypes.Value {
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, "gKey/uKey"),
		"group_key": tftypes.NewValue(tftypes.String, "gKey"),
		"user_key":  tftypes.NewValue(tftypes.String, "uKey"),
		"device":    tftypes.NewValue(tftypes.String, nil),
		"memo":      tftypes.NewValue(tftypes.String, "m"),
		"disabled":  tftypes.NewValue(tftypes.Bool, disabled),
		"api_token": tftypes.NewValue(tftypes.String, token),
	})
}

func TestGroupUserResource_APITokenOverrideOnEveryCall(t *testing.T) {
	t.Parallel()
	srv, recorded := groupTokenServer(t)
	res := &GroupUserResource{client: pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())}
	sr := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, sr)
	if a, ok := sr.Schema.Attributes["api_token"]; !ok || !a.IsSensitive() || !a.IsOptional() {
		t.Fatalf("api_token must be an optional sensitive attribute")
	}
	ctx := context.Background()

	// Create disabled: add_user + disable_user.
	createPlan := tfsdk.Plan{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, true, "owner_token")}
	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema}}
	res.Create(ctx, resource.CreateRequest{Plan: createPlan}, cResp)
	if cResp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", cResp.Diagnostics)
	}
	// Read.
	rResp := &resource.ReadResponse{State: cResp.State}
	res.Read(ctx, resource.ReadRequest{State: cResp.State}, rResp)
	if rResp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", rResp.Diagnostics)
	}
	// Update enable.
	prior := tfsdk.State{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, true, "owner_token")}
	uPlan := tfsdk.Plan{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, false, "owner_token")}
	uResp := &resource.UpdateResponse{State: prior}
	res.Update(ctx, resource.UpdateRequest{Plan: uPlan, State: prior}, uResp)
	if uResp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", uResp.Diagnostics)
	}
	// Delete.
	dState := tfsdk.State{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, false, "owner_token")}
	dResp := &resource.DeleteResponse{State: dState}
	res.Delete(ctx, resource.DeleteRequest{State: dState}, dResp)
	if dResp.Diagnostics.HasError() {
		t.Fatalf("Delete: %v", dResp.Diagnostics)
	}

	got := recorded()
	for _, key := range []string{
		"POST /groups/gKey/add_user.json",
		"POST /groups/gKey/disable_user.json",
		"GET /groups/gKey.json",
		"POST /groups/gKey/enable_user.json",
		"POST /groups/gKey/delete_user.json",
	} {
		toks := got[key]
		if len(toks) == 0 {
			t.Errorf("%s was not called (calls: %v)", key, got)
		}
		for _, tok := range toks {
			if tok != "owner_token" {
				t.Errorf("%s token = %q, want owner_token", key, tok)
			}
		}
	}
}

func TestGroupUserResource_APITokenOnlyChangeMakesNoCalls(t *testing.T) {
	t.Parallel()
	srv, recorded := groupTokenServer(t)
	res := &GroupUserResource{client: pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())}
	sr := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, sr)
	prior := tfsdk.State{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, false, nil)}
	plan := tfsdk.Plan{Schema: sr.Schema, Raw: groupUserRaw(sr.Schema, false, "owner_token")}
	resp := &resource.UpdateResponse{State: prior}
	res.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: prior}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", resp.Diagnostics)
	}
	if got := recorded(); len(got) != 0 {
		t.Fatalf("api_token-only update made API calls: %v", got)
	}
	var st GroupUserResourceModel
	resp.State.Get(context.Background(), &st)
	if st.APIToken.ValueString() != "owner_token" {
		t.Fatalf("state api_token not updated")
	}
}

func groupRaw(name string, token interface{}) tftypes.Value {
	return tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"id": tftypes.String, "group_key": tftypes.String, "name": tftypes.String, "api_token": tftypes.String,
	}}, map[string]tftypes.Value{
		"id":        tftypes.NewValue(tftypes.String, "gKey"),
		"group_key": tftypes.NewValue(tftypes.String, "gKey"),
		"name":      tftypes.NewValue(tftypes.String, name),
		"api_token": tftypes.NewValue(tftypes.String, token),
	})
}

func TestGroupResource_APITokenOverride(t *testing.T) {
	t.Parallel()
	srv, recorded := groupTokenServer(t)
	res := &GroupResource{client: pushover.NewClientWithBase("provider_token", srv.URL, srv.Client())}
	sr := &resource.SchemaResponse{}
	res.Schema(context.Background(), resource.SchemaRequest{}, sr)
	if a, ok := sr.Schema.Attributes["api_token"]; !ok || !a.IsSensitive() || !a.IsOptional() {
		t.Fatalf("api_token must be an optional sensitive attribute")
	}
	ctx := context.Background()

	cResp := &resource.CreateResponse{State: tfsdk.State{Schema: sr.Schema}}
	res.Create(ctx, resource.CreateRequest{Plan: tfsdk.Plan{Schema: sr.Schema, Raw: groupRaw("Ops", "owner_token")}}, cResp)
	if cResp.Diagnostics.HasError() {
		t.Fatalf("Create: %v", cResp.Diagnostics)
	}
	rResp := &resource.ReadResponse{State: cResp.State}
	res.Read(ctx, resource.ReadRequest{State: cResp.State}, rResp)
	if rResp.Diagnostics.HasError() {
		t.Fatalf("Read: %v", rResp.Diagnostics)
	}
	// Token-only change: no rename call.
	prior := tfsdk.State{Schema: sr.Schema, Raw: groupRaw("Ops", nil)}
	uResp := &resource.UpdateResponse{State: prior}
	res.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sr.Schema, Raw: groupRaw("Ops", "owner_token")}, State: prior}, uResp)
	if uResp.Diagnostics.HasError() {
		t.Fatalf("Update: %v", uResp.Diagnostics)
	}
	// Rename with override.
	prior2 := tfsdk.State{Schema: sr.Schema, Raw: groupRaw("Ops", "owner_token")}
	u2 := &resource.UpdateResponse{State: prior2}
	res.Update(ctx, resource.UpdateRequest{Plan: tfsdk.Plan{Schema: sr.Schema, Raw: groupRaw("On Call", "owner_token")}, State: prior2}, u2)
	if u2.Diagnostics.HasError() {
		t.Fatalf("Update rename: %v", u2.Diagnostics)
	}

	got := recorded()
	renames := got["POST /groups/gKey/rename.json"]
	if len(renames) != 2 {
		t.Fatalf("rename calls = %v, want 2 (create + name change; token-only change must not rename)", renames)
	}
	for _, tok := range append(renames, got["GET /groups/gKey.json"]...) {
		if tok != "owner_token" {
			t.Errorf("token = %q, want owner_token (calls: %v)", tok, got)
		}
	}
	if len(got["GET /groups/gKey.json"]) != 1 {
		t.Errorf("expected one read, got %v", got)
	}
}
