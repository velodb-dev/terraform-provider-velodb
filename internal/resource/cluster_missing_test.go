package resource

import (
	"context"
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

func TestClusterReadMissingResource(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != http.MethodGet || req.URL.Path != "/v1/warehouses/w-test/clusters/c-old" {
					t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				http.Error(w, `{"message":"cluster unavailable"}`, status)
			}))
			defer server.Close()

			ctx := context.Background()
			r := &ClusterResource{client: client.NewFormationClient(strings.TrimPrefix(server.URL, "http://"), "test", 0, time.Second)}
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			object := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
			attributes := make(map[string]tftypes.Value, len(object.AttributeTypes))
			for name, attrType := range object.AttributeTypes {
				attributes[name] = tftypes.NewValue(attrType, nil)
			}
			attributes["id"] = tftypes.NewValue(tftypes.String, "c-old")
			attributes["warehouse_id"] = tftypes.NewValue(tftypes.String, "w-test")
			state := tfsdk.State{Schema: schema.Schema, Raw: tftypes.NewValue(object, attributes)}
			response := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &response)

			if status == http.StatusNotFound {
				if response.Diagnostics.HasError() || !response.State.Raw.IsNull() {
					t.Fatalf("404 must remove cluster state without an error: %v", response.Diagnostics)
				}
			} else if !response.Diagnostics.HasError() || !response.State.Raw.Equal(state.Raw) {
				t.Fatalf("403 must return an error and preserve cluster state: %v", response.Diagnostics)
			}
		})
	}
}
