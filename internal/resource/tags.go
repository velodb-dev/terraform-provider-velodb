package resource

import (
	"context"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func validateWarehouseTags(mode types.String, tags types.Map, diags *diag.Diagnostics) {
	if !tags.IsNull() && !mode.IsUnknown() && normalizeDeploymentMode(mode.ValueString()) != "BYOC" {
		diags.AddAttributeError(path.Root("tags"), "Warehouse tags require BYOC", "Omit tags for SaaS warehouses.")
	}
	validateTags(tags, diags)
}

func validateTags(tags types.Map, diags *diag.Diagnostics) {
	for key, value := range tags.Elements() {
		if value.IsNull() {
			diags.AddAttributeError(path.Root("tags").AtMapKey(key), "Invalid tag", "Provide a string value or remove this key.")
		}
	}
}

func tagValues(ctx context.Context, tags types.Map, diags *diag.Diagnostics) map[string]string {
	if tags.IsNull() || diags.HasError() {
		return nil
	}
	var values map[string]string
	diags.Append(tags.ElementsAs(ctx, &values, false)...)
	return values
}

// Refresh has no configuration. Retain confirmed tags and let planning decide
// whether the user still manages them or is relinquishing ownership.
const tagsUnavailableKey = "tags_unavailable"

func unavailableTags(prior types.Map, remote map[string]string) []byte {
	if !prior.IsNull() && remote == nil {
		return []byte("true")
	}
	return nil
}

func tagReadError(kind, id string) string {
	return fmt.Sprintf("Check warehouse.settings.read permission and API support for %s %q. The API did not return explicit tags.", kind, id)
}

func readSourceTags(ctx context.Context, state *types.Map, remote map[string]string, kind, id string, diags *diag.Diagnostics) {
	if state.IsNull() {
		return
	}
	if remote == nil {
		diags.AddAttributeWarning(path.Root("tags"), "Tags unavailable", tagReadError(kind, id))
		return
	}
	tags, d := types.MapValueFrom(ctx, types.StringType, remote)
	diags.Append(d...)
	*state = tags
}

func checkTagPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse, prior types.Map, kind, id string, read func(context.Context, string) (map[string]string, error)) {
	unavailable, d := req.Private.GetKey(ctx, tagsUnavailableKey)
	resp.Diagnostics.Append(d...)
	if len(unavailable) != 0 {
		resp.Diagnostics.AddAttributeError(path.Root("tags"), "Tags unavailable", tagReadError(kind, id))
		return
	}
	if prior.IsNull() {
		// Imports and unmanaged resources deliberately keep null tags in state.
		readTagsForWrite(ctx, kind, id, read, &resp.Diagnostics)
	}
}

func readTagsForWrite(ctx context.Context, kind, id string, read func(context.Context, string) (map[string]string, error), diags *diag.Diagnostics) map[string]string {
	remote, err := read(ctx, id)
	if err != nil {
		diags.AddError(userError("reading "+kind+" tags", err))
	} else if remote == nil {
		diags.AddAttributeError(path.Root("tags"), "Tags unavailable", tagReadError(kind, id))
	}
	return remote
}

func tagPatch(ctx context.Context, desired types.Map, prior *types.Map, kind, id string, read func(context.Context, string) (map[string]string, error), diags *diag.Diagnostics) *map[string]string {
	values := tagValues(ctx, desired, diags)
	if diags.HasError() {
		return nil
	}
	remote := readTagsForWrite(ctx, kind, id, read, diags)
	if diags.HasError() {
		return nil
	}
	// Recovery must use the observed map even on the first write after import.
	observed, d := types.MapValueFrom(ctx, types.StringType, remote)
	diags.Append(d...)
	*prior = observed
	if maps.Equal(values, remote) {
		return nil
	}
	return &values
}

func confirmTags(kind, id string, desired types.Map, remote map[string]string, diags *diag.Diagnostics) {
	if !desired.IsNull() && remote == nil && !diags.HasError() {
		diags.AddAttributeError(path.Root("tags"), "Tags unavailable", tagReadError(kind, id))
	}
}
