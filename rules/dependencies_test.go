package rules_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
)

type fakeIndex map[string]*cc.Chart // key "name@version"; version "" = latest

func (f fakeIndex) Find(_ cc.RepoRef, name, version string) (*cc.Chart, error) {
	if name == "broken" {
		return nil, errors.New("index unavailable")
	}
	return f[name+"@"+version], nil
}

func (f fakeIndex) FindProviding(cc.RepoRef, string) (*cc.Chart, error) { return nil, nil }

func TestAutoInstallMatchWithoutIndex(t *testing.T) {
	chart := loadChart(t, "rancher-monitoring") // rancher-monitoring-crd=match
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart})

	if len(res.Dependencies) != 1 {
		t.Fatalf("Dependencies = %+v", res.Dependencies)
	}
	d := res.Dependencies[0]
	if d.Name != "rancher-monitoring-crd" || d.Version != chart.Version || d.ReleaseName != "rancher-monitoring-crd" || d.Resolved {
		t.Errorf("dependency = %+v", d)
	}
	// The CRD chart gets the main chart's resolved global.
	wantValue(t, d.Values, "global.cattle.clusterId", "c-m-abc12")
	wantValue(t, d.Values, "global.cattle.systemDefaultRegistry", "global-registry.example.com")
	if d.RuleID != "deps.auto-install" {
		t.Errorf("RuleID = %q", d.RuleID)
	}
}

func TestAutoInstallWithIndex(t *testing.T) {
	crd := loadChart(t, "rancher-monitoring-crd")
	chart := loadChart(t, "rancher-monitoring")
	idx := fakeIndex{"rancher-monitoring-crd@" + chart.Version: &crd}

	user := map[string]map[string]any{"rancher-monitoring-crd": {
		"someCRDValue": true,
		"global":       map[string]any{"cattle": map[string]any{"clusterId": "stale"}},
	}}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Index: idx, DependencyValues: user})
	d := res.Dependencies[0]
	if !d.Resolved || d.Version != crd.Version || d.ReleaseName != crd.Annotation(cc.AnnotationReleaseName) {
		t.Errorf("dependency = %+v", d)
	}
	wantValue(t, d.Values, "someCRDValue", true)
	wantValue(t, d.Values, "global.cattle.clusterId", "c-m-abc12") // dependency global is replaced

	// input map not mutated
	if user["rancher-monitoring-crd"]["global"].(map[string]any)["cattle"].(map[string]any)["clusterId"] != "stale" {
		t.Error("DependencyValues mutated")
	}
}

func TestAutoInstallEntries(t *testing.T) {
	chart := cc.Chart{Name: "main", Version: "v1.2.0", Annotations: map[string]string{
		cc.AnnotationAutoInstall: " a=match , b , c=2.0.0, d=matching, e=, =bad, f=1=2,",
	}}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart})

	type nv struct{ Name, Version string }
	var got []nv
	for _, d := range res.Dependencies {
		got = append(got, nv{d.Name, d.Version})
	}
	want := []nv{{"a", "v1.2.0"}, {"b", ""}, {"c", "2.0.0"}, {"d", "v1.2.0"}, {"e", "v1.2.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("dependencies = %+v, want %+v", got, want)
	}
	warnings := 0
	for _, d := range res.Diagnostics {
		if d.Severity == cc.SeverityWarning && strings.Contains(d.Message, "malformed") {
			warnings++
		}
	}
	if warnings != 2 {
		t.Errorf("want 2 malformed-entry warnings, got %+v", res.Diagnostics)
	}
	// Every dependency gets a copy of the main chart's global.
	for _, d := range res.Dependencies {
		if _, ok := d.Values["global"]; !ok {
			t.Errorf("%s: expected the main chart's global to be copied", d.Name)
		}
	}
}

func TestAutoInstallMissingAndBrokenIndex(t *testing.T) {
	chart := cc.Chart{Name: "main", Version: "1.0.0", Annotations: map[string]string{cc.AnnotationAutoInstall: "missing=match"}}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Index: fakeIndex{}})
	if len(res.Dependencies) != 0 || !hasDiag(res, cc.SeverityWarning, "deps.auto-install") {
		t.Errorf("deps=%+v diags=%+v", res.Dependencies, res.Diagnostics)
	}

	chart.Annotations[cc.AnnotationAutoInstall] = "broken"
	_, err := cc.NewEngine(rulesDefault()...).Resolve(cc.Input{Operation: cc.Install, Chart: chart, Index: fakeIndex{}})
	if err == nil || !strings.Contains(err.Error(), "deps.auto-install") {
		t.Errorf("index failure must surface as an error naming the rule, got %v", err)
	}
}

type gvrIndex struct {
	fakeIndex
	providers map[string]*cc.Chart
}

func (g gvrIndex) FindProviding(_ cc.RepoRef, gvr string) (*cc.Chart, error) {
	return g.providers[gvr], nil
}

func TestAutoInstallGVR(t *testing.T) {
	provider := &cc.Chart{Name: "cert-manager", Version: "1.15.0", Annotations: map[string]string{cc.AnnotationReleaseName: "cm"}}
	chart := cc.Chart{Name: "main", Version: "1.0.0", Annotations: map[string]string{
		cc.AnnotationAutoInstallGVR: "cert-manager.io.certificate/v1",
		cc.AnnotationAutoInstall:    "main-crd=match",
	}}
	idx := gvrIndex{fakeIndex: fakeIndex{"main-crd@1.0.0": {Name: "main-crd", Version: "1.0.0"}},
		providers: map[string]*cc.Chart{"cert-manager.io.certificate/v1": provider}}

	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Index: idx})
	if len(res.Dependencies) != 2 || res.Dependencies[0].Name != "cert-manager" || res.Dependencies[1].Name != "main-crd" {
		t.Fatalf("want [cert-manager, main-crd], got %+v", res.Dependencies)
	}
	if d := res.Dependencies[0]; d.ReleaseName != "cm" || !d.Resolved || d.RuleID != "deps.auto-install-gvr" {
		t.Errorf("provider dependency = %+v", d)
	}
	wantValue(t, res.Dependencies[0].Values, "global.cattle.clusterId", "c-m-abc12")

	idx.providers = nil
	if res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Index: idx}); !res.Blocked() {
		t.Errorf("missing provider must block: %+v", res.Diagnostics)
	}
	if res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart}); res.Blocked() || !hasDiag(res, cc.SeverityWarning, "deps.auto-install-gvr") {
		t.Errorf("without an index: warn, don't block: %+v", res.Diagnostics)
	}
}
