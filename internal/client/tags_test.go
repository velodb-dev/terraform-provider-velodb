package client

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestSourceTagWrites(t *testing.T) {
	name := "analytics"
	empty := map[string]string{}
	tags := map[string]string{"team": "data"}
	for _, tc := range []struct {
		name       string
		createTags map[string]string
		patchTags  *map[string]string
		wantCreate string
		wantPatch  string
	}{
		{name: "omitted"},
		{name: "clear", createTags: empty, patchTags: &empty, wantPatch: `{}`},
		{name: "replace", createTags: tags, patchTags: &tags, wantCreate: `{"team":"data"}`, wantPatch: `{"team":"data"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, mux := newTestServer(t)
			defer ts.Close()
			client := newTestClient(t, ts)
			check := func(w http.ResponseWriter, r *http.Request, want string) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request: %v", err)
					return
				}
				if got := string(body["tags"]); got != want {
					t.Errorf("%s %s tags = %q, want %q", r.Method, r.URL.Path, got, want)
				}
				jsonResponse(t, w, http.StatusOK, APIResponse[struct{}]{Success: true})
			}
			for _, path := range []string{"/v1/warehouses", "/v1/warehouses/wh/clusters"} {
				mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
					check(w, r, tc.wantCreate)
				})
			}
			for _, path := range []string{"/v1/warehouses/wh", "/v1/warehouses/wh/clusters/cl"} {
				mux.HandleFunc("PATCH "+path, func(w http.ResponseWriter, r *http.Request) {
					check(w, r, tc.wantPatch)
				})
			}

			ctx := context.Background()
			if _, err := client.CreateWarehouse(ctx, &CreateWarehouseRequest{Name: name, DeploymentMode: "BYOC", Tags: tc.createTags}); err != nil {
				t.Fatal(err)
			}
			if _, err := client.CreateCluster(ctx, "wh", &CreateClusterRequest{Name: name, ClusterType: "COMPUTE", Tags: tc.createTags}); err != nil {
				t.Fatal(err)
			}
			if err := client.UpdateWarehouse(ctx, "wh", &UpdateWarehouseRequest{Name: &name, Tags: tc.patchTags}); err != nil {
				t.Fatal(err)
			}
			if err := client.UpdateCluster(ctx, "wh", "cl", &UpdateClusterRequest{Name: &name, Tags: tc.patchTags}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSourceTagReadback(t *testing.T) {
	for _, tc := range []struct {
		name string
		tags json.RawMessage
		want map[string]string
	}{
		{name: "omitted"},
		{name: "null", tags: json.RawMessage(`null`)},
		{name: "empty", tags: json.RawMessage(`{}`), want: map[string]string{}},
		{name: "populated", tags: json.RawMessage(`{"team":"data"}`), want: map[string]string{"team": "data"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts, mux := newTestServer(t)
			defer ts.Close()
			client := newTestClient(t, ts)
			data := map[string]any{"warehouseId": "wh", "clusterId": "cl"}
			if tc.tags != nil {
				data["tags"] = tc.tags
			}
			detail := func(w http.ResponseWriter, r *http.Request) {
				jsonResponse(t, w, http.StatusOK, APIResponse[map[string]any]{Success: true, Data: data})
			}
			mux.HandleFunc("GET /v1/warehouses/wh", detail)
			mux.HandleFunc("GET /v1/warehouses/wh/clusters/cl", detail)
			ctx := context.Background()
			wh, err := client.GetWarehouse(ctx, "wh")
			if err != nil {
				t.Fatal(err)
			}
			cl, err := client.GetCluster(ctx, "wh", "cl")
			if err != nil {
				t.Fatal(err)
			}
			for resource, got := range map[string]map[string]string{"warehouse": wh.Tags, "cluster": cl.Tags} {
				if (got == nil) != (tc.want == nil) || !maps.Equal(got, tc.want) {
					t.Errorf("%s tags = %#v, want %#v", resource, got, tc.want)
				}
			}
		})
	}
}

func TestRejectedTagWritesAreNotRetriedWithoutTags(t *testing.T) {
	ts, mux := newTestServer(t)
	defer ts.Close()
	client := newTestClient(t, ts)
	var calls atomic.Int32
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		jsonResponse(t, w, http.StatusForbidden, APIResponse[struct{}]{Code: "InsufficientScope"})
	})
	ctx := context.Background()
	tags := map[string]string{"team": "data"}
	if err := client.UpdateWarehouse(ctx, "wh", &UpdateWarehouseRequest{Tags: &tags}); err == nil {
		t.Error("expected warehouse tag rejection")
	}
	if err := client.UpdateCluster(ctx, "wh", "cl", &UpdateClusterRequest{Tags: &tags}); err == nil {
		t.Error("expected cluster tag rejection")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("got %d calls, want one per rejected write", got)
	}
}
