// Copyright (c) PlaneOpsCc
// SPDX-License-Identifier: MPL-2.0

package resources

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/planeopscc/terraform-provider-protonpass/internal/passcli"
	"github.com/planeopscc/terraform-provider-protonpass/internal/testutil"
)

func extraFieldsMap(t *testing.T, fields map[string]extraFieldModel) types.Map {
	t.Helper()
	m, diags := types.MapValueFrom(t.Context(), extraFieldObjectType, fields)
	if diags.HasError() {
		t.Fatalf("building extra_fields map: %v", diags)
	}
	return m
}

func ef(fieldType, value string) extraFieldModel {
	return extraFieldModel{Type: types.StringValue(fieldType), Value: types.StringValue(value)}
}

var remoteExtraFields = []passcli.ExtraField{
	{Name: "API Key", Type: "hidden", Value: "remote-key"},
	{Name: "Permissions", Type: "text", Value: "read"},
}

// Only the fields already in the model are kept: other custom fields are not managed.
func TestMapItemToModel_ExtraFieldsKeepsManagedOnly(t *testing.T) {
	r := &ItemResource{}
	data := ItemResourceModel{
		Type: types.StringValue("custom"),
		ExtraFields: extraFieldsMap(t, map[string]extraFieldModel{
			"API Key": ef("hidden", "old-key"),
			"Missing": ef("text", "gone"), // deleted remotely: must disappear to show a diff
		}),
	}
	item := &passcli.ItemJSON{ItemID: "item-1", ShareID: "share-1", ExtraFields: remoteExtraFields}

	if diags := r.mapItemToModel(t.Context(), item, &data); diags.HasError() {
		t.Fatalf("mapItemToModel: %v", diags)
	}

	want := extraFieldsMap(t, map[string]extraFieldModel{"API Key": ef("hidden", "remote-key")})
	if !data.ExtraFields.Equal(want) {
		t.Errorf("extra_fields:\n got  %v\n want %v", data.ExtraFields, want)
	}
}

// A null extra_fields (not configured, or just imported) stays null.
func TestMapItemToModel_ExtraFieldsNullStaysNull(t *testing.T) {
	r := &ItemResource{}
	data := ItemResourceModel{Type: types.StringValue("custom"), ExtraFields: types.MapNull(extraFieldObjectType)}
	item := &passcli.ItemJSON{ItemID: "item-1", ShareID: "share-1", ExtraFields: remoteExtraFields}

	if diags := r.mapItemToModel(t.Context(), item, &data); diags.HasError() {
		t.Fatalf("mapItemToModel: %v", diags)
	}
	if !data.ExtraFields.IsNull() {
		t.Errorf("expected null extra_fields, got %v", data.ExtraFields)
	}
}

func TestApplyExtraFields_GroupsByTypeAndSkipsUnchanged(t *testing.T) {
	runner := testutil.NewFakeRunner(map[string]testutil.FakeResponse{"item update": {}})
	r := &ItemResource{client: testutil.NewFakeClient(t, runner)}

	planned := map[string]extraFieldModel{
		"API Key":     ef("hidden", "remote-key"), // unchanged
		"Permissions": ef("text", "read, write"),  // changed
		"Token":       ef("hidden", "new-token"),  // new
	}
	current := map[string]extraFieldModel{
		"API Key":     ef("hidden", "remote-key"),
		"Permissions": ef("text", "read"),
		"Old":         ef("text", "x"), // removed from config: warning only
	}

	diags := r.applyExtraFields(t.Context(), "item-1", "share-1", remoteExtraFields, planned, current)
	if diags.HasError() {
		t.Fatalf("applyExtraFields: %v", diags)
	}
	if diags.WarningsCount() != 1 {
		t.Errorf("expected 1 warning for the removed field, got %v", diags)
	}

	// One call per type, sorted: hidden then text.
	if len(runner.Calls) != 2 {
		t.Fatalf("expected 2 pass-cli calls, got %d: %v", len(runner.Calls), runner.Calls)
	}
	hidden, text := runner.Calls[0].Args, runner.Calls[1].Args
	if !slices.Contains(hidden, "--field-type=hidden") || !slices.Contains(hidden, "Token=new-token") || slices.Contains(hidden, "API Key=remote-key") {
		t.Errorf("unexpected hidden call: %v", hidden)
	}
	if !slices.Contains(text, "Permissions=read, write") || slices.Contains(text, "--field-type=text") {
		t.Errorf("unexpected text call: %v", text)
	}
}

func TestApplyExtraFields_RefusesTypeChange(t *testing.T) {
	runner := testutil.NewFakeRunner(map[string]testutil.FakeResponse{"item update": {}})
	r := &ItemResource{client: testutil.NewFakeClient(t, runner)}

	planned := map[string]extraFieldModel{"Permissions": ef("hidden", "read")} // remote is text

	diags := r.applyExtraFields(t.Context(), "item-1", "share-1", remoteExtraFields, planned, nil)
	if !diags.HasError() {
		t.Fatal("expected an error for a type change")
	}
	if len(runner.Calls) != 0 {
		t.Errorf("expected no pass-cli call, got %v", runner.Calls)
	}
}

// An item whose extra fields could not be set stays in state, so that Terraform
// replaces it instead of leaving it behind and creating a duplicate.
func TestItemResourceCreate_ExtraFieldsFailureKeepsItem(t *testing.T) {
	runner := testutil.NewFakeRunner(map[string]testutil.FakeResponse{
		"item create": {Stdout: []byte("item-1\n")},
		"item view":   {Stdout: []byte(`{"item": {"id": "item-1", "share_id": "share-1", "content": {"title": "My Note", "content": {"Note": null}}}}`)},
		"item update": {Err: &passcli.CLIError{ExitCode: 1, Stderr: "boom"}},
	})
	r := &ItemResource{client: testutil.NewFakeClient(t, runner)}

	var schemaResp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schemaResp)
	empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(t.Context()), nil)

	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: empty}
	if diags := plan.Set(t.Context(), ItemResourceModel{
		ShareID:     types.StringValue("share-1"),
		Type:        types.StringValue("note"),
		Title:       types.StringValue("My Note"),
		URLs:        types.ListNull(types.StringType),
		ExtraFields: extraFieldsMap(t, map[string]extraFieldModel{"API Key": ef("hidden", "secret")}),
	}); diags.HasError() {
		t.Fatalf("building plan: %v", diags)
	}

	resp := &resource.CreateResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty}}
	r.Create(t.Context(), resource.CreateRequest{
		Plan:   plan,
		Config: tfsdk.Config(plan),
	}, resp)

	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error when setting extra fields fails")
	}
	var got ItemResourceModel
	if diags := resp.State.Get(t.Context(), &got); diags.HasError() {
		t.Fatalf("reading state: %v", diags)
	}
	if got.ItemID.ValueString() != "item-1" {
		t.Errorf("item_id in state = %v, want item-1", got.ItemID)
	}
}
