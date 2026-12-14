package resource

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestValidateEncryptionKeyUses(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		tde, ebs                types.Bool
		allowUnknown, wantError bool
	}{
		{name: "unknown TDE use can resolve during apply", tde: types.BoolUnknown(), allowUnknown: true},
		{name: "unknown EBS use can resolve during apply", ebs: types.BoolUnknown(), allowUnknown: true},
		{name: "unresolved TDE use cannot be sent", tde: types.BoolUnknown(), wantError: true},
		{name: "resolved false is rejected", tde: types.BoolValue(false), wantError: true},
		{name: "resolved true is accepted", tde: types.BoolValue(true)},
		{name: "an EBS-only key is accepted", ebs: types.BoolValue(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var diagnostics diag.Diagnostics
			validateEncryptionKeyUses(tc.tde, tc.ebs, tc.allowUnknown, &diagnostics)
			if diagnostics.HasError() != tc.wantError {
				t.Fatalf("unexpected usage validation: %v", diagnostics)
			}
		})
	}
}
