package chartcontext_test

import (
	"reflect"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/internal/values"
	"github.com/susesamu/rancher-chart-context/rules"
)

func facts() cc.Facts {
	return cc.Facts{
		Rancher: cc.RancherFacts{ServerURL: "https://new.example.com", SystemDefaultRegistry: "reg.example.com"},
		Cluster: cc.ClusterFacts{ID: "c-m-1", DisplayName: "east", Type: cc.ClusterTypeRKE2, SystemProjectID: "p-1"},
	}
}

func chart() cc.Chart {
	return cc.Chart{
		Name: "demo", Version: "1.0.0",
		Values: map[string]any{"global": map[string]any{"cattle": map[string]any{"systemDefaultRegistry": ""}}},
	}
}

func engine() *cc.Engine { return cc.NewEngine(rules.Default(rules.Options{})...) }

func mustResolve(t *testing.T, in cc.Input) cc.Result {
	t.Helper()
	res, err := engine().Resolve(in)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func at(m map[string]any, path string) any {
	v, _ := values.Get(m, values.MustParsePath(path))
	return v
}

func TestInputNotMutated(t *testing.T) {
	user := map[string]any{"global": map[string]any{"cattle": map[string]any{"clusterName": "mine"}}, "x": []any{1}}
	before := values.CopyMap(user)
	c := chart()
	chartBefore := values.CopyMap(c.Values)

	res := mustResolve(t, cc.Input{Operation: cc.Install, Facts: facts(), Chart: c, UserValues: user})
	if !reflect.DeepEqual(user, before) || !reflect.DeepEqual(c.Values, chartBefore) {
		t.Fatal("Resolve mutated its input")
	}
	res.Values["x"].([]any)[0] = 2
	if user["x"].([]any)[0] != 1 {
		t.Fatal("Result.Values shares state with the input")
	}
}

// Resolving a resolved result changes nothing, so UI and server can overlap during migration.
func TestIdempotent(t *testing.T) {
	in := cc.Input{Operation: cc.Install, Facts: facts(), Chart: chart()}
	first := mustResolve(t, in)

	in.UserValues = first.Values
	second := mustResolve(t, in)
	if !reflect.DeepEqual(first.Values, second.Values) {
		t.Fatalf("values changed:\n%v\n%v", first.Values, second.Values)
	}
	for _, inj := range second.Injections {
		if inj.Mode != cc.ModeAdopted {
			t.Errorf("second pass changed %s (%s)", inj.Path, inj.Mode)
		}
	}
	if !reflect.DeepEqual(first.Record, second.Record) {
		t.Errorf("records differ:\n%+v\n%+v", first.Record, second.Record)
	}
}

func TestUpgradeRefreshesInjectedValuesOnly(t *testing.T) {
	// Install while server-url was the old one.
	old := facts()
	old.Rancher.ServerURL = "https://old.example.com"
	installed := mustResolve(t, cc.Input{Operation: cc.Install, Facts: old, Chart: chart()})

	// The user later edits clusterName; url is untouched.
	deployed := values.CopyMap(installed.Values)
	_ = values.Set(deployed, values.MustParsePath("global.cattle.clusterName"), "renamed-by-user")

	in := cc.Input{Operation: cc.Upgrade, Facts: facts(), Chart: chart(), UserValues: deployed, Previous: &installed.Record}
	res := mustResolve(t, in)
	if got := at(res.Values, "global.cattle.url"); got != "https://new.example.com" {
		t.Errorf("url = %v, want refreshed", got)
	}
	if got := at(res.Values, "global.cattle.clusterName"); got != "renamed-by-user" {
		t.Errorf("clusterName = %v, want user value kept", got)
	}

	// Without a record the stale url looks user-set and is kept (pre-library releases).
	in.Previous = nil
	res = mustResolve(t, in)
	if got := at(res.Values, "global.cattle.url"); got != "https://old.example.com" {
		t.Errorf("url = %v, want kept without record", got)
	}
}

func TestUpgradeDropsValueWhoseFactDisappeared(t *testing.T) {
	f := facts()
	f.Cluster.WindowsWorkers = 2
	installed := mustResolve(t, cc.Input{Operation: cc.Install, Facts: f, Chart: chart()})
	if at(installed.Values, "global.cattle.windows.enabled") != true {
		t.Fatal("precondition: windows injected")
	}
	res := mustResolve(t, cc.Input{Operation: cc.Upgrade, Facts: facts(), Chart: chart(), UserValues: installed.Values, Previous: &installed.Record})
	if values.Has(res.Values, values.MustParsePath("global.cattle.windows")) {
		t.Errorf("windows.enabled must go away with the Windows workers: %v", res.Values)
	}
}

// Values the UI already injected are adopted into the record, so upgrades can refresh them.
func TestAdoptsUIInjectedValues(t *testing.T) {
	ui := map[string]any{"global": map[string]any{"cattle": map[string]any{"clusterId": "c-m-1", "url": "https://new.example.com"}}}
	res := mustResolve(t, cc.Input{Operation: cc.Install, Facts: facts(), Chart: chart(), UserValues: ui})
	modes := map[string]cc.Mode{}
	for _, inj := range res.Injections {
		modes[inj.Path] = inj.Mode
	}
	if modes["global.cattle.clusterId"] != cc.ModeAdopted || modes["global.cattle.url"] != cc.ModeAdopted {
		t.Errorf("modes = %v", modes)
	}
	if modes["global.cattle.clusterName"] != cc.ModeSetIfUnset {
		t.Errorf("clusterName mode = %q", modes["global.cattle.clusterName"])
	}
}

func TestRecordRoundTrip(t *testing.T) {
	res := mustResolve(t, cc.Input{Operation: cc.Install, Facts: facts(), Chart: chart()})
	s, err := res.Record.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s, "example.com") {
		t.Errorf("record must store hashes, not values: %s", s)
	}
	got, err := cc.DecodeRecord(s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, res.Record) {
		t.Errorf("round trip: %+v != %+v", *got, res.Record)
	}
	if _, err := cc.DecodeRecord(`{"v":99}`); err == nil {
		t.Error("unknown schema version must be rejected")
	}
	if _, err := cc.DecodeRecord(`not json`); err == nil {
		t.Error("garbage must be rejected")
	}
}

func TestInvalidInput(t *testing.T) {
	_, err := engine().Resolve(cc.Input{Operation: "delete"})
	if err == nil || !strings.Contains(err.Error(), "operation") || !strings.Contains(err.Error(), "chart name") {
		t.Errorf("err = %v", err)
	}
}

type panicRule struct{}

func (panicRule) ID() string             { return "test.panic" }
func (panicRule) Matches(cc.Chart) bool  { return true }
func (panicRule) Apply(p *cc.Plan) error { p.SetIfUnset("bad..path", 1, ""); return nil }

func TestRuleBugBecomesError(t *testing.T) {
	_, err := cc.NewEngine(panicRule{}).Resolve(cc.Input{Operation: cc.Install, Chart: chart()})
	if err == nil || !strings.Contains(err.Error(), "test.panic") {
		t.Errorf("err = %v", err)
	}
}

func TestDuplicateRuleIDPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected panic")
		}
	}()
	cc.NewEngine(panicRule{}, panicRule{})
}

func TestNormalizeClusterType(t *testing.T) {
	tests := []struct {
		provider, driver string
		want             cc.ClusterType
	}{
		{"rke2", "", cc.ClusterTypeRKE2},
		{"RKE2", "", cc.ClusterTypeRKE2},
		{"rke2.windows", "", cc.ClusterTypeRKE2},
		{"k3s", "", cc.ClusterTypeK3s},
		{"aks", "AKS", cc.ClusterTypeAKS},
		{"eks", "", cc.ClusterTypeEKS},
		{"gke", "", cc.ClusterTypeGKE},
		{"kubeadm", "imported", cc.ClusterTypeKubeadm},
		{"harvester", "", cc.ClusterTypeHarvester},
		{"rke", "", cc.ClusterTypeRKE1},
		{"rke.windows", "", cc.ClusterTypeRKE1},
		{"", "k3s", cc.ClusterTypeK3s},
		{"", "imported", cc.ClusterTypeOther},
		{"minikube", "", cc.ClusterTypeOther},
		{"", "", cc.ClusterTypeOther},
	}
	for _, tt := range tests {
		if got := cc.NormalizeClusterType(tt.provider, tt.driver); got != tt.want {
			t.Errorf("NormalizeClusterType(%q, %q) = %q, want %q", tt.provider, tt.driver, got, tt.want)
		}
	}
}

// The record is read from the deployed annotations when Previous is nil.
func TestRecordFromDeployedAnnotations(t *testing.T) {
	old := facts()
	old.Rancher.ServerURL = "https://old.example.com"
	installed := mustResolve(t, cc.Input{Operation: cc.Install, Facts: old, Chart: chart()})
	enc, err := installed.Record.Encode()
	if err != nil {
		t.Fatal(err)
	}

	in := cc.Input{Operation: cc.Upgrade, Facts: facts(), Chart: chart(), UserValues: installed.Values,
		DeployedChartAnnotations: map[string]string{cc.AnnotationRecord: enc}}
	if got := at(mustResolve(t, in).Values, "global.cattle.url"); got != "https://new.example.com" {
		t.Errorf("url = %v, want refreshed from the annotation's record", got)
	}

	in.DeployedChartAnnotations[cc.AnnotationRecord] = "garbage"
	res := mustResolve(t, in)
	if got := at(res.Values, "global.cattle.url"); got != "https://old.example.com" {
		t.Errorf("url = %v, want kept when the record is unreadable", got)
	}
	found := false
	for _, d := range res.Diagnostics {
		found = found || (d.RuleID == cc.EngineRuleID && d.Severity == cc.SeverityWarning)
	}
	if !found {
		t.Errorf("want an engine warning, got %+v", res.Diagnostics)
	}
}

// A value equal to the chart default is neither written nor recorded.
func TestDefaultEqualValuesAreNotWritten(t *testing.T) {
	c := chart()
	c.Values["global"].(map[string]any)["cattle"].(map[string]any)["url"] = "https://new.example.com"
	res := mustResolve(t, cc.Input{Operation: cc.Install, Facts: facts(), Chart: c})
	if values.Has(res.Values, values.MustParsePath("global.cattle.url")) {
		t.Errorf("url equals the chart default and must not be written: %v", res.Values)
	}
	for _, inj := range res.Injections {
		if inj.Path == "global.cattle.url" {
			t.Errorf("must not be recorded: %+v", inj)
		}
	}
}
