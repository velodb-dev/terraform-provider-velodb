package provider

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccWarehouseRetainsIDAfterCreateReadTimeout(t *testing.T) {
	var creates, reads atomic.Int32
	var deleted atomic.Bool
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/v1/warehouses":
			creates.Add(1)
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{"warehouseId": "w-created"}})
		case req.Method == http.MethodGet && req.URL.Path == "/v1/warehouses/w-created" && !deleted.Load():
			// The first GET observes Running. The proxy times out the final GET.
			if reads.Add(1) == 2 {
				w.WriteHeader(http.StatusGatewayTimeout)
				writeJSONResponse(t, w, map[string]any{"message": "read timed out", "requestId": "read-timeout"})
				return
			}
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{
				"warehouseId": "w-created", "name": "analytics", "status": "Running", "deploymentMode": "SaaS",
				"cloudProvider": "aws", "region": "us-east-1",
			}})
		case req.Method == http.MethodGet && req.URL.Path == "/v1/warehouses/w-created/clusters":
			writeJSONResponse(t, w, map[string]any{"success": true, "total": 1, "data": []map[string]any{
				{"warehouseId": "w-created", "clusterId": "c-created", "clusterType": "COMPUTE"},
			}})
		case req.Method == http.MethodGet && req.URL.Path == "/v1/warehouses/w-created/clusters/c-created":
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{
				"warehouseId": "w-created", "clusterId": "c-created", "clusterType": "COMPUTE", "status": "Running",
				"billingSummary": map[string]int{"totalCpu": 4, "totalDiskSizeGb": 100},
			}})
		case req.Method == http.MethodDelete && req.URL.Path == "/v1/warehouses/w-created":
			deleted.Store(true)
			writeJSONResponse(t, w, map[string]any{"success": true})
		case req.Method == http.MethodGet && deleted.Load() && (req.URL.Path == "/v1/warehouses/w-created" || req.URL.Path == "/v1/warehouses"):
			w.WriteHeader(http.StatusNotFound)
			writeJSONResponse(t, w, map[string]any{"code": "WarehouseNotFound", "message": "warehouse deleted"})
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer ts.Close()

	config := testProviderConfig(ts) + `
resource "velodb_warehouse" "test" {
  name            = "analytics"
  deployment_mode = "SaaS"
  cloud_provider  = "aws"
  region          = "us-east-1"
  admin_password  = "TestOnlyPass123!"

  initial_cluster {
    zone         = "us-east-1a"
    compute_vcpu = 4
    cache_gb     = 100
  }
}`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(ts),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("velodb_warehouse.test", "id", "w-created"),
					resource.TestCheckResourceAttr("velodb_warehouse.test", "status", "Running"),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
	if creates.Load() != 1 || reads.Load() < 3 {
		t.Fatalf("expected one create and successful refresh after the timed-out read, got %d creates and %d reads", creates.Load(), reads.Load())
	}
}
