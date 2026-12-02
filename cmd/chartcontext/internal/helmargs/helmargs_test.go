package helmargs

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	a, err := Parse([]string{
		"rancher-monitoring", "rancher-charts/rancher-monitoring",
		"-n", "cattle-monitoring-system", "--kube-context=prod",
		"-f", "a.yaml", "--values=b.yaml", "--set", "x=1", "--set-string", "y=2", "--reuse-values",
		"--version", "109.0.6", "--repo=https://charts.rancher.io", "--verify", "--devel",
		"--wait", "--timeout", "5m", "--create-namespace", "--description", "my install", "--atomic",
		"--facts", "facts.yaml", "--dependency", "a=b", "--dependency=c=d", "--no-record", "--strict=false",
		"--some-new-flag=v", "--another-bool",
		"--", "--post-renderer", "./x",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Positionals, []string{"rancher-monitoring", "rancher-charts/rancher-monitoring"}) {
		t.Errorf("positionals = %v", a.Positionals)
	}
	for name, want := range map[string]string{
		"namespace": "cattle-monitoring-system", "kube-context": "prod", "version": "109.0.6",
		"repo": "https://charts.rancher.io", "facts": "facts.yaml",
	} {
		if got := a.String(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	if !reflect.DeepEqual(a.Strings("values"), []string{"a.yaml", "b.yaml"}) || !reflect.DeepEqual(a.Strings("dependency"), []string{"a=b", "c=d"}) {
		t.Errorf("repeatable flags: %v %v", a.Strings("values"), a.Strings("dependency"))
	}
	if !a.Bool("reuse-values") || !a.Bool("verify") || !a.Bool("no-record") || a.Bool("strict") || !a.Has("strict") {
		t.Error("boolean flags")
	}
	wantForward := []string{"--kube-context=prod", "--wait", "--timeout=5m", "--create-namespace",
		"--description=my install", "--atomic", "--some-new-flag=v", "--another-bool", "--post-renderer", "./x"}
	if !reflect.DeepEqual(a.Forward, wantForward) {
		t.Errorf("Forward =\n%q\nwant\n%q", a.Forward, wantForward)
	}
	if want := []string{"--kube-context=prod", "--wait", "--timeout=5m", "--create-namespace"}; !reflect.DeepEqual(a.ForwardDeps, want) {
		t.Errorf("ForwardDeps = %q", a.ForwardDeps)
	}
	if want := []string{"--kube-context=prod"}; !reflect.DeepEqual(a.Conn, want) {
		t.Errorf("Conn = %q", a.Conn)
	}
}

func TestParseErrors(t *testing.T) {
	for _, args := range [][]string{
		{"r", "c", "--set"},           // missing value
		{"r", "c", "-x"},              // unknown shorthand
		{"r", "c", "--no-record=yes"}, // invalid boolean for an own flag
	} {
		if _, err := Parse(args); err == nil {
			t.Errorf("Parse(%q) should fail", args)
		}
	}
	// Namespace and --install are set by the CLI itself, never forwarded as given.
	a, _ := Parse([]string{"r", "c", "--namespace", "x", "--install", "--wait=false"})
	if !reflect.DeepEqual(a.Forward, []string{"--wait=false"}) || !a.Bool("install") || a.String("namespace") != "x" {
		t.Errorf("Forward = %q", a.Forward)
	}
}

func TestParseTemplateFlags(t *testing.T) {
	a, err := Parse([]string{"r", "c", "--kube-version", "1.34.2", "-a", "monitoring.coreos.com/v1", "--include-crds"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--kube-version=1.34.2", "--api-versions=monitoring.coreos.com/v1", "--include-crds"}
	if !reflect.DeepEqual(a.Positionals, []string{"r", "c"}) || !reflect.DeepEqual(a.Forward, want) || !reflect.DeepEqual(a.ForwardDeps, want) {
		t.Errorf("positionals %q forward %q deps %q", a.Positionals, a.Forward, a.ForwardDeps)
	}
}
