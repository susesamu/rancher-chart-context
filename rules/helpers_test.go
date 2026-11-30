package rules_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/internal/values"
	"github.com/susesamu/rancher-chart-context/rules"
)

// loadChart reads a fixture produced by scripts/refresh-fixtures.py.
func loadChart(t *testing.T, name string) cc.Chart {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "testdata", "charts", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Name        string            `json:"name"`
		Version     string            `json:"version"`
		KubeVersion string            `json:"kubeVersion"`
		Annotations map[string]string `json:"annotations"`
		Values      map[string]any    `json:"values"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return cc.Chart{
		Name: f.Name, Version: f.Version, KubeVersion: f.KubeVersion, Annotations: f.Annotations, Values: f.Values,
		Repo: cc.RepoRef{Name: "rancher-charts", Type: "cluster", IsRancherRepo: true},
	}
}

// downstreamRKE2 is a typical downstream cluster with every fact populated.
func downstreamRKE2() cc.Facts {
	return cc.Facts{
		Rancher: cc.RancherFacts{
			ServerURL:             "https://rancher.example.com",
			Version:               "v2.14.1",
			SystemDefaultRegistry: "global-registry.example.com",
		},
		Cluster: cc.ClusterFacts{
			ID:                "c-m-abc12",
			DisplayName:       "prod-east",
			Type:              cc.ClusterTypeRKE2,
			KubernetesVersion: "v1.34.2+rke2r1",
			LinuxWorkers:      3,
			SystemProjectID:   "p-sys01",
		},
	}
}

func resolve(t *testing.T, in cc.Input) cc.Result {
	t.Helper()
	if in.Operation == "" {
		in.Operation = cc.Install
	}
	res, err := cc.NewEngine(rules.Default(rules.Options{})...).Resolve(in)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	return res
}

func get(t *testing.T, m map[string]any, path string) (any, bool) {
	t.Helper()
	return values.Get(m, values.MustParsePath(path))
}

func wantValue(t *testing.T, m map[string]any, path string, want any) {
	t.Helper()
	got, ok := get(t, m, path)
	if !ok {
		t.Errorf("%s: missing, want %#v", path, want)
		return
	}
	if !values.Equal(got, want) {
		t.Errorf("%s = %#v, want %#v", path, got, want)
	}
}

func wantAbsent(t *testing.T, m map[string]any, path string) {
	t.Helper()
	if v, ok := get(t, m, path); ok {
		t.Errorf("%s = %#v, want absent", path, v)
	}
}

func injection(res cc.Result, path string) (cc.Injection, bool) {
	for _, i := range res.Injections {
		if i.Path == path {
			return i, true
		}
	}
	return cc.Injection{}, false
}

func hasDiag(res cc.Result, sev cc.Severity, ruleID string) bool {
	for _, d := range res.Diagnostics {
		if d.Severity == sev && d.RuleID == ruleID {
			return true
		}
	}
	return false
}

func rulesDefault() []cc.Rule { return rules.Default(rules.Options{}) }
