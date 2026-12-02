// Copyright (c) PlaneOpsCc
// SPDX-License-Identifier: MPL-2.0

package client_test

import (
	"slices"
	"testing"

	"github.com/planeopscc/terraform-provider-protonpass/internal/passcli"
	"github.com/planeopscc/terraform-provider-protonpass/internal/passcli/client"
	"github.com/planeopscc/terraform-provider-protonpass/internal/testutil"
)

func TestReadItem_CustomWithExtraFields(t *testing.T) {
	fixture := testutil.LoadFixture(t, "item_custom_extra_fields.json")
	runner := testutil.NewFakeRunner(map[string]testutil.FakeResponse{
		"item view": {Stdout: fixture},
	})
	c := client.NewBaseClient(runner)

	item, err := c.ReadItem(t.Context(), "item-1", "share-1")
	if err != nil {
		t.Fatalf("ReadItem returned error: %v", err)
	}
	if item.Type != "custom" {
		t.Errorf("expected type 'custom', got %q", item.Type)
	}
	want := []passcli.ExtraField{
		{Name: "API Key", Type: "hidden", Value: "My Api Key"},
		{Name: "Secret", Type: "hidden", Value: "My Secret"},
		{Name: "Permissions", Type: "text", Value: "read, write"},
	}
	if !slices.Equal(item.ExtraFields, want) {
		t.Errorf("extra fields:\n got  %+v\n want %+v", item.ExtraFields, want)
	}
}

func TestUpdateItemExtraFields(t *testing.T) {
	tests := []struct {
		name          string
		fieldType     string
		wantFieldType bool // whether --field-type must be passed
	}{
		{"default type", "", false},
		{"text type", "text", false}, // default: omitted so that pass-cli 2.2.x still works
		{"hidden type", "hidden", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := testutil.NewFakeRunner(map[string]testutil.FakeResponse{
				"item update": {},
			})
			c := client.NewBaseClient(runner)
			err := c.UpdateItemExtraFields(t.Context(), "item-1", "share-1", tc.fieldType, map[string]string{"API Key": "k=v"})
			if err != nil {
				t.Fatalf("UpdateItemExtraFields returned error: %v", err)
			}
			args := runner.Calls[0].Args
			if !slices.Contains(args, "API Key=k=v") {
				t.Errorf("expected field 'API Key=k=v' in args: %v", args)
			}
			if got := slices.Contains(args, "--field-type="+tc.fieldType); got != tc.wantFieldType {
				t.Errorf("--field-type=%s present = %v, want %v (args: %v)", tc.fieldType, got, tc.wantFieldType, args)
			}
		})
	}
}

func TestUpdateItemExtraFields_NoFieldsNoCall(t *testing.T) {
	runner := testutil.NewFakeRunner(nil)
	c := client.NewBaseClient(runner)
	if err := c.UpdateItemExtraFields(t.Context(), "item-1", "share-1", "hidden", nil); err != nil {
		t.Fatalf("UpdateItemExtraFields returned error: %v", err)
	}
	if len(runner.Calls) != 0 {
		t.Errorf("expected no pass-cli call, got %v", runner.Calls)
	}
}
