// Package testutil provides a fake Rancher API, kubeconfigs, chart archives and a fake helm
// binary for the CLI tests.
package testutil

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const (
	Token     = "token-abc:secret"
	ClusterID = "c-m-abc12"
)

// ChartsDir is the directory with the fixture charts (demo, demo-crd).
func ChartsDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "testdata", "charts")
}

// Rancher is a fake Rancher API. Objects are served as JSON by path ("/v1/..."); Forbidden
// paths return 403. Requests without the bearer token get 401.
type Rancher struct {
	*httptest.Server
	mu        sync.Mutex
	Objects   map[string]any
	Forbidden map[string]bool
	Seen      []string // request paths, in order
}

// NewRancher returns a fake Rancher with an RKE2 downstream cluster an owner can fully read.
func NewRancher(t *testing.T) *Rancher {
	t.Helper()
	r := &Rancher{
		Forbidden: map[string]bool{},
		Objects: map[string]any{
			"/v1/management.cattle.io.settings/server-url":              map[string]any{"value": "https://rancher.example.com"},
			"/v1/management.cattle.io.settings/server-version":          map[string]any{"value": "", "default": "v2.14.1"},
			"/v1/management.cattle.io.settings/system-default-registry": map[string]any{"value": ""},
			"/v1/management.cattle.io.clusters/" + ClusterID: map[string]any{
				"metadata": map[string]any{"name": ClusterID},
				"spec":     map[string]any{"displayName": "prod-east", "fleetWorkspaceName": "fleet-default"},
				"status": map[string]any{
					"provider": "rke2", "driver": "rke2",
					"version":          map[string]any{"gitVersion": "v1.34.2+rke2r1"},
					"linuxWorkerCount": 3,
					"allocatable":      map[string]any{"cpu": "8", "memory": "16Gi"},
					"requested":        map[string]any{"cpu": "2500m", "memory": "4Gi"},
				},
			},
			"/v1/provisioning.cattle.io.clusters/fleet-default/prod-east": map[string]any{
				"spec": map[string]any{"rkeConfig": map[string]any{
					"machineSelectorConfig": []any{map[string]any{"config": map[string]any{"system-default-registry": "registry.example.com"}}},
				}},
				"status": map[string]any{"clusterName": ClusterID},
			},
			// Like the real Steve API, the list holds every project (labelSelector is ignored).
			"/v1/management.cattle.io.projects/" + ClusterID: map[string]any{
				"data": []any{
					map[string]any{"metadata": map[string]any{"name": "p-dflt1", "labels": map[string]any{"authz.management.cattle.io/default-project": "true"}}},
					map[string]any{"metadata": map[string]any{"name": "p-sys01", "labels": map[string]any{"authz.management.cattle.io/system-project": "true"}}},
				},
			},
		},
	}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.Close)
	return r
}

func (r *Rancher) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.Seen = append(r.Seen, req.URL.Path)
	obj, ok := r.Objects[req.URL.Path]
	forbidden := r.Forbidden[req.URL.Path]
	r.mu.Unlock()
	switch {
	case req.Header.Get("Authorization") != "Bearer "+Token:
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	case forbidden:
		http.Error(w, "forbidden", http.StatusForbidden)
	case !ok:
		http.NotFound(w, req)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(obj)
	}
}

// Kubeconfig writes a Rancher-style kubeconfig for server (https://<host>/k8s/clusters/<id>)
// using the bearer token, and returns its path.
func Kubeconfig(t *testing.T, rancherURL string) string {
	t.Helper()
	return WriteKubeconfig(t, fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: prod-east
  cluster:
    server: %s/k8s/clusters/%s
    insecure-skip-tls-verify: true
users:
- name: prod-east
  user:
    token: %q
contexts:
- name: prod-east
  context: {cluster: prod-east, user: prod-east}
current-context: prod-east
`, rancherURL, ClusterID, Token))
}

// WriteKubeconfig writes content to a temp kubeconfig file and returns its path.
func WriteKubeconfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Tgz packs chart directory src into dst as helm package does (top-level directory named after
// the chart directory).
func Tgz(t *testing.T, src, dst string) {
	t.Helper()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	base := filepath.Base(src)
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		hdr := &tar.Header{Name: base + "/" + filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(b))}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err = tw.Write(b)
		return err
	})
	if err == nil {
		err = tw.Close()
	}
	if err == nil {
		err = gz.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
}

// FakeHelm writes a helm stand-in and returns its path and the file it logs calls to.
//   - "helm env" prints HELM_REPOSITORY_CONFIG pointing at a repositories file that maps
//     repo "rancher-charts" to https://charts.rancher.io and "other" to https://charts.example.com.
//   - "helm pull <repo>/<name> --destination DIR" copies <name>.tgz built from ChartsDir();
//     unknown charts fail with "not found".
func FakeHelm(t *testing.T) (bin, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake helm is a shell script")
	}
	dir := t.TempDir()
	archives := filepath.Join(dir, "archives")
	if err := os.Mkdir(archives, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(ChartsDir())
	for _, e := range entries {
		Tgz(t, filepath.Join(ChartsDir(), e.Name()), filepath.Join(archives, e.Name()+".tgz"))
	}
	repos := filepath.Join(dir, "repositories.yaml")
	if err := os.WriteFile(repos, []byte(`repositories:
- name: rancher-charts
  url: https://charts.rancher.io
- name: other
  url: https://charts.example.com
`), 0o644); err != nil {
		t.Fatal(err)
	}
	log = filepath.Join(dir, "calls.log")
	script := fmt.Sprintf(`#!/bin/sh
echo "$@" >> %[1]q
case "$1" in
env) echo 'HELM_REPOSITORY_CONFIG="%[2]s"' ;;
pull)
  ref="$2"; dest=""; shift 2
  while [ $# -gt 0 ]; do [ "$1" = "--destination" ] && dest="$2"; shift; done
  name="${ref##*/}"
  if [ ! -f %[3]q/"$name".tgz ]; then echo "Error: chart \"$name\" not found" >&2; exit 1; fi
  cp %[3]q/"$name".tgz "$dest"/ ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac
`, log, repos, archives)
	bin = filepath.Join(dir, "helm")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, log
}

// Calls returns the logged helm invocations.
func Calls(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}
