package rules_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/internal/values"
	"github.com/susesamu/rancher-chart-context/rules"
)

// fixtureNames lists all fixtures, e.g. "rancher-monitoring" and "rancher-monitoring@107".
func fixtureNames(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "testdata", "charts", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures found (run make fixtures): %v", err)
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = strings.TrimSuffix(filepath.Base(f), ".json")
	}
	return names
}

// Invariants that hold for every supported chart version.
func TestDefaultRulesOnEveryFixture(t *testing.T) {
	f := downstreamRKE2()
	f.Cluster.WindowsWorkers = 1
	f.Cluster.PrivateRegistryURL = "cluster-registry.example.com"

	for _, name := range fixtureNames(t) {
		t.Run(name, func(t *testing.T) {
			chart := loadChart(t, name)
			f := f
			if chart.Annotation(cc.AnnotationScope) == "management" { // e.g. rancher-backup
				f.Cluster.ID, f.Cluster.IsLocal = "local", true
			}
			target := cc.Target{Namespace: "default", ReleaseName: chart.Name}
			for _, op := range []cc.Operation{cc.Install, cc.Upgrade} {
				// The upgrade targets the release where the install placed it.
				in := cc.Input{Operation: op, Facts: f, Chart: chart, Namespace: target.Namespace, ReleaseName: target.ReleaseName}
				res := resolve(t, in)
				target = res.Target
				if res.Blocked() {
					t.Fatalf("%s blocked: %+v", op, res.Diagnostics)
				}
				// Validations may warn (same facts for every line); other rules must not.
				for _, d := range res.Diagnostics {
					if d.Severity == cc.SeverityWarning && !validationRules[d.RuleID] {
						t.Errorf("%s: unexpected warning %+v", op, d)
					}
				}

				wantValue(t, res.Values, rules.PathClusterID, f.Cluster.ID)
				wantValue(t, res.Values, rules.PathURL, "https://rancher.example.com")
				wantValue(t, res.Values, rules.PathWindowsEnabled, true)

				declares := hasPath(chart.Values, rules.PathRegistry) || hasPath(chart.Values, rules.PathCattleRegistry)
				if declares {
					wantValue(t, res.Values, rules.PathCattleRegistry, "cluster-registry.example.com")
				} else {
					wantAbsent(t, res.Values, rules.PathCattleRegistry)
				}

				// A full pasted values.yaml gives the same result as sending nothing.
				in.UserValues = chart.Values
				pasted := resolve(t, in)
				for _, inj := range res.Injections {
					got, _ := get(t, pasted.Values, inj.Path)
					if !reflect.DeepEqual(got, inj.Value) {
						t.Errorf("%s with pasted values.yaml: %s = %v, want %v", op, inj.Path, got, inj.Value)
					}
				}

				// Idempotent.
				in.UserValues = res.Values
				again := resolve(t, in)
				if !reflect.DeepEqual(again.Values, res.Values) {
					t.Errorf("%s: not idempotent", op)
				}
			}
		})
	}
}

var validationRules = map[string]bool{
	"deps.requires-gvr": true, "os.permits": true, "version.rancher": true, "version.kube": true,
	"scope": true, "resources": true, "managed": true,
}

func hasPath(m map[string]any, path string) bool {
	return values.Has(m, values.MustParsePath(path))
}
