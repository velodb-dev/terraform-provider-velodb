package resource

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

func TestClusterDeleteConflictRetainsStateAndExplainsRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, message, code, advice string
		status                      int
	}{
		{"bound member", "Physical cluster that have been associated with virtual cluster can't be deleted", "OperationConflict",
			"Keep or restore the physical cluster declaration. Update the virtual-cluster pair to detach the cluster, then delete the physical cluster in a later apply.", http.StatusConflict},
		{"bound member escaped apostrophe", "Physical cluster that have been associated with virtual cluster can''t be deleted", "OperationConflict",
			"Keep or restore the physical cluster declaration. Update the virtual-cluster pair to detach the cluster, then delete the physical cluster in a later apply.", http.StatusConflict},
		{"unfinished operation", "The cluster has unfinished operations. Please try again later", "OperationConflict",
			"Check the cluster's active task in Operation History. Retry deletion after the task completes.", http.StatusConflict},
		{"other conflict", "The cluster cannot be deleted.", "OperationConflict", "", http.StatusConflict},
		{"denied", "Permission denied.", "AccessForbidden", "Permission denied — check that your API key has the required permissions.", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				calls++
				if req.Method != http.MethodDelete || req.URL.Path != "/v1/warehouses/w-test/clusters/c-old" {
					t.Errorf("unexpected mutation or poll: %s %s", req.Method, req.URL.Path)
				}
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{"code": tc.code, "message": tc.message, "requestId": "request-test"})
			}))
			defer ts.Close()
			ctx := context.Background()
			r := &ClusterResource{client: client.NewFormationClient(strings.TrimPrefix(ts.URL, "http://"), "key", 0, time.Second)}
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			ty := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
			values := map[string]tftypes.Value{}
			for name, attrType := range ty.AttributeTypes {
				values[name] = tftypes.NewValue(attrType, nil)
			}
			values["id"] = tftypes.NewValue(tftypes.String, "c-old")
			values["warehouse_id"] = tftypes.NewValue(tftypes.String, "w-test")
			state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(ty, values)}
			resp := resource.DeleteResponse{State: state}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
			if !resp.Diagnostics.HasError() || !resp.State.Raw.Equal(state.Raw) || calls != 1 {
				t.Fatalf("failed delete must retain state without additional operations: %v, calls=%d", resp.Diagnostics, calls)
			}
			want := (&client.APIError{StatusCode: tc.status, Code: tc.code, Message: tc.message, RequestID: "request-test"}).Error()
			if tc.advice != "" {
				want += "\n\n" + tc.advice
			}
			if got := resp.Diagnostics[0].Detail(); got != want {
				t.Fatalf("delete diagnostic = %q, want %q", got, want)
			}
		})
	}
}
