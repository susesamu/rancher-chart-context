package chartcontext_test

import (
	"encoding/json"
	"reflect"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
)

func f64(v float64) *float64 { return &v }

// The JSON field names are a public format (CLI facts files, API responses): renaming a field
// must fail this test.
func TestFactsJSONFormat(t *testing.T) {
	f := cc.Facts{
		Rancher: cc.RancherFacts{ServerURL: "https://r", Version: "v2.14.1", SystemDefaultRegistry: "reg"},
		Cluster: cc.ClusterFacts{
			ID: "c-m-1", DisplayName: "east", IsLocal: true, Type: cc.ClusterTypeRKE2,
			KubernetesVersion: "v1.34.2+rke2r1", WindowsWorkers: 1, LinuxWorkers: 3,
			PrivateRegistryURL: "creg", SystemProjectID: "p-1",
			AvailableCPUCores: f64(2.5), AvailableMemoryBytes: f64(1024),
			InstalledGVRs: []string{"a.b/v1"},
		},
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"rancher":{"serverURL":"https://r","version":"v2.14.1","systemDefaultRegistry":"reg"},` +
		`"cluster":{"id":"c-m-1","displayName":"east","isLocal":true,"type":"rke2","kubernetesVersion":"v1.34.2+rke2r1",` +
		`"windowsWorkers":1,"linuxWorkers":3,"privateRegistryURL":"creg","systemProjectID":"p-1",` +
		`"availableCPUCores":2.5,"availableMemoryBytes":1024,"installedGVRs":["a.b/v1"]}}`
	if string(b) != want {
		t.Errorf("Facts JSON changed:\n got %s\nwant %s", b, want)
	}

	var back cc.Facts
	if err := json.Unmarshal(b, &back); err != nil || !reflect.DeepEqual(back, f) {
		t.Errorf("round trip: %+v, %v", back, err)
	}
}

// nil InstalledGVRs means unknown (check skipped); [] means none installed (check runs).
func TestInstalledGVRsNullVersusEmpty(t *testing.T) {
	for _, tc := range []struct {
		gvrs []string
		want string
	}{{nil, "null"}, {[]string{}, "[]"}} {
		b, _ := json.Marshal(cc.ClusterFacts{InstalledGVRs: tc.gvrs})
		var back cc.ClusterFacts
		if err := json.Unmarshal(b, &back); err != nil {
			t.Fatal(err)
		}
		if got := string(b); got != `{"installedGVRs":`+tc.want+`}` {
			t.Errorf("marshal %#v = %s", tc.gvrs, got)
		}
		if (back.InstalledGVRs == nil) != (tc.gvrs == nil) {
			t.Errorf("%s decoded as %#v", tc.want, back.InstalledGVRs)
		}
	}
}

func TestResultJSONFormat(t *testing.T) {
	c := chart()
	c.Annotations = map[string]string{cc.AnnotationAutoInstall: "demo-crd=match", cc.AnnotationNamespace: "ns"}
	res := mustResolve(t, cc.Input{Operation: cc.Install, Facts: facts(), Chart: c, Namespace: "default"})

	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]any
	if err := json.Unmarshal(b, &generic); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"values", "injections", "dependencies", "target", "diagnostics", "record"} {
		if _, ok := generic[k]; !ok {
			t.Errorf("Result JSON lacks %q: %s", k, b)
		}
	}
	inj := generic["injections"].([]any)[0].(map[string]any)
	for _, k := range []string{"path", "value", "ruleID", "mode"} {
		if _, ok := inj[k]; !ok {
			t.Errorf("Injection JSON lacks %q: %v", k, inj)
		}
	}
	target := generic["target"].(map[string]any)
	if target["namespace"] != "ns" || target["namespaceForced"] != true {
		t.Errorf("target = %v", target)
	}
	dep := generic["dependencies"].([]any)[0].(map[string]any)
	for _, k := range []string{"name", "version", "releaseName", "repo", "values", "resolved", "ruleID"} {
		if _, ok := dep[k]; !ok {
			t.Errorf("Dependency JSON lacks %q: %v", k, dep)
		}
	}

	var back cc.Result
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Target != res.Target || len(back.Injections) != len(res.Injections) || !reflect.DeepEqual(back.Record, res.Record) {
		t.Errorf("round trip lost data:\n%+v\n%+v", back, res)
	}
}
