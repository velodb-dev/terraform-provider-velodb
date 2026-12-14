package resource

import (
	"context"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestWarehouseTDEKeyValidation(t *testing.T) {
	ctx := context.Background()
	var r WarehouseResource
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	schema := schemaResp.Schema
	objectType := schema.Type().TerraformType(ctx).(tftypes.Object)

	for _, tt := range []struct {
		name            string
		deploymentMode  any
		setupMode       any
		enableTDE       any
		keyID           any
		wantConfigError bool
		wantCreateError bool
		wantSummary     string
	}{
		{name: "SaaS with TDE switch", deploymentMode: "SaaS", enableTDE: true},
		{name: "SaaS with TDE switch and key", deploymentMode: "SaaS", enableTDE: true, keyID: int64(42), wantConfigError: true, wantCreateError: true},
		{name: "SaaS with key only", deploymentMode: "SaaS", keyID: int64(42), wantConfigError: true, wantCreateError: true},
		{name: "SaaS with unresolved key", deploymentMode: "SaaS", keyID: tftypes.UnknownValue},
		{name: "unresolved deployment mode", deploymentMode: tftypes.UnknownValue, keyID: int64(42)},
		{name: "BYOC Advanced with key", deploymentMode: "BYOC", setupMode: "advanced", keyID: int64(42)},
		{name: "BYOC Guided with key", deploymentMode: "BYOC", setupMode: "guided", keyID: int64(42), wantCreateError: true},
		{name: "BYOC with key and omitted setup mode", deploymentMode: "BYOC", keyID: int64(42), wantCreateError: true},
		{name: "fractional key ID", deploymentMode: "BYOC", setupMode: "advanced", keyID: big.NewFloat(42.5), wantConfigError: true, wantCreateError: true, wantSummary: "Invalid TDE encryption key ID"},
		{name: "key ID out of range", deploymentMode: "BYOC", setupMode: "advanced", keyID: new(big.Float).SetUint64(1 << 63), wantConfigError: true, wantCreateError: true, wantSummary: "Invalid TDE encryption key ID"},
		{name: "BYOC with key and unresolved setup mode", deploymentMode: "BYOC", setupMode: tftypes.UnknownValue, keyID: int64(42)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fields := map[string]any{
				"deployment_mode":       tt.deploymentMode,
				"enable_tde":            tt.enableTDE,
				"setup_mode":            tt.setupMode,
				"tde_encryption_key_id": tt.keyID,
			}
			values := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
			for name, valueType := range objectType.AttributeTypes {
				values[name] = tftypes.NewValue(valueType, fields[name])
			}
			raw := tftypes.NewValue(objectType, values)
			var validation resource.ValidateConfigResponse
			r.ValidateConfig(ctx, resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: schema, Raw: raw},
			}, &validation)
			assertTDEKeyDiagnostic(t, validation.Diagnostics, tt.wantConfigError, tt.wantSummary)
			if !tt.wantConfigError {
				if validation.Diagnostics.HasError() {
					t.Fatalf("unexpected config errors: %v", validation.Diagnostics)
				}
			}

			plan := tfsdk.Plan{Schema: schema, Raw: raw}
			var planned resource.ModifyPlanResponse
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{
				Config: tfsdk.Config{Schema: schema, Raw: raw},
				Plan:   plan, State: tfsdk.State{Schema: schema, Raw: tftypes.NewValue(objectType, nil)},
			}, &planned)
			assertTDEKeyDiagnostic(t, planned.Diagnostics, tt.wantCreateError, tt.wantSummary)

			if tt.wantCreateError {
				var created resource.CreateResponse
				r.Create(ctx, resource.CreateRequest{Plan: plan}, &created)
				assertTDEKeyDiagnostic(t, created.Diagnostics, true, tt.wantSummary)
			}
		})
	}
}

func assertTDEKeyDiagnostic(t *testing.T, diagnostics diag.Diagnostics, want bool, wantSummary string) {
	t.Helper()
	for _, item := range diagnostics.Errors() {
		if withPath, ok := item.(diag.DiagnosticWithPath); ok && withPath.Path().Equal(path.Root("tde_encryption_key_id")) {
			if !want {
				t.Fatalf("unexpected TDE key error: %v", item)
			}
			if wantSummary != "" && item.Summary() != wantSummary {
				t.Fatalf("expected %q, got %q", wantSummary, item.Summary())
			}
			return
		}
	}
	if want {
		t.Fatalf("expected a tde_encryption_key_id error, got %v", diagnostics)
	}
}
