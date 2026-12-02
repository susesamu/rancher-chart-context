package charts

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/helmexec"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/testutil"
)

func checkDemo(t *testing.T, c cc.Chart) {
	t.Helper()
	if c.Name != "demo" || c.Version != "1.2.0" || c.KubeVersion != ">= 1.30.0-0" {
		t.Errorf("metadata = %s %s %q", c.Name, c.Version, c.KubeVersion)
	}
	if c.Annotation(cc.AnnotationNamespace) != "demo-system" {
		t.Errorf("annotations from the wrong Chart.yaml: %v", c.Annotations)
	}
	if c.Values["replicas"] != float64(1) {
		t.Errorf("values = %v", c.Values)
	}
}

func TestReadDirAndArchive(t *testing.T) {
	dir := filepath.Join(testutil.ChartsDir(), "demo")
	c, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	checkDemo(t, c)

	tgz := filepath.Join(t.TempDir(), "demo-1.2.0.tgz")
	testutil.Tgz(t, dir, tgz) // includes charts/sub/Chart.yaml, which must be ignored
	if c, err = Read(tgz); err != nil {
		t.Fatal(err)
	}
	checkDemo(t, c)

	crd, err := Read(filepath.Join(testutil.ChartsDir(), "demo-crd"))
	if err != nil || len(crd.Values) != 0 {
		t.Errorf("chart without values.yaml: %+v, %v", crd, err)
	}
	if _, err := Read(t.TempDir()); err == nil {
		t.Error("a directory without Chart.yaml must fail")
	}
}

func TestSibling(t *testing.T) {
	for ref, want := range map[string]string{
		"rancher-charts/rancher-monitoring":     "rancher-charts/x",
		"oci://registry.example.com/charts/mon": "oci://registry.example.com/charts/x",
		"https://example.com/mon-1.0.0.tgz":     "",
		testutil.ChartsDir():                    "",
		"no-slash":                              "",
	} {
		if got := Sibling(ref, "x"); got != want {
			t.Errorf("Sibling(%q) = %q, want %q", ref, got, want)
		}
	}
}

func TestFetcherPullAndRepoDetection(t *testing.T) {
	bin, log := testutil.FakeHelm(t)
	f := &Fetcher{Helm: helmexec.Helm{Bin: bin}, PullArgs: []string{"--devel"}, TempDir: t.TempDir()}
	ctx := context.Background()

	c, _, err := f.Load(ctx, "rancher-charts/demo", "1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	checkDemo(t, c)
	if c.Repo != (cc.RepoRef{Name: "rancher-charts", IsRancherRepo: true}) {
		t.Errorf("repo = %+v", c.Repo)
	}
	calls := testutil.Calls(t, log)
	if !strings.HasPrefix(calls[0], "pull rancher-charts/demo --destination ") || !strings.HasSuffix(calls[0], "--devel --version 1.2.0") {
		t.Errorf("helm pull call = %q", calls[0])
	}

	if c, _, err = f.Load(ctx, "other/demo", ""); err != nil || c.Repo.IsRancherRepo {
		t.Errorf("non-Rancher repo: %+v, %v", c.Repo, err)
	}
	f.RancherSource = true
	if c, _, _ = f.Load(ctx, "other/demo", ""); !c.Repo.IsRancherRepo {
		t.Error("--rancher-source must mark the repo as Rancher")
	}
	if _, _, err := f.Load(ctx, "rancher-charts/missing", ""); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing chart: %v", err)
	}
}

func TestIndex(t *testing.T) {
	bin, _ := testutil.FakeHelm(t)
	f := &Fetcher{Helm: helmexec.Helm{Bin: bin}, TempDir: t.TempDir()}
	i := &Index{Ctx: context.Background(), Fetcher: f, MainRef: "rancher-charts/demo"}

	c, err := i.Find(cc.RepoRef{}, "demo-crd", "1.2.0")
	if err != nil || c == nil || c.Name != "demo-crd" {
		t.Fatalf("Find = %+v, %v", c, err)
	}
	if c, err := i.Find(cc.RepoRef{}, "missing-crd", ""); c != nil || err != nil {
		t.Errorf("missing dependency must be (nil, nil), got %+v, %v", c, err)
	}

	local := &Index{Ctx: context.Background(), Fetcher: f, MainRef: testutil.ChartsDir()}
	if _, err := local.Find(cc.RepoRef{}, "demo-crd", ""); err == nil || !strings.Contains(err.Error(), "--dependency demo-crd=") {
		t.Errorf("want a --dependency hint, got %v", err)
	}
	local.Overrides = map[string]string{"demo-crd": filepath.Join(testutil.ChartsDir(), "demo-crd")}
	if c, err := local.Find(cc.RepoRef{}, "demo-crd", ""); err != nil || c.Name != "demo-crd" {
		t.Errorf("override: %+v, %v", c, err)
	}
}

func TestRepoFlag(t *testing.T) {
	bin, log := testutil.FakeHelm(t)
	f := &Fetcher{Helm: helmexec.Helm{Bin: bin}, PullArgs: []string{"--repo=https://charts.rancher.io"}, TempDir: t.TempDir(), RepoURL: "https://charts.rancher.io"}
	c, _, err := f.Load(context.Background(), "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	if !c.Repo.IsRancherRepo || c.Repo.Name != "charts.rancher.io" {
		t.Errorf("repo = %+v", c.Repo)
	}
	if ref := (&Index{Fetcher: f, MainRef: "demo"}).Ref("demo-crd"); ref != "demo-crd" {
		t.Errorf("dependency ref with --repo = %q", ref)
	}
	if calls := testutil.Calls(t, log); len(calls) != 1 || !strings.Contains(calls[0], "--repo=https://charts.rancher.io") {
		t.Errorf("calls = %v", calls)
	}
}

func TestWithAnnotations(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "demo.tgz"), filepath.Join(dir, "out.tgz")
	testutil.Tgz(t, filepath.Join(testutil.ChartsDir(), "demo"), src)
	if err := WithAnnotations(src, dst, map[string]string{cc.AnnotationRecord: `{"v":1}`}); err != nil {
		t.Fatal(err)
	}
	c, err := Read(dst)
	if err != nil {
		t.Fatal(err)
	}
	if c.Annotation(cc.AnnotationRecord) != `{"v":1}` || c.Annotation(cc.AnnotationNamespace) != "demo-system" {
		t.Errorf("annotations = %v", c.Annotations)
	}
	if c.Values["replicas"] != float64(1) || c.Version != "1.2.0" {
		t.Errorf("chart content changed: %+v", c)
	}
	// The subchart's Chart.yaml is left alone.
	_, _, sub, err := readEntry(t, dst, "demo/charts/sub/Chart.yaml")
	if err != nil || strings.Contains(sub, "chartcontext") {
		t.Errorf("subchart Chart.yaml modified: %q %v", sub, err)
	}
}

// readEntry returns one file from an archive.
func readEntry(t *testing.T, archive, name string) (string, int64, string, error) {
	t.Helper()
	f, err := os.Open(archive)
	if err != nil {
		return "", 0, "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", 0, "", err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return "", 0, "", err
		}
		if h.Name == name {
			b, _ := io.ReadAll(tr)
			return h.Name, h.Size, string(b), nil
		}
	}
}

func TestArchiveAndVerify(t *testing.T) {
	bin, _ := testutil.FakeHelm(t)
	f := &Fetcher{Helm: helmexec.Helm{Bin: bin}, TempDir: t.TempDir()}
	tgz, err := f.Archive(context.Background(), filepath.Join(testutil.ChartsDir(), "demo"))
	if err != nil || filepath.Base(tgz) != "demo-1.2.0.tgz" {
		t.Fatalf("Archive(dir) = %q, %v", tgz, err)
	}
	if same, _ := f.Archive(context.Background(), tgz); same != tgz {
		t.Errorf("Archive(tgz) = %q", same)
	}

	f.Verify = true
	if _, _, err := f.Load(context.Background(), tgz, ""); err == nil {
		t.Error("--verify without a .prov file must fail")
	}
	_ = os.WriteFile(tgz+".prov", []byte("sig"), 0o644)
	if _, _, err := f.Load(context.Background(), tgz, ""); err != nil {
		t.Errorf("verified archive: %v", err)
	}
	if _, _, err := f.Load(context.Background(), filepath.Join(testutil.ChartsDir(), "demo"), ""); err == nil {
		t.Error("--verify on a directory must fail")
	}
}
