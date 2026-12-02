package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/testutil"
	"sigs.k8s.io/yaml"
)

type env struct {
	rancher    *testutil.Rancher
	kubeconfig string
	helm       string
	helmLog    string
}

func newEnv(t *testing.T) env {
	t.Helper()
	r := testutil.NewRancher(t)
	bin, log := testutil.FakeHelm(t)
	return env{rancher: r, kubeconfig: testutil.Kubeconfig(t, r.URL), helm: bin, helmLog: log}
}

// run executes the CLI with the env's kubeconfig and helm, and returns stdout, stderr and the error.
func (e env) run(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	root := NewRoot(&stdout, &stderr, func(string) string { return "" })
	root.SetArgs(append([]string{"--kubeconfig", e.kubeconfig, "--helm-bin", e.helm}, args...))
	err := root.ExecuteContext(context.Background())
	return stdout.String(), stderr.String(), err
}

func at(t *testing.T, m map[string]any, path string) any {
	t.Helper()
	var cur any = m
	for _, k := range strings.Split(path, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[k]
	}
	return cur
}

func TestValues(t *testing.T) {
	e := newEnv(t)
	stdout, stderr, err := e.run(t, "values", "rancher-charts/demo", "--version", "1.2.0")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var vals map[string]any
	if err := yaml.Unmarshal([]byte(stdout), &vals); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]any{
		"global.cattle.clusterId":             testutil.ClusterID,
		"global.cattle.clusterName":           "prod-east",
		"global.cattle.url":                   "https://rancher.example.com",
		"global.cattle.systemProjectId":       "p-sys01",
		"global.cattle.systemDefaultRegistry": "registry.example.com",
	} {
		if got := at(t, vals, path); got != want {
			t.Errorf("%s = %v, want %v", path, got, want)
		}
	}
	if !strings.Contains(stderr, "note: install demo-crd 1.2.0 (release demo-crd) first: chartcontext values rancher-charts/demo-crd --version 1.2.0") {
		t.Errorf("dependency note missing:\n%s", stderr)
	}
	if strings.Contains(stderr, "warning") {
		t.Errorf("unexpected warnings:\n%s", stderr)
	}
}

// Values from -f win over injected ones; values equal to the chart default don't count.
func TestValuesUserFilesWin(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.yaml"), filepath.Join(dir, "b.yaml")
	_ = os.WriteFile(a, []byte("global:\n  cattle:\n    clusterName: mine\n    url: \"\"\nreplicas: 3\n"), 0o644)
	_ = os.WriteFile(b, []byte("replicas: 5\n"), 0o644)

	stdout, stderr, err := e.run(t, "values", "rancher-charts/demo", "-f", a, "-f", b, "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var vals map[string]any
	if err := json.Unmarshal([]byte(stdout), &vals); err != nil {
		t.Fatal(err)
	}
	if at(t, vals, "global.cattle.clusterName") != "mine" || at(t, vals, "replicas") != float64(5) {
		t.Errorf("user values lost: %v", vals)
	}
	if at(t, vals, "global.cattle.url") != "https://rancher.example.com" {
		t.Errorf(`url: "" equals the chart default, so it must be injected: %v`, vals)
	}
}

func TestExplainJSON(t *testing.T) {
	e := newEnv(t)
	stdout, stderr, err := e.run(t, "explain", "rancher-charts/demo", "-n", "default", "-o", "json")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	var res cc.Result
	if err := json.Unmarshal([]byte(stdout), &res); err != nil {
		t.Fatal(err)
	}
	if res.Target.Namespace != "demo-system" || !res.Target.NamespaceForced {
		t.Errorf("target = %+v", res.Target)
	}
	if len(res.Dependencies) != 1 || !res.Dependencies[0].Resolved {
		t.Errorf("dependencies = %+v", res.Dependencies)
	}
	if len(res.Injections) == 0 || len(res.Record.Injections) == 0 {
		t.Errorf("no injections: %+v", res)
	}
}

func TestExplainTable(t *testing.T) {
	e := newEnv(t)
	stdout, _, err := e.run(t, "explain", "rancher-charts/demo")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"TARGET", "namespace=demo-system (forced)", "demo-crd", "global.cattle.clusterId", `"c-m-abc12"`, "global.cluster-id"} {
		if !strings.Contains(stdout, s) {
			t.Errorf("table lacks %q:\n%s", s, stdout)
		}
	}
}

func TestBlockedExitsTwo(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(t.TempDir(), "mgmt")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "Chart.yaml"), []byte("name: mgmt\nversion: 1.0.0\nannotations:\n  catalog.cattle.io/scope: management\n"), 0o644)

	stdout, stderr, err := e.run(t, "values", dir)
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitBlocked {
		t.Fatalf("want exit %d, got %v", ExitBlocked, err)
	}
	if stdout != "" || !strings.Contains(stderr, "blocking [scope]") {
		t.Errorf("stdout %q, stderr %q", stdout, stderr)
	}
}

// A cluster member can't read the System project: a warning, or a failure with --strict.
func TestMemberPermissions(t *testing.T) {
	e := newEnv(t)
	e.rancher.Forbidden["/v1/management.cattle.io.projects/"+testutil.ClusterID] = true

	_, stderr, err := e.run(t, "values", "rancher-charts/demo")
	if err != nil || !strings.Contains(stderr, "warning: skipping System project ID") {
		t.Errorf("err %v, stderr %q", err, stderr)
	}
	if _, _, err := e.run(t, "--strict", "values", "rancher-charts/demo"); err == nil || !strings.Contains(err.Error(), "--strict") {
		t.Errorf("--strict: %v", err)
	}
}

// Facts saved with `facts` work offline with --facts, without calling Rancher.
func TestFactsFileRoundTrip(t *testing.T) {
	e := newEnv(t)
	stdout, _, err := e.run(t, "facts")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "facts.yaml")
	_ = os.WriteFile(file, []byte(stdout), 0o644)

	e.rancher.Seen = nil
	offline := env{kubeconfig: filepath.Join(t.TempDir(), "absent"), helm: e.helm}
	out, stderr, err := offline.run(t, "--facts", file, "values", "rancher-charts/demo")
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(out, "clusterId: "+testutil.ClusterID) {
		t.Errorf("values from facts file:\n%s", out)
	}
	if len(e.rancher.Seen) != 0 {
		t.Errorf("Rancher was called: %v", e.rancher.Seen)
	}

	_ = os.WriteFile(file, []byte("cluster:\n  idd: typo\n"), 0o644)
	if _, _, err := offline.run(t, "--facts", file, "facts"); err == nil {
		t.Error("unknown fields in a facts file must fail")
	}
}

// A local chart has no repo to find dependencies in: they come back unresolved.
func TestLocalChartUnresolvedDependency(t *testing.T) {
	e := newEnv(t)
	_, stderr, err := e.run(t, "values", filepath.Join(testutil.ChartsDir(), "demo"))
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "note: install demo-crd 1.2.0 (release demo-crd) first: chartcontext values demo-crd --version 1.2.0") {
		t.Errorf("stderr:\n%s", stderr)
	}
	for _, c := range testutil.Calls(t, e.helmLog) {
		if strings.HasPrefix(c, "pull") {
			t.Errorf("unexpected helm call %q", c)
		}
	}

	_, stderr, err = e.run(t, "values", filepath.Join(testutil.ChartsDir(), "demo"), "--dependency", "demo-crd="+filepath.Join(testutil.ChartsDir(), "demo-crd"))
	if err != nil || !strings.Contains(stderr, "chartcontext values "+filepath.Join(testutil.ChartsDir(), "demo-crd")) {
		t.Errorf("--dependency: %v\n%s", err, stderr)
	}
	if _, _, err := e.run(t, "values", "rancher-charts/demo", "--dependency", "bad"); err == nil {
		t.Error("malformed --dependency must fail")
	}
}

func TestVersion(t *testing.T) {
	stdout, _, err := newEnv(t).run(t, "version")
	if err != nil || !strings.Contains(stdout, "chartcontext dev") || !strings.Contains(stdout, "global.cluster-id") {
		t.Errorf("%v\n%s", err, stdout)
	}
}

func TestMergeMaps(t *testing.T) {
	got := mergeMaps(
		map[string]any{"a": map[string]any{"x": 1, "y": 2}, "l": []any{1}, "s": "keep"},
		map[string]any{"a": map[string]any{"y": 3, "z": nil}, "l": []any{2}},
	)
	want := map[string]any{"a": map[string]any{"x": 1, "y": 3, "z": nil}, "l": []any{2}, "s": "keep"}
	gb, _ := json.Marshal(got)
	wb, _ := json.Marshal(want)
	if string(gb) != string(wb) {
		t.Errorf("mergeMaps = %s, want %s", gb, wb)
	}
}
