// Package render renders real charts with Helm v4, as plain Helm would and with the library's
// values, and checks each known symptom appears in the first and not the second.
// Charts come from $CHARTS_REPO (default ../../../charts); tests skip if it is missing.
package render

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/rules"
	"helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/chart/common/util"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	chartutil "helm.sh/helm/v4/pkg/chart/v2/util"
	"helm.sh/helm/v4/pkg/engine"
)

const (
	rancherURL = "https://rancher.example.com"
	clusterID  = "c-m-abc12"
	kubeVer    = "v1.34.2+rke2r1"
)

func facts() cc.Facts {
	return cc.Facts{
		Rancher: cc.RancherFacts{ServerURL: rancherURL, Version: "v2.14.1"},
		Cluster: cc.ClusterFacts{
			ID: clusterID, DisplayName: "prod-east", Type: cc.ClusterTypeRKE2,
			KubernetesVersion: kubeVer, LinuxWorkers: 3, SystemProjectID: "p-sys01",
		},
	}
}

func chartsRepo(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("CHARTS_REPO")
	if dir == "" {
		dir = filepath.Join("..", "..", "..", "charts")
	}
	if _, err := os.Stat(filepath.Join(dir, "charts")); err != nil {
		t.Skipf("rancher/charts clone not found at %s (set CHARTS_REPO)", dir)
	}
	return dir
}

var coreRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)`)

// latestStable picks the newest non-prerelease version, as scripts/refresh-fixtures.py does.
func latestStable(t *testing.T, repo, name string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repo, "charts", name))
	if err != nil {
		t.Fatal(err)
	}
	type ver struct {
		dir string
		n   [3]int
	}
	var vs []ver
	for _, e := range entries {
		v := e.Name()
		if strings.Contains(strings.SplitN(v, "+", 2)[0], "-") {
			continue
		}
		m := coreRe.FindStringSubmatch(v)
		if m == nil {
			continue
		}
		var n [3]int
		for i := range n {
			n[i], _ = strconv.Atoi(m[i+1])
		}
		vs = append(vs, ver{v, n})
	}
	if len(vs) == 0 {
		t.Fatalf("no stable version of %s", name)
	}
	sort.Slice(vs, func(i, j int) bool {
		a, b := vs[i].n, vs[j].n
		return a[0] < b[0] || (a[0] == b[0] && (a[1] < b[1] || (a[1] == b[1] && a[2] < b[2])))
	})
	return filepath.Join(repo, "charts", name, vs[len(vs)-1].dir)
}

type rendered struct {
	files map[string]string
	all   string
}

func (r rendered) hasFileUnder(prefix string) bool {
	for name := range r.files {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// render follows helm install's steps without a cluster, so lookup returns empty.
func render(t *testing.T, dir string, vals map[string]any, release, namespace string) rendered {
	t.Helper()
	ch, err := loader.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if vals == nil {
		vals = map[string]any{}
	}
	if err := chartutil.ProcessDependencies(ch, vals); err != nil {
		t.Fatal(err)
	}
	caps := common.DefaultCapabilities.Copy()
	kv, err := common.ParseKubeVersion(kubeVer)
	if err != nil {
		t.Fatal(err)
	}
	caps.KubeVersion = *kv
	rv, err := util.ToRenderValues(ch, vals, common.ReleaseOptions{Name: release, Namespace: namespace, IsInstall: true}, caps)
	if err != nil {
		t.Fatal(err)
	}
	files, err := engine.Render(ch, rv)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f)
		b.WriteString("\n")
	}
	return rendered{files: files, all: b.String()}
}

func resolveFor(t *testing.T, dir string) (map[string]any, cc.Target) {
	t.Helper()
	ch, err := loader.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := cc.NewEngine(rules.Default(rules.Options{})...).Resolve(cc.Input{
		Operation: cc.Install,
		Facts:     facts(),
		Chart:     toChart(ch),
		Namespace: "default",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Blocked() {
		t.Fatalf("blocked: %+v", res.Diagnostics)
	}
	return res.Values, res.Target
}

func toChart(ch *chart.Chart) cc.Chart {
	return cc.Chart{
		Name: ch.Metadata.Name, Version: ch.Metadata.Version, KubeVersion: ch.Metadata.KubeVersion,
		Annotations: ch.Metadata.Annotations, Values: ch.Values,
		Repo: cc.RepoRef{Name: "rancher-charts", Type: "cluster", IsRancherRepo: true},
	}
}

type check struct {
	name     string
	baseline func(rendered) bool // the symptom, as plain Helm renders it
	fixed    func(rendered) bool // what the library's values must produce
}

func contains(s string) func(rendered) bool {
	return func(r rendered) bool { return strings.Contains(r.all, s) }
}
func not(f func(rendered) bool) func(rendered) bool {
	return func(r rendered) bool { return !f(r) }
}

func runChecks(t *testing.T, chartName string, checks []check) {
	repo := chartsRepo(t)
	dir := latestStable(t, repo, chartName)
	t.Logf("rendering %s", dir)

	vals, target := resolveFor(t, dir)
	plain := render(t, dir, nil, target.ReleaseName, target.Namespace)
	fixed := render(t, dir, vals, target.ReleaseName, target.Namespace)
	for _, c := range checks {
		if !c.baseline(plain) {
			t.Errorf("%s: baseline (plain helm) does not show the symptom; the check is not sensitive", c.name)
		}
		if !c.fixed(fixed) {
			t.Errorf("%s: not fixed by the library's values", c.name)
		}
	}
}

func TestRancherMonitoring(t *testing.T) {
	proxyURL := rancherURL + "/k8s/clusters/" + clusterID + "/api/v1/namespaces/cattle-monitoring-system/services/"
	runChecks(t, "rancher-monitoring", []check{
		{
			name:     "Grafana proxy path has the cluster ID (rancher/rancher#43406)",
			baseline: contains("/k8s/clusters//api/v1/namespaces"),
			fixed:    and(contains("/k8s/clusters/"+clusterID+"/api/v1/namespaces"), not(contains("/k8s/clusters//"))),
		},
		{
			name:     "Prometheus externalUrl goes through the Rancher proxy",
			baseline: not(contains(proxyURL)),
			fixed:    contains(proxyURL),
		},
		{
			name:     "RKE2 etcd and control-plane exporters are rendered",
			baseline: func(r rendered) bool { return !r.hasFileUnder("rancher-monitoring/charts/rke2Etcd/") },
			fixed: func(r rendered) bool {
				return r.hasFileUnder("rancher-monitoring/charts/rke2Etcd/") &&
					r.hasFileUnder("rancher-monitoring/charts/rke2ControllerManager/") &&
					r.hasFileUnder("rancher-monitoring/charts/rke2IngressNginx/")
			},
		},
		{
			name:     "metrics carry the cluster name label",
			baseline: not(contains("replacement: prod-east")),
			fixed:    contains("replacement: prod-east"),
		},
	})
}

func TestPrometheusFederator(t *testing.T) {
	runChecks(t, "prometheus-federator", []check{
		{
			name:     "operator gets the Rancher URL (rancher/rancher#49955)",
			baseline: not(contains("--cattle-url=")),
			fixed:    contains("--cattle-url=" + rancherURL),
		},
		{
			name:     "operator gets the cluster ID",
			baseline: not(contains("--cluster-id=")),
			fixed:    contains("--cluster-id=" + clusterID),
		},
		{
			name:     "system project namespaces are excluded",
			baseline: not(contains("p-sys01")),
			fixed:    contains("p-sys01"),
		},
	})
}

func TestNeuVector(t *testing.T) {
	runChecks(t, "neuvector", []check{
		{
			name:     "Rancher SSO endpoint is set",
			baseline: contains("name: RANCHER_EP\n              value: \"\""),
			fixed:    contains("name: RANCHER_EP\n              value: \"" + rancherURL + "\""),
		},
	})
}

func TestRancherLogging(t *testing.T) {
	runChecks(t, "rancher-logging", []check{
		{
			name: "RKE2 log source is rendered",
			baseline: func(r rendered) bool {
				return !r.hasFileUnder("rancher-logging/templates/loggings/rke2/") || isEmpty(r, "rancher-logging/templates/loggings/rke2/")
			},
			fixed: func(r rendered) bool { return !isEmpty(r, "rancher-logging/templates/loggings/rke2/") },
		},
	})
}

// isEmpty reports whether every file under prefix rendered blank.
func isEmpty(r rendered, prefix string) bool {
	for name, body := range r.files {
		if strings.HasPrefix(name, prefix) && strings.TrimSpace(stripComments(body)) != "" {
			return false
		}
	}
	return true
}

func stripComments(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") && t != "---" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func and(fs ...func(rendered) bool) func(rendered) bool {
	return func(r rendered) bool {
		for _, f := range fs {
			if !f(r) {
				return false
			}
		}
		return true
	}
}
