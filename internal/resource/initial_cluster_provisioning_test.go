package resource

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

func TestWarehouseCreateClusterObservationFailure(t *testing.T) {
	for _, scenario := range []string{"forbidden", "unavailable", "cluster failed", "warehouse failed"} {
		t.Run(scenario, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				switch {
				case req.Method == http.MethodPost:
					_, _ = w.Write([]byte(`{"success":true,"data":{"warehouseId":"w"}}`))
				case strings.HasSuffix(req.URL.Path, "/clusters"):
					_, _ = w.Write([]byte(`{"success":true,"total":1,"data":[{"clusterId":"c","warehouseId":"w","clusterType":"COMPUTE"}]}`))
				case strings.Contains(req.URL.Path, "/clusters/"):
					if scenario == "cluster failed" {
						_, _ = w.Write([]byte(`{"success":true,"data":{"clusterId":"c","warehouseId":"w","clusterType":"COMPUTE","status":"CreateFailed"}}`))
						return
					}
					status := 403
					if scenario == "unavailable" {
						status = 503
					}
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"code":"Forbidden","message":"capacity read denied","requestId":"read-request"}`))
				default:
					status := "Running"
					if scenario == "warehouse failed" {
						status = "CreateFailed"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"warehouseId": "w", "status": status}})
				}
			}))
			defer server.Close()
			ctx := context.Background()
			state := warehouseIdentityTestState(t)
			plan := tfsdk.Plan(state)
			for key, value := range map[string]any{"name": "analytics", "deployment_mode": "SaaS", "cloud_provider": "aws", "region": "us-east-1", "admin_password": "TestPass@123", "initial_cluster": initialClusterListForTest(types.Int64Null())} {
				if d := plan.SetAttribute(ctx, path.Root(key), value); d.HasError() {
					t.Fatal(d)
				}
			}
			r := &WarehouseResource{client: client.NewFormationClient(strings.TrimPrefix(server.URL, "http://"), "key", 0, time.Second)}
			response := resource.CreateResponse{State: state}
			r.Create(ctx, resource.CreateRequest{Plan: plan}, &response)
			var got WarehouseResourceModel
			if d := response.State.Get(ctx, &got); d.HasError() {
				t.Fatal(d)
			}
			failed := strings.Contains(scenario, "failed")
			if response.Diagnostics.HasError() != failed || got.ID.ValueString() != "w" || got.InitialClusterID.ValueString() != "c" {
				t.Fatalf("incorrect create outcome: %v state=%+v", response.Diagnostics, got)
			}
			if !failed && (len(response.Diagnostics.Warnings()) == 0 || !strings.Contains(response.Diagnostics.Warnings()[0].Detail(), "read-request")) {
				t.Fatalf("missing actionable warning: %v", response.Diagnostics)
			}
		})
	}
}
