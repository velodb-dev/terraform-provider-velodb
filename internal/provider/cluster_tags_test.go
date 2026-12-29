package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

func TestAccClusterTags(t *testing.T) {
	t.Run("create", func(t *testing.T) { testClusterTags(t, false) })
	t.Run("import", func(t *testing.T) { testClusterTags(t, true) })
}

func testClusterTags(t *testing.T, importing bool) {
	var mu sync.Mutex
	var writes []string
	tags := map[string]string{"team": "data"}
	warehouseTags := map[string]string{"team": "data"}
	rejectTags := importing
	name := "analytics"
	rejectRename := true
	deleted := false
	const cluster = "/v1/warehouses/w/clusters/original"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/warehouses/w":
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{
				"warehouseId": "w", "deploymentMode": "BYOC", "tags": warehouseTags,
				"name": "analytics", "status": "Running", "cloudProvider": "aws", "region": "us-east-1",
			}})
		case "PATCH /v1/warehouses/w":
			var req client.UpdateWarehouseRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Tags == nil {
				t.Errorf("unexpected warehouse PATCH: %v, %v", req, err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			warehouseTags = *req.Tags
			writes = append(writes, "warehouse:"+warehouseTags["team"])
			writeJSONResponse(t, w, map[string]any{"success": true})
		case "DELETE /v1/warehouses/w":
			w.WriteHeader(http.StatusNotFound)
		case "POST /v1/warehouses/w/clusters":
			if importing {
				t.Error("import must not create a cluster")
			}
			var req client.CreateClusterRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			tags = req.Tags
			writes = append(writes, "create")
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]string{"clusterId": "original"}})
		case "GET " + cluster:
			if deleted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			writeJSONResponse(t, w, map[string]any{"success": true, "data": map[string]any{
				"warehouseId": "w", "clusterId": "original", "clusterType": "COMPUTE", "name": name,
				"status": "Running", "computeVcpu": 4, "cacheGb": 100, "tags": tags,
			}})
		case "PATCH " + cluster:
			var body json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			writes = append(writes, string(body))
			var req client.UpdateClusterRequest
			if err := json.Unmarshal(body, &req); err != nil {
				t.Error(err)
			}
			if req.Tags != nil {
				if rejectTags {
					rejectTags = false
					w.WriteHeader(http.StatusConflict)
					writeJSONResponse(t, w, map[string]any{"code": "OperationConflict", "message": "cluster tags rejected"})
					return
				}
				tags = *req.Tags
			}
			if req.Name != nil {
				if rejectRename {
					rejectRename = false
					w.WriteHeader(http.StatusConflict)
					writeJSONResponse(t, w, map[string]any{"code": "OperationConflict", "message": "rename rejected"})
					return
				}
				name = *req.Name
			}
			writeJSONResponse(t, w, map[string]any{"success": true})
		case "DELETE " + cluster:
			deleted = true
			writeJSONResponse(t, w, map[string]any{"success": true})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer ts.Close()
	const address = "velodb_cluster.test"
	base := testProviderConfig(ts) + `
resource "velodb_cluster" "test" {
  warehouse_id = "w"
  name = "analytics"
  cluster_type = "COMPUTE"
  compute_vcpu = 4
  cache_gb = 100
  tags = { team = "data" }
}
`
	changed := strings.Replace(base, `team = "data"`, `team = "platform"`, 1)
	renamed := strings.Replace(changed, "analytics", "renamed", 1)
	removed := strings.Replace(renamed, `tags = { team = "platform" }`, "", 1)
	steps := []resource.TestStep{
		{Config: base, Check: resource.TestCheckResourceAttr(address, "tags.team", "data")},
		{Config: base, PreConfig: func() {
			mu.Lock()
			defer mu.Unlock()
			tags = map[string]string{"team": "console"}
		}},
		{Config: strings.Replace(base, `{ team = "data" }`, "{}", 1), Check: resource.TestCheckResourceAttr(address, "tags.%", "0")},
		{Config: renamed, ExpectError: regexp.MustCompile("rename rejected")},
		{Config: renamed, Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr(address, "id", "original"),
			resource.TestCheckResourceAttr(address, "tags.team", "platform"),
			resource.TestCheckResourceAttr(address, "name", "renamed"),
		)},
		{Config: renamed, PlanOnly: true},
		{Config: renamed, PreConfig: func() {
			mu.Lock()
			defer mu.Unlock()
			tags = nil
		}, ExpectError: regexp.MustCompile("Tags unavailable")},
		{Config: removed, Check: resource.TestCheckNoResourceAttr(address, "tags.%")},
		{Config: base, ExpectError: regexp.MustCompile("Tags unavailable")},
	}
	want := []string{"create", `{"tags":{"team":"data"}}`, `{"tags":{}}`, `{"tags":{"team":"platform"}}`, `{"name":"renamed"}`, `{"name":"renamed"}`}
	if importing {
		const warehouse = `
resource "velodb_warehouse" "test" {
  name = "analytics"
  deployment_mode = "BYOC"
  cloud_provider = "aws"
  region = "us-east-1"
}
`
		base = strings.Replace(base, `warehouse_id = "w"`, "warehouse_id = velodb_warehouse.test.id", 1) + warehouse
		unmanaged := strings.Replace(base, `tags = { team = "data" }`, "", 1)
		changed = strings.Replace(base, `team = "data"`, `team = "platform"`, 1)
		changed = strings.Replace(changed, `deployment_mode = "BYOC"`, "deployment_mode = \"BYOC\"\n  tags = { team = \"ops\" }", 1)
		steps = []resource.TestStep{
			{
				Config: unmanaged, ResourceName: "velodb_warehouse.test", ImportState: true, ImportStateId: "w",
				ImportStatePersist: true, ImportStateCheck: warehouseImportCheck(map[string]string{"id": "w", "initial_cluster_id": "", "tags.%": ""}),
			},
			{
				Config: unmanaged, ResourceName: address, ImportState: true, ImportStateId: "w/original",
				ImportStatePersist: true,
			},
			{Config: unmanaged, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(address, "id", "original"),
				resource.TestCheckNoResourceAttr(address, "tags.%"),
				resource.TestCheckNoResourceAttr("velodb_warehouse.test", "initial_cluster_id"),
			)},
			{Config: base, Check: resource.TestCheckResourceAttr(address, "tags.team", "data")},
			{Config: unmanaged},
			{Config: changed, ExpectError: regexp.MustCompile("cluster tags rejected")},
			{Config: changed, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("velodb_warehouse.test", "tags.team", "ops"),
				resource.TestCheckResourceAttr(address, "tags.team", "platform"),
			)},
			{Config: changed, PlanOnly: true},
		}
		want = []string{"warehouse:ops", `{"tags":{"team":"platform"}}`, `{"tags":{"team":"platform"}}`}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories(ts),
		Steps:                    steps,
	})
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(writes, want) {
		t.Fatalf("cluster writes = %v, want %v", writes, want)
	}
}
