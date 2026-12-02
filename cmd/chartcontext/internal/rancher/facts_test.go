package rancher

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/url"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/testutil"
)

type bearer struct{ rt http.RoundTripper }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+testutil.Token)
	return b.rt.RoundTrip(r)
}

func client(t *testing.T, r *testutil.Rancher) *Client {
	t.Helper()
	base, _ := url.Parse(r.URL)
	tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
	return New(base, &http.Client{Transport: bearer{tr}})
}

func TestFactsOwner(t *testing.T) {
	r := testutil.NewRancher(t)
	f, warnings, err := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	c := f.Cluster
	if f.Rancher.ServerURL != "https://rancher.example.com" || f.Rancher.Version != "v2.14.1" {
		t.Errorf("rancher facts = %+v (server-version must fall back to its default)", f.Rancher)
	}
	if c.ID != testutil.ClusterID || c.DisplayName != "prod-east" || c.Type != cc.ClusterTypeRKE2 ||
		c.KubernetesVersion != "v1.34.2+rke2r1" || c.LinuxWorkers != 3 || c.SystemProjectID != "p-sys01" {
		t.Errorf("cluster facts = %+v", c)
	}
	if c.PrivateRegistryURL != "registry.example.com" {
		t.Errorf("registry from the provisioning cluster = %q", c.PrivateRegistryURL)
	}
	if c.AvailableCPUCores == nil || *c.AvailableCPUCores != 5.5 {
		t.Errorf("cpu = %v, want 8 - 2.5", c.AvailableCPUCores)
	}
	if c.AvailableMemoryBytes == nil || *c.AvailableMemoryBytes != 12*(1<<30) {
		t.Errorf("memory = %v, want 12Gi", c.AvailableMemoryBytes)
	}
}

// Older Rancher versions may answer 403 instead: same outcome.
func TestFactsMemberWithoutProjects(t *testing.T) {
	r := testutil.NewRancher(t)
	r.Forbidden["/v1/management.cattle.io.projects/"+testutil.ClusterID] = true
	f, warnings, err := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if f.Cluster.SystemProjectID != "" || len(warnings) != 1 || !strings.Contains(warnings[0], "System project") {
		t.Errorf("facts %+v, warnings %v", f.Cluster, warnings)
	}
}

func TestFactsImportedClusterRegistry(t *testing.T) {
	r := testutil.NewRancher(t)
	mc := r.Objects["/v1/management.cattle.io.clusters/"+testutil.ClusterID].(map[string]any)
	mc["spec"].(map[string]any)["importedConfig"] = map[string]any{"privateRegistryURL": "imported.example.com"}
	f, _, err := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if err != nil {
		t.Fatal(err)
	}
	if f.Cluster.PrivateRegistryURL != "imported.example.com" {
		t.Errorf("registry = %q", f.Cluster.PrivateRegistryURL)
	}
	for _, p := range r.Seen {
		if strings.Contains(p, "provisioning.cattle.io") {
			t.Error("provisioning cluster must not be read when the management cluster has a registry")
		}
	}
}

// Not a provisioning v2 cluster (404), or one whose status points elsewhere: no registry, no warning.
func TestFactsNoProvisioningCluster(t *testing.T) {
	r := testutil.NewRancher(t)
	delete(r.Objects, "/v1/provisioning.cattle.io.clusters/fleet-default/prod-east")
	f, warnings, err := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if err != nil || f.Cluster.PrivateRegistryURL != "" || len(warnings) != 0 {
		t.Errorf("registry %q, warnings %v, err %v", f.Cluster.PrivateRegistryURL, warnings, err)
	}

	r = testutil.NewRancher(t)
	pc := r.Objects["/v1/provisioning.cattle.io.clusters/fleet-default/prod-east"].(map[string]any)
	pc["status"] = map[string]any{"clusterName": "c-m-other"}
	f, _, _ = client(t, r).Facts(context.Background(), testutil.ClusterID)
	if f.Cluster.PrivateRegistryURL != "" {
		t.Errorf("registry from another cluster's provisioning object: %q", f.Cluster.PrivateRegistryURL)
	}
}

func TestFactsMachineGlobalConfigWins(t *testing.T) {
	r := testutil.NewRancher(t)
	pc := r.Objects["/v1/provisioning.cattle.io.clusters/fleet-default/prod-east"].(map[string]any)
	pc["spec"].(map[string]any)["rkeConfig"].(map[string]any)["machineGlobalConfig"] = map[string]any{"system-default-registry": "global-config.example.com"}
	f, _, _ := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if f.Cluster.PrivateRegistryURL != "global-config.example.com" {
		t.Errorf("registry = %q", f.Cluster.PrivateRegistryURL)
	}
}

func TestFactsClusterUnreadableIsFatal(t *testing.T) {
	r := testutil.NewRancher(t)
	r.Forbidden["/v1/management.cattle.io.clusters/"+testutil.ClusterID] = true
	if _, _, err := client(t, r).Facts(context.Background(), testutil.ClusterID); err == nil || !IsForbidden(err) {
		t.Errorf("want a forbidden error, got %v", err)
	}
}

func TestAvailable(t *testing.T) {
	for _, tc := range []struct {
		alloc, req string
		want       *float64
	}{
		{"4", "1500m", ptr(2.5)},
		{"4", "", ptr(4)},
		{"2", "3", ptr(0)}, // floored at 0
		{"0", "1", nil},
		{"", "1", nil},
	} {
		got := available(tc.alloc, tc.req)
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("available(%q, %q) = %v, want %v", tc.alloc, tc.req, deref(got), deref(tc.want))
		}
	}
}

func ptr(f float64) *float64 { return &f }

func deref(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

// What a live Rancher returns to a cluster member: 200 with the projects it may see (none).
func TestFactsMemberSeesNoProjects(t *testing.T) {
	r := testutil.NewRancher(t)
	r.Objects["/v1/management.cattle.io.projects/"+testutil.ClusterID] = map[string]any{"data": []any{}}
	f, warnings, err := client(t, r).Facts(context.Background(), testutil.ClusterID)
	if err != nil || f.Cluster.SystemProjectID != "" || len(warnings) != 1 || !strings.Contains(warnings[0], "needs cluster owner") {
		t.Errorf("id %q, warnings %v, err %v", f.Cluster.SystemProjectID, warnings, err)
	}
}
