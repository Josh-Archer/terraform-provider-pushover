// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestTeamUserResource_Create_ReadFailureKeepsState(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		addStatus   int
		addBody     string
		wantTracked bool
	}{
		{"added", http.StatusOK, `{"status":1,"request":"req-add"}`, true},
		{"adopted", http.StatusBadRequest, `{"status":0,"errors":["user is already a member of the team"]}`, true},
		{"add failed", http.StatusBadRequest, `{"status":0,"errors":["email is invalid"]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var recovered atomic.Bool
			var removed atomic.Int32
			res := newTeamUserResource(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/teams/add_user.json":
					writeTeamJSON(w, tc.addStatus, tc.addBody)
				case "/teams.json":
					if !recovered.Load() {
						writeTeamJSON(w, http.StatusForbidden, `{"status":0,"errors":["listing unavailable"]}`)
						return
					}
					writeTeamJSON(w, http.StatusOK, `{"status":1,"name":"ops","users":[{"id":"user-id-1","name":"","email":"ada@example.com","administrator":false}]}`)
				case "/teams/remove_user.json":
					removed.Add(1)
					writeTeamJSON(w, http.StatusOK, `{"status":1}`)
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					writeTeamJSON(w, http.StatusNotFound, `{"status":0}`)
				}
			})
			ctx := context.Background()
			sch := teamUserSchema(t)
			plan := tfsdk.Plan{Schema: sch, Raw: teamUserObject(t, sch, map[string]tftypes.Value{
				"id":       tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"user_id":  tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
				"password": tftypes.NewValue(tftypes.String, "not-a-real-password"),
			})}
			resp := resource.CreateResponse{State: nullTeamState(sch)}
			res.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
			if !tc.wantTracked {
				if !resp.Diagnostics.HasError() {
					t.Fatal("expected create to report the failed add")
				}
				if !resp.State.Raw.IsNull() {
					t.Fatal("failed add must not save state")
				}
				return
			}
			if resp.Diagnostics.HasError() {
				t.Fatalf("saved membership should not be marked tainted: %v", resp.Diagnostics)
			}
			warned := false
			for _, d := range resp.Diagnostics.Warnings() {
				if d.Summary() == "Failed to read team after adding user" {
					warned = true
				}
			}
			if !warned {
				t.Fatalf("expected warning about the failed team listing: %v", resp.Diagnostics)
			}
			if resp.State.Raw.IsNull() {
				t.Fatal("user was added to the team, but a failed follow-up read left no Terraform state")
			}
			var got TeamUserResourceModel
			if d := resp.State.Get(ctx, &got); d.HasError() {
				t.Fatal(d)
			}
			if got.ID.ValueString() != "team-token/ada@example.com" || !got.UserID.IsNull() {
				t.Fatalf("unexpected provisional identifiers: id matches=%v user_id=%v", got.ID.ValueString() == "team-token/ada@example.com", got.UserID)
			}
			if got.Password.ValueString() != "not-a-real-password" {
				t.Fatal("password was not preserved")
			}

			recovered.Store(true)
			read := resource.ReadResponse{State: resp.State}
			res.Read(ctx, resource.ReadRequest{State: resp.State}, &read)
			if read.Diagnostics.HasError() {
				t.Fatal(read.Diagnostics)
			}
			if d := read.State.Get(ctx, &got); d.HasError() {
				t.Fatal(d)
			}
			if got.ID.ValueString() != "team-token/user-id-1" || got.UserID.ValueString() != "user-id-1" {
				t.Fatalf("refresh did not resolve the user id: %v", got.UserID)
			}
			del := resource.DeleteResponse{}
			res.Delete(ctx, resource.DeleteRequest{State: resp.State}, &del)
			if del.Diagnostics.HasError() || removed.Load() != 1 {
				t.Fatalf("delete from partial state: removed=%d diagnostics=%v", removed.Load(), del.Diagnostics)
			}
		})
	}
}
