package rules_test

import (
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
)

func TestPlacementInstall(t *testing.T) {
	chart := loadChart(t, "rancher-monitoring")

	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Namespace: "default", ReleaseName: "mon"})
	want := cc.Target{Namespace: "cattle-monitoring-system", ReleaseName: "rancher-monitoring", NamespaceForced: true, ReleaseNameForced: true}
	if res.Target != want {
		t.Errorf("Target = %+v, want %+v", res.Target, want)
	}
	if !hasDiag(res, cc.SeverityInfo, "target.namespace") || !hasDiag(res, cc.SeverityInfo, "target.release-name") {
		t.Errorf("expected info diagnostics for replaced placement, got %+v", res.Diagnostics)
	}

	// Applies to any chart with the annotations, not only certified=rancher (§9.6).
	chart.Annotations = map[string]string{cc.AnnotationNamespace: "partner-ns"}
	res = resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Namespace: "default", ReleaseName: "x"})
	if res.Target.Namespace != "partner-ns" || res.Target.ReleaseName != "x" || res.Target.ReleaseNameForced {
		t.Errorf("Target = %+v", res.Target)
	}
}

func TestPlacementUpgradeKeepsDeployedRelease(t *testing.T) {
	chart := loadChart(t, "rancher-monitoring")
	res := resolve(t, cc.Input{Operation: cc.Upgrade, Facts: downstreamRKE2(), Chart: chart, Namespace: "monitoring", ReleaseName: "rancher-monitoring"})
	if res.Target.Namespace != "monitoring" || res.Target.NamespaceForced {
		t.Errorf("deployed namespace must be kept, got %+v", res.Target)
	}
	if !hasDiag(res, cc.SeverityWarning, "target.namespace") {
		t.Errorf("expected a mismatch warning, got %+v", res.Diagnostics)
	}
	if hasDiag(res, cc.SeverityWarning, "target.release-name") {
		t.Error("matching release name must not warn")
	}
}

func TestNoPlacementWithoutAnnotations(t *testing.T) {
	chart := cc.Chart{Name: "third-party", Version: "1.0.0"}
	res := resolve(t, cc.Input{Facts: downstreamRKE2(), Chart: chart, Namespace: "a", ReleaseName: "b"})
	if res.Target != (cc.Target{Namespace: "a", ReleaseName: "b"}) {
		t.Errorf("Target = %+v", res.Target)
	}
}
