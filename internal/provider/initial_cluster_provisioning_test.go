package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccInitialClusterReadFailureAndCapacityDrift(t *testing.T) {
	server := mockAPIServer(t)
	defer server.Close()
	original := server.Config.Handler
	var mu sync.Mutex
	reads, creates, writes := 0, 0, 0
	cpu, cache := 8, 200
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/v1/warehouses" && r.Method == http.MethodPost {
			creates++
		}
		if r.URL.Path == "/v1/warehouses/WH-MOCK-001/clusters/CL-MOCK-001" {
			if r.Method == http.MethodGet {
				reads++
				if reads == 1 {
					w.WriteHeader(403)
					writeJSONResponse(t, w, map[string]any{"code": "Forbidden", "message": "post-create observation denied"})
					return
				}
				writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{"clusterId": "CL-MOCK-001", "warehouseId": "WH-MOCK-001", "clusterType": "COMPUTE", "status": "Running", "billingSummary": map[string]int{"totalCpu": cpu, "totalDiskSizeGb": cache, "nodeCount": 1}}})
				return
			}
			if r.Method == http.MethodPatch {
				writes++
				var update struct {
					CPU   *int `json:"computeVcpu"`
					Cache *int `json:"cacheGb"`
				}
				if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
					t.Error(err)
				}
				if update.CPU != nil {
					cpu = *update.CPU
				}
				if update.Cache != nil {
					cache = *update.Cache
				}
				writeJSONResponse(t, w, map[string]any{"success": true})
				return
			}
		}
		original.ServeHTTP(w, r)
	})
	config := func(cpu, cache int) string {
		return testProviderConfig(server) + fmt.Sprintf(`
resource "velodb_warehouse" "test" {
 name="mock-warehouse"
 deployment_mode="SaaS"
 cloud_provider="aws"
 region="us-east-1"
 admin_password="TestPass@123"
 initial_cluster {
  zone="us-east-1a"
  compute_vcpu=%d
  cache_gb=%d
 }
}`, cpu, cache)
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(server), Steps: []resource.TestStep{
		// A failed post-create observation leaves the warehouse and cluster IDs usable.
		{Config: config(8, 200), Check: resource.TestCheckResourceAttr("velodb_warehouse.test", "initial_cluster_id", "CL-MOCK-001")},
		// A live cache value that differs from configuration is reconciled on the next apply.
		{PreConfig: func() {
			mu.Lock()
			defer mu.Unlock()
			cache = 100
		}, Config: config(8, 200), PlanOnly: true, ExpectNonEmptyPlan: true},
		{Config: config(8, 200), Check: resource.TestCheckResourceAttr("velodb_warehouse.test", "initial_cluster.0.cache_gb", "200")},
		{Config: config(8, 200), PlanOnly: true},
	}})
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 || writes != 1 {
		t.Fatalf("expected one creation and only the planned resize to match configuration: creates=%d writes=%d", creates, writes)
	}
}

func TestAccInitialClusterPlanWhileCreating(t *testing.T) {
	server := mockAPIServer(t)
	defer server.Close()
	original := server.Config.Handler
	var mu sync.Mutex
	status, capacityPresent := "Creating", false
	creates, writes := 0, 0
	setCluster := func(next string, ready bool) func() {
		return func() {
			mu.Lock()
			defer mu.Unlock()
			status, capacityPresent = next, ready
		}
	}
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/v1/warehouses" && r.Method == http.MethodPost {
			creates++
		}
		if r.URL.Path == "/v1/warehouses/WH-MOCK-001/clusters/CL-MOCK-001" {
			if r.Method == http.MethodGet {
				data := map[string]any{
					"clusterId": "CL-MOCK-001", "warehouseId": "WH-MOCK-001", "clusterType": "COMPUTE",
					"status": status, "capacityModel": "NODE_SPEC", "cacheStorageType": 0,
				}
				if capacityPresent {
					data["nodeVcpu"], data["nodeCount"], data["nodeCache"] = 4, 1, 100
				}
				writeJSONResponse(t, w, map[string]any{"success": true, "data": data})
				return
			}
			if r.Method == http.MethodPatch {
				writes++
				t.Error("waiting for capacity must not resize the cluster")
			}
		}
		original.ServeHTTP(w, r)
	})
	config := func(nodes int) string {
		return testProviderConfig(server) + fmt.Sprintf(`
resource "velodb_warehouse" "test" {
  name            = "mock-warehouse"
  deployment_mode = "SaaS"
  cloud_provider  = "aws"
  region          = "us-east-1"
  admin_password  = "TestPass@123"

  initial_cluster {
    zone               = "us-east-1a"
    cache_storage_type = 0
    node_vcpu          = 4
    node_count         = %d
    node_cache         = 100
  }
}`, nodes)
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(server), Steps: []resource.TestStep{
		{Config: config(1)},
		{Config: config(1), PlanOnly: true},
		{Config: config(2), PlanOnly: true, ExpectError: regexp.MustCompile("Initial cluster capacity change deferred")},
		{PreConfig: setCluster("Running", false), Config: config(1), PlanOnly: true, ExpectError: regexp.MustCompile("Node capacity API unavailable")},
		{PreConfig: setCluster("Running", true), Config: config(1), PlanOnly: true},
	}})
	mu.Lock()
	defer mu.Unlock()
	if creates != 1 || writes != 0 {
		t.Fatalf("expected exactly one create and no capacity writes, got %d creates and %d capacity writes", creates, writes)
	}
}
