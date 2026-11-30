package rules_test

import (
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/rules"
)

// Parity with install.vue addGlobalValuesTo on a fresh install of rancher-monitoring:
// the values the UI would send, minus the RKE1 prefixes (§9.2) and empty strings (§9.4).
func TestGenericValuesFreshInstall(t *testing.T) {
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: loadChart(t, "rancher-monitoring")})

	wantValue(t, res.Values, rules.PathClusterID, "c-m-abc12")
	wantValue(t, res.Values, rules.PathClusterName, "prod-east")
	wantValue(t, res.Values, rules.PathURL, "https://rancher.example.com")
	wantValue(t, res.Values, rules.PathSystemProjectID, "p-sys01")
	wantValue(t, res.Values, rules.PathRegistry, "global-registry.example.com")
	wantValue(t, res.Values, rules.PathCattleRegistry, "global-registry.example.com")
	wantAbsent(t, res.Values, rules.PathWindowsEnabled) // no Windows workers
	wantAbsent(t, res.Values, "global.cattle.rkePathPrefix")
	wantAbsent(t, res.Values, "global.cattle.rkeWindowsPathPrefix")

	inj, ok := injection(res, rules.PathClusterID)
	if !ok || inj.Mode != cc.ModeSetIfUnset || inj.RuleID != "global.cluster-id" {
		t.Errorf("clusterId injection = %+v", inj)
	}
}

func TestGenericUserWins(t *testing.T) {
	user := map[string]any{"global": map[string]any{"cattle": map[string]any{
		"clusterId":   "custom",
		"clusterName": nil, // explicit null is a user choice (UI: typeof null !== 'undefined')
		"url":         "https://other.example.com",
	}}}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: loadChart(t, "rancher-monitoring"), UserValues: user})

	wantValue(t, res.Values, rules.PathClusterID, "custom")
	wantValue(t, res.Values, rules.PathClusterName, nil)
	wantValue(t, res.Values, rules.PathURL, "https://other.example.com")
	if _, ok := injection(res, rules.PathClusterID); ok {
		t.Error("user-set value must not be recorded as injected")
	}
}

// A pasted full values.yaml carries the chart defaults (prometheus-federator declares
// url/clusterId/systemProjectId as ""). Values equal to the chart default count as unset,
// matching the UI, which only sends the diff from defaults.
func TestChartDefaultsDoNotBlockInjection(t *testing.T) {
	chart := loadChart(t, "prometheus-federator")
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, UserValues: chart.Values})

	wantValue(t, res.Values, rules.PathURL, "https://rancher.example.com")
	wantValue(t, res.Values, rules.PathClusterID, "c-m-abc12")
	wantValue(t, res.Values, rules.PathSystemProjectID, "p-sys01")
	// untouched defaults survive
	wantValue(t, res.Values, "global.cattle.projectLabel", "field.cattle.io/projectId")
}

func TestNoEmptyStrings(t *testing.T) {
	facts := cc.Facts{Cluster: cc.ClusterFacts{ID: "local", IsLocal: true}}
	res := resolve(t, cc.Input{Facts: facts, Chart: loadChart(t, "prometheus-federator")})

	wantValue(t, res.Values, rules.PathClusterID, "local")
	wantValue(t, res.Values, rules.PathClusterName, "local") // falls back to ID (§9.8)
	wantAbsent(t, res.Values, rules.PathURL)
	wantAbsent(t, res.Values, rules.PathSystemProjectID)
	wantAbsent(t, res.Values, rules.PathRegistry)
	wantAbsent(t, res.Values, rules.PathCattleRegistry)
}

func TestWindows(t *testing.T) {
	f := downstreamRKE2()
	f.Cluster.WindowsWorkers = 1
	res := resolve(t, cc.Input{Facts: f, Chart: loadChart(t, "rancher-logging")})
	wantValue(t, res.Values, rules.PathWindowsEnabled, true)

	// A user opting out with false while the chart default is also false: the UI diff drops
	// it and re-injects true, so parity re-injects too. PreservePaths is the escape hatch.
	user := map[string]any{"global": map[string]any{"cattle": map[string]any{"windows": map[string]any{"enabled": false}}}}
	mon := loadChart(t, "rancher-monitoring") // declares windows.enabled: false
	res = resolve(t, cc.Input{Facts: f, Chart: mon, UserValues: user})
	wantValue(t, res.Values, rules.PathWindowsEnabled, true)
	res = resolve(t, cc.Input{Facts: f, Chart: mon, UserValues: user, PreservePaths: []string{rules.PathWindowsEnabled}})
	wantValue(t, res.Values, rules.PathWindowsEnabled, false)
}

func TestRegistry(t *testing.T) {
	mon := loadChart(t, "rancher-monitoring") // declares only global.cattle.systemDefaultRegistry

	t.Run("cluster registry before global setting", func(t *testing.T) {
		f := downstreamRKE2()
		f.Cluster.PrivateRegistryURL = "cluster-registry.example.com"
		res := resolve(t, cc.Input{Facts: f, Chart: mon})
		wantValue(t, res.Values, rules.PathCattleRegistry, "cluster-registry.example.com")
		wantValue(t, res.Values, rules.PathRegistry, "cluster-registry.example.com")
	})

	t.Run("chart without the keys gets nothing", func(t *testing.T) {
		res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: loadChart(t, "fleet-crd")})
		wantAbsent(t, res.Values, rules.PathRegistry)
		wantAbsent(t, res.Values, rules.PathCattleRegistry)
	})

	t.Run("user registry on one path is mirrored", func(t *testing.T) {
		user := map[string]any{"global": map[string]any{"systemDefaultRegistry": "mine.example.com"}}
		res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: mon, UserValues: user})
		wantValue(t, res.Values, rules.PathRegistry, "mine.example.com")
		wantValue(t, res.Values, rules.PathCattleRegistry, "mine.example.com")
	})

	t.Run("explicit no registry", func(t *testing.T) {
		user := map[string]any{"global": map[string]any{"cattle": map[string]any{"systemDefaultRegistry": ""}}}
		in := cc.Input{Facts: downstreamRKE2(), Chart: mon, UserValues: user, PreservePaths: []string{rules.PathCattleRegistry}}
		res := resolve(t, in)
		wantValue(t, res.Values, rules.PathCattleRegistry, "")
		wantValue(t, res.Values, rules.PathRegistry, "")

		in.PreservePaths = nil // "" equal to the chart default is just the default
		res = resolve(t, in)
		wantValue(t, res.Values, rules.PathCattleRegistry, "global-registry.example.com")
	})
}

func TestCattleNotAMapIsAWarningNotAFailure(t *testing.T) {
	user := map[string]any{"global": map[string]any{"cattle": "oops"}}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: loadChart(t, "rancher-monitoring"), UserValues: user})
	wantValue(t, res.Values, "global.cattle", "oops")
	if !hasDiag(res, cc.SeverityWarning, "global.cluster-id") {
		t.Errorf("expected a warning, got %+v", res.Diagnostics)
	}
}
