package resource

import (
	"errors"
	"fmt"
	"net"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

// userError extracts a user-friendly message from an API or network error.
func userError(action string, err error) (string, string) {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return fmt.Sprintf("Error %s", action), apiErr.UserMessage()
	}

	var netErr *net.OpError
	if errors.As(err, &netErr) {
		return fmt.Sprintf("Error %s", action),
			fmt.Sprintf("Cannot reach the VeloDB API: %v\n\nVerify your host configuration is correct and the API is reachable.", netErr)
	}

	return fmt.Sprintf("Error %s", action), err.Error() + "\n\nFix the configuration and re-run terraform apply."
}

// knownStatePlan converts unobserved values to null before an acknowledged
// create is saved in a response. Terraform state cannot contain unknowns.
func knownStatePlan(plan tfsdk.Plan) (tfsdk.Plan, error) {
	var err error
	plan.Raw, err = tftypes.Transform(plan.Raw, func(_ *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsKnown() {
			return tftypes.NewValue(value.Type(), nil), nil
		}
		return value, nil
	})
	return plan, err
}
