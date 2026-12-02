package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/testutil"
)

func helmCalls(t *testing.T, e env, verb string) []string {
	t.Helper()
	var out []string
	for _, c := range testutil.Calls(t, e.helmLog) {
		if strings.HasPrefix(c, verb+" ") {
			out = append(out, c)
		}
	}
	return out
}

func recordOf(t *testing.T, rel map[string]any) *cc.Record {
	t.Helper()
	ann, _ := rel["annotations"].(map[string]any)
	s, _ := ann[cc.AnnotationRecord].(string)
	if s == "" {
		return nil
	}
	r, err := cc.DecodeRecord(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestInstall(t *testing.T) {
	e := newEnv(t)
	_, stderr, err := e.run(t, "install", "my-demo", "rancher-charts/demo", "--wait", "--timeout", "5m", "--description", "hi")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}

	// The CRD chart goes first, with the main chart's global; the main chart then installs into the
	// forced namespace under the forced release name.
	crd := testutil.Release(t, e.helm, "demo-system", "demo-crd")
	main := testutil.Release(t, e.helm, "demo-system", "demo")
	if crd == nil || main == nil {
		t.Fatalf("releases: crd=%v main=%v\n%s", crd, main, stderr)
	}
	if at(t, crd, "values.global.cattle.clusterId") != testutil.ClusterID {
		t.Errorf("CRD chart values: %v", crd["values"])
	}
	for path, want := range map[string]any{
		"values.global.cattle.clusterId":             testutil.ClusterID,
		"values.global.cattle.url":                   "https://rancher.example.com",
		"values.global.cattle.systemDefaultRegistry": "registry.example.com",
	} {
		if got := at(t, main, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	if r := recordOf(t, main); r == nil || len(r.Injections) == 0 {
		t.Errorf("no injection record on the release: %v", main["annotations"])
	}
	if !strings.Contains(stderr, `requested release name "my-demo" replaced by "demo"`) {
		t.Errorf("missing placement info:\n%s", stderr)
	}

	// Helm flags: behavior flags go to both installs, --description only to the main chart.
	ups, ins := helmCalls(t, e, "upgrade"), helmCalls(t, e, "install")
	if len(ups) != 1 || len(ins) != 1 {
		t.Fatalf("calls: upgrade=%q install=%q", ups, ins)
	}
	for _, f := range []string{"--install demo-crd", "--reset-values", "--namespace=demo-system", "--wait", "--timeout=5m"} {
		if !strings.Contains(ups[0], f) {
			t.Errorf("dependency call lacks %q: %s", f, ups[0])
		}
	}
	if strings.Contains(ups[0], "--description") {
		t.Errorf("--description leaked to the dependency: %s", ups[0])
	}
	for _, f := range []string{"install demo ", "--namespace=demo-system", "--wait", "--timeout=5m", "--description=hi"} {
		if !strings.Contains(ins[0], f) {
			t.Errorf("main call lacks %q: %s", f, ins[0])
		}
	}
	if strings.Contains(ins[0], "--repo") || strings.Contains(ins[0], "--version") {
		t.Errorf("download flags must not reach helm install: %s", ins[0])
	}
}

func TestInstallUserValuesWinAndNoRecord(t *testing.T) {
	e := newEnv(t)
	_, stderr, err := e.run(t, "install", "demo", "rancher-charts/demo",
		"--set", "global.cattle.clusterName=mine", "--set-string", "replicas=3", "--no-record", "--skip-dependencies")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	main := testutil.Release(t, e.helm, "demo-system", "demo")
	if at(t, main, "values.global.cattle.clusterName") != "mine" || at(t, main, "values.replicas") != "3" {
		t.Errorf("user values lost: %v", main["values"])
	}
	if recordOf(t, main) != nil {
		t.Error("--no-record must not add the record")
	}
	if testutil.Release(t, e.helm, "demo-system", "demo-crd") != nil {
		t.Error("--skip-dependencies must not install the CRD chart")
	}
}

// Upgrades refresh what Rancher injected (here, a changed server-url) and keep what the user set.
func TestUpgradeRefreshesInjectedValues(t *testing.T) {
	e := newEnv(t)
	if _, stderr, err := e.run(t, "install", "demo", "rancher-charts/demo", "--set", "replicas=2"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	e.rancher.Objects["/v1/management.cattle.io.settings/server-url"] = map[string]any{"value": "https://new.example.com"}

	// No value flags: helm reuses the deployed values, and the record says url was injected.
	if _, stderr, err := e.run(t, "upgrade", "demo", "rancher-charts/demo", "-n", "demo-system"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	main := testutil.Release(t, e.helm, "demo-system", "demo")
	if at(t, main, "values.global.cattle.url") != "https://new.example.com" {
		t.Errorf("url not refreshed: %v", main["values"])
	}
	if at(t, main, "values.replicas") != float64(2) || main["revision"] != float64(2) {
		t.Errorf("user value or revision: %v", main)
	}

	// --reuse-values keeps the deployed values and merges new ones on top.
	_, stderr, err := e.run(t, "upgrade", "demo", "rancher-charts/demo", "--reuse-values", "--set", "extra=yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	main = testutil.Release(t, e.helm, "demo-system", "demo")
	if at(t, main, "values.replicas") != float64(2) || at(t, main, "values.extra") != "yes" {
		t.Errorf("--reuse-values: %v", main["values"])
	}
	if !strings.Contains(stderr, "--reuse-values applies the new chart's defaults") {
		t.Errorf("missing --reuse-values note:\n%s", stderr)
	}

	// New value flags without --reuse-values replace the previous user values, as in helm.
	if _, _, err := e.run(t, "upgrade", "demo", "rancher-charts/demo", "--set", "other=1"); err != nil {
		t.Fatal(err)
	}
	main = testutil.Release(t, e.helm, "demo-system", "demo")
	if at(t, main, "values.replicas") != nil || at(t, main, "values.other") != float64(1) || at(t, main, "values.global.cattle.url") != "https://new.example.com" {
		t.Errorf("replacing values: %v", main["values"])
	}
}

func TestUpgradeMissingRelease(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.run(t, "upgrade", "demo", "rancher-charts/demo"); err == nil || !strings.Contains(err.Error(), "use --install") {
		t.Errorf("want a --install hint, got %v", err)
	}
	if _, stderr, err := e.run(t, "upgrade", "demo", "rancher-charts/demo", "--install"); err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	ups := helmCalls(t, e, "upgrade")
	if len(ups) != 2 || !strings.Contains(ups[1], "upgrade demo ") || !strings.Contains(ups[1], "--install") {
		t.Errorf("calls: %q", ups)
	}
	if testutil.Release(t, e.helm, "demo-system", "demo") == nil {
		t.Error("release not installed")
	}
}

func TestDryRunCLI(t *testing.T) {
	e := newEnv(t)
	stdout, stderr, err := e.run(t, "install", "demo", "rancher-charts/demo", "--dry-run-cli")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if len(helmCalls(t, e, "install")) != 0 || len(helmCalls(t, e, "upgrade")) != 0 {
		t.Error("--dry-run-cli must not run installs")
	}
	for _, s := range []string{"# installing/upgrading dependency demo-crd 1.2.0", "upgrade --install demo-crd", "# installing demo", "install demo ", "#   global:", "clusterId: " + testutil.ClusterID} {
		if !strings.Contains(stdout, s) {
			t.Errorf("dry run output lacks %q:\n%s", s, stdout)
		}
	}
}

func TestHelmFailureExitsThree(t *testing.T) {
	e := newEnv(t)
	_, _, err := e.run(t, "install", "fail", "rancher-charts/demo", "--keep-release-name", "--skip-dependencies")
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitHelmFailed {
		t.Errorf("want exit %d, got %v", ExitHelmFailed, err)
	}
}

func TestBlockedInstallRunsNoHelm(t *testing.T) {
	e := newEnv(t)
	// The demo chart requires Kubernetes >= 1.30.
	_, _, err := e.run(t, "install", "demo", "rancher-charts/demo", "--block-on-version-mismatch",
		"--facts", factsWith(t, "cluster: {id: c-m-abc12, kubernetesVersion: v1.29.0}"))
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitBlocked {
		t.Fatalf("want exit %d, got %v", ExitBlocked, err)
	}
	if testutil.Release(t, e.helm, "demo-system", "demo") != nil || len(helmCalls(t, e, "upgrade")) != 0 {
		t.Error("a blocked install must not call helm install/upgrade")
	}
}

func TestInstallLocalChartWithDependency(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(testutil.ChartsDir(), "demo")
	_, stderr, err := e.run(t, "install", "demo", dir, "--dependency", "demo-crd="+filepath.Join(testutil.ChartsDir(), "demo-crd"))
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if len(helmCalls(t, e, "package")) != 2 {
		t.Errorf("local directories must be packaged: %q", testutil.Calls(t, e.helmLog))
	}
	if testutil.Release(t, e.helm, "demo-system", "demo") == nil || testutil.Release(t, e.helm, "demo-system", "demo-crd") == nil {
		t.Error("releases not installed")
	}

	// Without --dependency the CRD chart can't be located.
	_, _, err = e.run(t, "install", "demo2", dir, "--keep-release-name")
	if err == nil || !strings.Contains(err.Error(), "--dependency demo-crd=CHARTREF") {
		t.Errorf("want a --dependency hint, got %v", err)
	}
}

func TestReleaseUsage(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.run(t, "install", "only-one-arg"); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("want usage error, got %v", err)
	}
	stdout, _, err := e.run(t, "install", "--help")
	if err != nil || !strings.Contains(stdout, "--dry-run-cli") {
		t.Errorf("help: %v\n%s", err, stdout)
	}
}

func factsWith(t *testing.T, yaml string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "facts.yaml")
	if err := writeFile(p, yaml); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeFile(path, content string) error { return os.WriteFile(path, []byte(content), 0o644) }

// Without the record, an old injected url looks user-set and is kept: the record is what refreshes it.
func TestUpgradeWithoutRecordKeepsStaleValue(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.run(t, "install", "demo", "rancher-charts/demo", "--no-record"); err != nil {
		t.Fatal(err)
	}
	e.rancher.Objects["/v1/management.cattle.io.settings/server-url"] = map[string]any{"value": "https://new.example.com"}
	if _, _, err := e.run(t, "upgrade", "demo", "rancher-charts/demo"); err != nil {
		t.Fatal(err)
	}
	main := testutil.Release(t, e.helm, "demo-system", "demo")
	if at(t, main, "values.global.cattle.url") != "https://rancher.example.com" {
		t.Errorf("url = %v, want the old one kept", at(t, main, "values.global.cattle.url"))
	}
	if recordOf(t, main) == nil {
		t.Error("the upgrade (without --no-record) must add a record")
	}
}

// template renders the dependencies, then the chart, to stdout; nothing is installed or recorded.
func TestTemplate(t *testing.T) {
	e := newEnv(t)
	stdout, stderr, err := e.run(t, "template", "demo", "rancher-charts/demo", "--set", "replicas=4")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	crd, main := strings.Index(stdout, "chart=demo-crd-1.2.0"), strings.Index(stdout, "chart=demo-1.2.0")
	if crd < 0 || main < 0 || crd > main {
		t.Errorf("want the CRD chart rendered before the chart:\n%s", stdout)
	}
	for _, s := range []string{"namespace=demo-system", "# values:     clusterId: " + testutil.ClusterID, "# values: replicas: 4"} {
		if !strings.Contains(stdout, s) {
			t.Errorf("output lacks %q:\n%s", s, stdout)
		}
	}
	if strings.Contains(stdout, "chartcontext:") {
		t.Error("progress messages must go to stderr, not into the manifests")
	}
	if len(helmCalls(t, e, "install")) != 0 || len(helmCalls(t, e, "upgrade")) != 0 || testutil.Release(t, e.helm, "demo-system", "demo") != nil {
		t.Error("template must not install")
	}
	for _, c := range helmCalls(t, e, "template") {
		if strings.Contains(c, "recorded-") {
			t.Errorf("template must not add the record: %s", c)
		}
	}
}

// As a Helm plugin, an unset -n arrives as HELM_NAMESPACE=default: upgrade still finds the release
// in the chart's forced namespace.
func TestUpgradeFindsReleaseInForcedNamespace(t *testing.T) {
	e := newEnv(t)
	if _, _, err := e.run(t, "install", "demo", "rancher-charts/demo"); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := e.run(t, "upgrade", "demo", "rancher-charts/demo", "-n", "default")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if rel := testutil.Release(t, e.helm, "demo-system", "demo"); rel == nil || rel["revision"] != float64(2) {
		t.Errorf("release = %v", rel)
	}
	if testutil.Release(t, e.helm, "default", "demo") != nil {
		t.Error("must not install a second copy in default")
	}
}
