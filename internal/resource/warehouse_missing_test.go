package resource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/velodb-dev/terraform-provider-velodb/internal/client"
)

func TestWarehouseReadMissingResource(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if status == http.StatusNotFound && req.Method == http.MethodGet && req.URL.Path == "/v1/warehouses" {
					if _, err := w.Write([]byte(`{"success":true,"data":[],"total":0}`)); err != nil {
						t.Error(err)
					}
					return
				}
				if req.Method != http.MethodGet || req.URL.Path != "/v1/warehouses/w-deleted" {
					t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
				}
				w.WriteHeader(status)
				if _, err := w.Write([]byte(`{"message":"warehouse unavailable"}`)); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()

			ctx := context.Background()
			state := warehouseIdentityTestState(t)
			if diags := state.SetAttribute(ctx, path.Root("id"), "w-deleted"); diags.HasError() {
				t.Fatal(diags)
			}
			r := &WarehouseResource{client: client.NewFormationClient(strings.TrimPrefix(server.URL, "http://"), "test", 0, time.Second)}
			response := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &response)

			missing := status == http.StatusNotFound
			if response.Diagnostics.HasError() == missing {
				t.Fatalf("unexpected diagnostics for HTTP %d: %v", status, response.Diagnostics)
			}
			if response.State.Raw.IsNull() != missing {
				t.Fatalf("only a missing warehouse should be removed from state: HTTP %d, state=%v", status, response.State.Raw)
			}
			if !missing && !response.State.Raw.Equal(state.Raw) {
				t.Fatal("failed refresh must preserve the prior warehouse state")
			}
		})
	}
}
