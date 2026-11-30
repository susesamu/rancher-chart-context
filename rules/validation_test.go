package rules_test

import (
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/rules"
)

func ptr(f float64) *float64 { return &f }

func chartWith(ann map[string]string) cc.Chart {
	return cc.Chart{Name: "demo", Version: "1.0.0", Annotations: ann, Repo: cc.RepoRef{Name: "rancher-charts", IsRancherRepo: true}}
}

func diagsOf(res cc.Result, ruleID string) []cc.Diagnostic {
	var out []cc.Diagnostic
	for _, d := range res.Diagnostics {
		if d.RuleID == ruleID {
			out = append(out, d)
		}
	}
	return out
}

func TestPermitsOS(t *testing.T) {
	mixed := downstreamRKE2()
	mixed.Cluster.WindowsWorkers = 1

	tests := []struct {
		name  string
		chart cc.Chart
		facts cc.Facts
		warns int
	}{
		{"rancher repo defaults to linux, linux cluster", chartWith(nil), downstreamRKE2(), 0},
		{"rancher repo defaults to linux, windows workers", chartWith(nil), mixed, 1},
		{"explicit linux,windows", chartWith(map[string]string{cc.AnnotationPermitsOS: "linux, windows"}), mixed, 0},
		{"third-party repo without annotation is unrestricted", cc.Chart{Name: "x"}, mixed, 0},
		{"no worker counts assumes linux", chartWith(map[string]string{cc.AnnotationPermitsOS: "windows"}), cc.Facts{}, 1},
	}
	for _, tt := range tests {
		res := resolve(t, cc.Input{Facts: tt.facts, Chart: tt.chart})
		if got := len(diagsOf(res, "os.permits")); got != tt.warns {
			t.Errorf("%s: %d warnings, want %d: %+v", tt.name, got, tt.warns, res.Diagnostics)
		}
	}
}

func TestRancherVersion(t *testing.T) {
	chart := chartWith(map[string]string{cc.AnnotationRancherVersion: ">= 2.14.0-0 < 2.15.0-0"})
	for _, tt := range []struct {
		version string
		want    cc.Severity // "" = no diagnostic
	}{
		{"v2.14.1", ""},
		{"v2.14.0-rc1", ""},      // prerelease retry, like the server
		{"v2.14-head", ""},       // parsed as 2.14.0-head, like the server: matches
		{"dev", cc.SeverityInfo}, // not semver: skipped with info
		{"", ""},
		{"v2.13.4", cc.SeverityWarning},
		{"v2.15.0", cc.SeverityWarning},
	} {
		f := downstreamRKE2()
		f.Rancher.Version = tt.version
		d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "version.rancher")
		if (tt.want == "") != (len(d) == 0) || (len(d) > 0 && d[0].Severity != tt.want) {
			t.Errorf("%q: diagnostics %+v, want severity %q", tt.version, d, tt.want)
		}
	}

	// Opt-in blocking.
	f := downstreamRKE2()
	f.Rancher.Version = "v2.13.0"
	res, err := cc.NewEngine(rules.Default(rules.Options{BlockOnVersionMismatch: true})...).
		Resolve(cc.Input{Operation: cc.Install, Facts: f, Chart: chart})
	if err != nil || !res.Blocked() {
		t.Errorf("want blocked, got %v %+v", err, res.Diagnostics)
	}

	bad := chartWith(map[string]string{cc.AnnotationRancherVersion: ">>> nonsense"})
	if d := diagsOf(resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: bad}), "version.rancher"); len(d) != 1 || d[0].Severity != cc.SeverityWarning {
		t.Errorf("unparseable constraint: %+v", d)
	}
}

func TestKubeVersion(t *testing.T) {
	chart := chartWith(map[string]string{cc.AnnotationKubeVersion: ">= 1.33.0-0 < 1.36.0-0"})
	chart.KubeVersion = ">= 1.30.0-0"
	f := downstreamRKE2() // v1.34.2+rke2r1
	if d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "version.kube"); len(d) != 0 {
		t.Errorf("1.34 should satisfy both: %+v", d)
	}
	f.Cluster.KubernetesVersion = "v1.29.8+k3s1"
	if d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "version.kube"); len(d) != 2 {
		t.Errorf("1.29 should fail both constraints: %+v", d)
	}
	f.Cluster.KubernetesVersion = ""
	if d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "version.kube"); len(d) != 0 {
		t.Errorf("unknown version must skip: %+v", d)
	}
}

func TestScope(t *testing.T) {
	mgmt := chartWith(map[string]string{cc.AnnotationScope: "management"})
	down := chartWith(map[string]string{cc.AnnotationScope: "downstream"})
	local := cc.Facts{Cluster: cc.ClusterFacts{ID: "local"}} // IsLocal not set: ID alone is enough

	if !resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: mgmt}).Blocked() {
		t.Error("management chart on downstream cluster must block")
	}
	if resolve(t, cc.Input{Facts: local, Chart: mgmt}).Blocked() {
		t.Error("management chart on local must not block")
	}
	if !resolve(t, cc.Input{Facts: local, Chart: down}).Blocked() {
		t.Error("downstream chart on local must block")
	}
}

func TestResources(t *testing.T) {
	chart := chartWith(map[string]string{cc.AnnotationRequestsCPU: "4500m", cc.AnnotationRequestsMemory: "4000Mi"})
	f := downstreamRKE2()
	f.Cluster.AvailableCPUCores = ptr(2)
	f.Cluster.AvailableMemoryBytes = ptr(8 << 30)

	d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "resources")
	if len(d) != 1 || !strings.Contains(d[0].Message, "requests-cpu") {
		t.Errorf("want one CPU warning, got %+v", d)
	}
	if d := diagsOf(resolve(t, cc.Input{Operation: cc.Upgrade, Facts: f, Chart: chart}), "resources"); len(d) != 0 {
		t.Errorf("upgrade must not warn (UI parity): %+v", d)
	}
	f.Cluster.AvailableCPUCores, f.Cluster.AvailableMemoryBytes = nil, nil
	if d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "resources"); len(d) != 0 {
		t.Errorf("unknown capacity must skip: %+v", d)
	}
}

func TestManaged(t *testing.T) {
	for ann, want := range map[string]string{
		cc.AnnotationManaged + "=true":         "Rancher",
		cc.AnnotationManaged + "=my-operator":  "my-operator",
		cc.AnnotationFleetBundleID + "=b-1234": "Fleet",
	} {
		k, v, _ := strings.Cut(ann, "=")
		in := cc.Input{Operation: cc.Upgrade, Facts: downstreamRKE2(), Chart: chartWith(nil), DeployedChartAnnotations: map[string]string{k: v}}
		d := diagsOf(resolve(t, in), "managed")
		if len(d) != 1 || !strings.Contains(d[0].Message, want) {
			t.Errorf("%s: %+v", ann, d)
		}
	}
	if d := diagsOf(resolve(t, cc.Input{Operation: cc.Upgrade, Facts: downstreamRKE2(), Chart: chartWith(nil)}), "managed"); len(d) != 0 {
		t.Errorf("unmanaged: %+v", d)
	}
}

func TestRequiresGVR(t *testing.T) {
	chart := chartWith(map[string]string{cc.AnnotationRequiresGVR: "monitoring.coreos.com.prometheus/v1, cert-manager.io.certificate"})
	f := downstreamRKE2()
	if d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "deps.requires-gvr"); len(d) != 0 {
		t.Errorf("unknown installed GVRs must skip: %+v", d)
	}
	f.Cluster.InstalledGVRs = []string{"monitoring.coreos.com.prometheus/v1", "cert-manager.io.certificate/v1"}
	if res := resolve(t, cc.Input{Facts: f, Chart: chart}); res.Blocked() {
		t.Errorf("both installed: %+v", res.Diagnostics)
	}
	f.Cluster.InstalledGVRs = []string{"monitoring.coreos.com.prometheus/v1beta1"}
	d := diagsOf(resolve(t, cc.Input{Facts: f, Chart: chart}), "deps.requires-gvr")
	if len(d) != 2 || d[0].Severity != cc.SeverityBlocking {
		t.Errorf("wrong version and missing GVR must both block: %+v", d)
	}
}
