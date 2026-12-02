package kube

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/testutil"
)

func TestParseServer(t *testing.T) {
	for server, want := range map[string][2]string{
		"https://rancher.example.com/k8s/clusters/c-m-abc12":       {"https://rancher.example.com", "c-m-abc12"},
		"https://rancher.example.com/k8s/clusters/local/":          {"https://rancher.example.com", "local"},
		"https://example.com/rancher/k8s/clusters/c-xyz12":         {"https://example.com/rancher", "c-xyz12"},
		"https://10.0.0.1:6443":                                    {"", ""},
		"https://rancher.example.com/k8s/clusters/":                {"", ""},
		"https://rancher.example.com/k8s/clusters/c-1/api/v1/pods": {"", ""},
	} {
		base, id, ok := ParseServer(server)
		got := [2]string{}
		if ok {
			got = [2]string{base.String(), id}
		}
		if got != want {
			t.Errorf("ParseServer(%q) = %v, want %v", server, got, want)
		}
	}
}

// The client built from a Rancher kubeconfig sends the context's token to the Rancher API.
func TestResolveTokenKubeconfig(t *testing.T) {
	r := testutil.NewRancher(t)
	target, err := Resolve(Options{Kubeconfig: testutil.Kubeconfig(t, r.URL)})
	if err != nil {
		t.Fatal(err)
	}
	if target.RancherURL.String() != r.URL || target.ClusterID != testutil.ClusterID {
		t.Fatalf("target = %s %s", target.RancherURL, target.ClusterID)
	}
	resp, err := target.HTTP.Get(r.URL + "/v1/management.cattle.io.settings/server-url")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("status %d: token not sent", resp.StatusCode)
	}
}

// Rancher kubeconfigs may use an exec plugin (rancher token) instead of an embedded token.
func TestResolveExecPluginKubeconfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec plugin is a shell script")
	}
	var gotAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { gotAuth = r.Header.Get("Authorization") }))
	defer srv.Close()

	plugin := filepath.Join(t.TempDir(), "rancher")
	_ = os.WriteFile(plugin, []byte(`#!/bin/sh
echo '{"apiVersion":"client.authentication.k8s.io/v1beta1","kind":"ExecCredential","status":{"token":"exec-token"}}'
`), 0o755)
	kc := testutil.WriteKubeconfig(t, fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: c
  cluster: {server: %s/k8s/clusters/c-1, insecure-skip-tls-verify: true}
users:
- name: u
  user:
    exec:
      apiVersion: client.authentication.k8s.io/v1beta1
      command: %s
      args: [token]
      interactiveMode: Never
contexts:
- name: c
  context: {cluster: c, user: u}
current-context: c
`, srv.URL, plugin))
	target, err := Resolve(Options{Kubeconfig: kc})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := target.HTTP.Get(srv.URL + "/v1/x")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if gotAuth != "Bearer exec-token" {
		t.Errorf("Authorization = %q, want the exec plugin's token", gotAuth)
	}
}

const aceKubeconfig = `apiVersion: v1
kind: Config
clusters:
- name: prod
  cluster: {server: https://rancher.example.com/k8s/clusters/c-m-abc12}
- name: prod-node1
  cluster: {server: https://10.0.0.1:6443}
- name: other
  cluster: {server: https://rancher.example.com/k8s/clusters/c-m-zzz99}
users:
- name: u
  user: {token: t}
contexts:
- name: prod
  context: {cluster: prod, user: u}
- name: prod-node1
  context: {cluster: prod-node1, user: u}
- name: other
  context: {cluster: other, user: u}
current-context: prod-node1
`

// An authorized cluster endpoint context ("<cluster>-<node>") uses its Rancher context.
func TestResolveACEContext(t *testing.T) {
	target, err := Resolve(Options{Kubeconfig: testutil.WriteKubeconfig(t, aceKubeconfig)})
	if err != nil {
		t.Fatal(err)
	}
	if target.Context != "prod" || target.ClusterID != "c-m-abc12" || target.RancherURL.Host != "rancher.example.com" {
		t.Errorf("target = %+v", target)
	}
}

func TestResolveNonRancherKubeconfig(t *testing.T) {
	kc := testutil.WriteKubeconfig(t, `apiVersion: v1
kind: Config
clusters:
- name: k
  cluster: {server: https://10.0.0.1:6443}
users:
- name: u
  user: {token: t}
contexts:
- name: k
  context: {cluster: k, user: u}
current-context: k
`)
	_, err := Resolve(Options{Kubeconfig: kc})
	if err == nil || !strings.Contains(err.Error(), "--rancher-url") {
		t.Errorf("want a hint to pass --rancher-url, got %v", err)
	}
	target, err := Resolve(Options{Kubeconfig: kc, RancherURL: "https://rancher.example.com/", ClusterID: "local"})
	if err != nil || target.RancherURL.String() != "https://rancher.example.com" || target.ClusterID != "local" {
		t.Errorf("overrides: %+v, %v", target, err)
	}
	if _, err := Resolve(Options{Kubeconfig: kc, Context: "missing"}); err == nil {
		t.Error("missing context must fail")
	}
}
