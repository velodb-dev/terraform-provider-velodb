package resource

import (
	"context"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

func TestWarehouseSecurityModifyPlan(t *testing.T) {
	ctx := context.Background()
	var r WarehouseResource
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	schema := schemaResp.Schema
	objectType := schema.Type().TerraformType(ctx).(tftypes.Object)
	raw := func(fields map[string]any) tftypes.Value {
		values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
		for name, valueType := range objectType.AttributeTypes {
			values[name] = tftypes.NewValue(valueType, fields[name])
		}
		return tftypes.NewValue(objectType, values)
	}
	prior := raw(map[string]any{
		"name": "original", "enable_mysql_ssl": true, "enable_http_ssl": false,
		"enable_tde": true, "tde_encryption_key_id": int64(42),
	})
	for _, tt := range []struct {
		name   string
		fields map[string]any
		want   int
	}{
		{name: "omitted settings", fields: map[string]any{"name": "renamed"}},
		{name: "unchanged settings", fields: map[string]any{"enable_mysql_ssl": true, "enable_http_ssl": false, "enable_tde": true, "tde_encryption_key_id": int64(42)}},
		{name: "changed settings", fields: map[string]any{"enable_mysql_ssl": false, "enable_http_ssl": true, "enable_tde": false}, want: 3},
		{name: "defer unknown setting", fields: map[string]any{"enable_tde": tftypes.UnknownValue}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			config := raw(tt.fields)
			req := resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: schema, Raw: config},
				Plan:   tfsdk.Plan{Schema: schema, Raw: config},
				State:  tfsdk.State{Schema: schema, Raw: prior},
			}
			resp := resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, &resp)
			if resp.Diagnostics.ErrorsCount() != tt.want || len(resp.RequiresReplace) != 0 {
				t.Fatalf("expected %d errors and no replacement, got %v and %v", tt.want, resp.Diagnostics, resp.RequiresReplace)
			}
		})
	}

	priorState := tfsdk.State{Schema: schema, Raw: prior}
	var update resource.UpdateResponse
	r.Update(ctx, resource.UpdateRequest{
		Plan:  tfsdk.Plan{Schema: schema, Raw: raw(map[string]any{"name": "renamed", "enable_tde": false})},
		State: priorState,
	}, &update)
	if update.Diagnostics.ErrorsCount() != 1 || !update.State.Raw.Equal(prior) {
		t.Fatalf("expected rejected update and unchanged state, got %v and %v", update.Diagnostics, update.State.Raw)
	}
}

func TestWarehouseSecurityCreateInput(t *testing.T) {
	for _, tt := range []struct {
		name   string
		value  types.Bool
		json   string
		reject bool
	}{
		{name: "omitted", value: types.BoolNull()},
		{name: "unknown", value: types.BoolUnknown()},
		{name: "enabled", value: types.BoolValue(true), json: "true", reject: true},
		{name: "disabled", value: types.BoolValue(false), json: "false", reject: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var saas, byoc diag.Diagnostics
			validateWarehouseTDE("SaaS", tt.value, &saas)
			validateWarehouseTDE("BYOC", tt.value, &byoc)
			if saas.HasError() || byoc.HasError() != tt.reject {
				t.Fatalf("unexpected validation: SaaS %v, BYOC %v", saas, byoc)
			}

			var req client.CreateWarehouseRequest
			setOptionalBool(&req.EnableMysqlSsl, tt.value)
			setOptionalBool(&req.EnableHttpSsl, tt.value)
			setOptionalBool(&req.EnableTde, tt.value)
			payload, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(payload, &fields); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"enableMysqlSsl", "enableHttpSsl", "enableTde"} {
				if got := string(fields[field]); got != tt.json {
					t.Errorf("%s JSON = %q, want %q", field, got, tt.json)
				}
			}
			for _, field := range []string{"enableTls", "enableHttps"} {
				if _, exists := fields[field]; exists {
					t.Errorf("create payload contains legacy JSON field %q", field)
				}
			}
		})
	}
}

func TestWarehouseReadSecuritySettings(t *testing.T) {
	var wh client.WarehouseItem
	if err := json.Unmarshal([]byte(`{"enableMysqlSsl":true,"enableHttpSsl":false,"enableTde":false,"tdeEncryptionKeyId":42}`), &wh); err != nil {
		t.Fatal(err)
	}
	state := WarehouseResourceModel{EnableHttpSsl: types.BoolValue(true), EnableTde: types.BoolValue(true)}
	state.readSecuritySettings(&wh)
	state.readSecuritySettings(&client.WarehouseItem{})
	if state.EnableMysqlSsl != types.BoolValue(true) || state.EnableHttpSsl != types.BoolValue(false) ||
		state.EnableTde != types.BoolValue(false) || !state.TdeEncryptionKeyId.Equal(types.NumberValue(big.NewFloat(42))) {
		t.Fatalf("unexpected security state after reported and omitted values: %#v", state)
	}

	var imported WarehouseResourceModel
	imported.readSecuritySettings(&client.WarehouseItem{})
	if !imported.EnableMysqlSsl.IsNull() || !imported.EnableHttpSsl.IsNull() || !imported.EnableTde.IsNull() || !imported.TdeEncryptionKeyId.IsNull() {
		t.Fatalf("omitted values on import should be null: %#v", imported)
	}

	planned := WarehouseResourceModel{
		EnableMysqlSsl: types.BoolUnknown(), EnableHttpSsl: types.BoolUnknown(),
		EnableTde: types.BoolUnknown(), TdeEncryptionKeyId: types.NumberUnknown(),
	}
	planned.readSecuritySettings(&client.WarehouseItem{})
	if !planned.EnableMysqlSsl.IsNull() || !planned.EnableHttpSsl.IsNull() || !planned.EnableTde.IsNull() || !planned.TdeEncryptionKeyId.IsNull() {
		t.Fatalf("unreported plan values should resolve to null: %#v", planned)
	}
}
