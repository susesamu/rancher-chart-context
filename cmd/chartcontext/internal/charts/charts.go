// Package charts fetches charts (local path or helm pull) and reads them into chartcontext.Chart.
package charts

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/helmexec"
	"sigs.k8s.io/yaml"
)

// Fetcher loads charts. PullArgs are passed to every helm pull (auth, TLS, --devel).
type Fetcher struct {
	Helm     helmexec.Helm
	PullArgs []string
	TempDir  string
	// RepoURL is helm's --repo: charts are then plain names in that repository.
	RepoURL string
	// RancherSource marks every chart as coming from a Rancher repo (for mirrored repos).
	RancherSource bool
	// Verify checks provenance: helm pull --verify for downloads, helm verify for local archives.
	Verify  bool
	Keyring string

	repoURLs map[string]string // helm repo name -> URL, loaded on first use
}

// Load fetches ref at version ("" = latest) and reads it. It returns the chart and its local
// file: ref itself for local paths, or the pulled archive.
func (f *Fetcher) Load(ctx context.Context, ref, version string) (cc.Chart, string, error) {
	file := ref
	if fi, err := os.Stat(ref); err != nil {
		if file, err = f.pull(ctx, ref, version); err != nil {
			return cc.Chart{}, "", err
		}
	} else if f.Verify {
		if fi.IsDir() {
			return cc.Chart{}, "", fmt.Errorf("--verify needs a chart archive with its .prov file, not a directory: %s", ref)
		}
		args := []string{"verify", ref}
		if f.Keyring != "" {
			args = append(args, "--keyring="+f.Keyring)
		}
		if _, err := f.Helm.Run(ctx, args...); err != nil {
			return cc.Chart{}, "", err
		}
	}
	c, err := Read(file)
	if err != nil {
		return cc.Chart{}, "", err
	}
	c.Repo, err = f.repo(ctx, ref)
	return c, file, err
}

// Archive returns a .tgz for file: the file itself, or `helm package` of a chart directory (which
// honors .helmignore).
func (f *Fetcher) Archive(ctx context.Context, file string) (string, error) {
	fi, err := os.Stat(file)
	if err != nil || !fi.IsDir() {
		return file, err
	}
	dir, err := os.MkdirTemp(f.TempDir, "package-")
	if err != nil {
		return "", err
	}
	if _, err := f.Helm.Run(ctx, "package", file, "--destination", dir); err != nil {
		return "", err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.tgz"))
	if len(files) != 1 {
		return "", fmt.Errorf("helm package %s: expected one archive, found %d", file, len(files))
	}
	return files[0], nil
}

// pull runs helm pull into a fresh directory and returns the archive path.
func (f *Fetcher) pull(ctx context.Context, ref, version string) (string, error) {
	dir, err := os.MkdirTemp(f.TempDir, "pull-")
	if err != nil {
		return "", err
	}
	args := append([]string{"pull", ref, "--destination", dir}, f.PullArgs...)
	if version != "" {
		args = append(args, "--version", version)
	}
	if _, err := f.Helm.Run(ctx, args...); err != nil {
		return "", err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.tgz"))
	if err != nil || len(files) != 1 {
		return "", fmt.Errorf("helm pull %s: expected one archive in %s, found %d", ref, dir, len(files))
	}
	return files[0], nil
}

// repo describes where ref comes from, using the UI's rule for Rancher repos: a host of
// rancher.io or *.rancher.io.
func (f *Fetcher) repo(ctx context.Context, ref string) (cc.RepoRef, error) {
	r := cc.RepoRef{IsRancherRepo: f.RancherSource}
	repoURL := ""
	switch {
	case isLocal(ref):
		return r, nil
	case f.RepoURL != "":
		repoURL = f.RepoURL
	case strings.Contains(ref, "://"):
		repoURL = ref
	default: // repo/name
		name, _, _ := strings.Cut(ref, "/")
		r.Name = name
		urls, err := f.repos(ctx)
		if err != nil {
			return r, err
		}
		repoURL = urls[name]
	}
	if u, err := url.Parse(repoURL); err == nil {
		host := strings.ToLower(u.Hostname())
		r.IsRancherRepo = r.IsRancherRepo || host == "rancher.io" || strings.HasSuffix(host, ".rancher.io")
		if r.Name == "" {
			r.Name = host
		}
	}
	return r, nil
}

func (f *Fetcher) repos(ctx context.Context) (map[string]string, error) {
	if f.repoURLs != nil {
		return f.repoURLs, nil
	}
	f.repoURLs = map[string]string{}
	env, err := f.Helm.Env(ctx)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(env["HELM_REPOSITORY_CONFIG"])
	if errors.Is(err, os.ErrNotExist) {
		return f.repoURLs, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Repositories []struct{ Name, URL string } `json:"repositories"`
	}
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, fmt.Errorf("helm repositories file: %w", err)
	}
	for _, r := range cfg.Repositories {
		f.repoURLs[r.Name] = r.URL
	}
	return f.repoURLs, nil
}

func isLocal(ref string) bool {
	_, err := os.Stat(ref)
	return err == nil
}

// Sibling returns the reference of chart name in the same repo as ref: "repo/x" -> "repo/name",
// "oci://host/path/x" -> "oci://host/path/name". It returns "" for local paths and URLs.
func Sibling(ref, name string) string {
	switch {
	case strings.HasPrefix(ref, "oci://"):
		return ref[:strings.LastIndex(ref, "/")+1] + name
	case strings.Contains(ref, "://") || isLocal(ref):
		return ""
	}
	if repo, _, ok := strings.Cut(ref, "/"); ok {
		return repo + "/" + name
	}
	return ""
}

// Read reads Chart.yaml and values.yaml from a chart directory or .tgz archive.
func Read(file string) (cc.Chart, error) {
	var chartYAML, valuesYAML []byte
	if fi, err := os.Stat(file); err != nil {
		return cc.Chart{}, err
	} else if fi.IsDir() {
		if chartYAML, err = os.ReadFile(filepath.Join(file, "Chart.yaml")); err != nil {
			return cc.Chart{}, err
		}
		valuesYAML, _ = os.ReadFile(filepath.Join(file, "values.yaml"))
	} else if chartYAML, valuesYAML, err = readArchive(file); err != nil {
		return cc.Chart{}, err
	}

	var meta struct {
		Name        string            `json:"name"`
		Version     string            `json:"version"`
		KubeVersion string            `json:"kubeVersion"`
		Annotations map[string]string `json:"annotations"`
	}
	if err := yaml.Unmarshal(chartYAML, &meta); err != nil {
		return cc.Chart{}, fmt.Errorf("%s: Chart.yaml: %w", file, err)
	}
	if meta.Name == "" {
		return cc.Chart{}, fmt.Errorf("%s: Chart.yaml has no name", file)
	}
	vals := map[string]any{}
	if err := yaml.Unmarshal(valuesYAML, &vals); err != nil {
		return cc.Chart{}, fmt.Errorf("%s: values.yaml: %w", file, err)
	}
	return cc.Chart{Name: meta.Name, Version: meta.Version, KubeVersion: meta.KubeVersion, Annotations: meta.Annotations, Values: vals}, nil
}

// readArchive returns the top-level Chart.yaml and values.yaml (<dir>/Chart.yaml), not subcharts'.
func readArchive(file string) (chartYAML, valuesYAML []byte, err error) {
	fh, err := os.Open(file)
	if err != nil {
		return nil, nil, err
	}
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", file, err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file, err)
		}
		dir, base := path.Split(path.Clean(h.Name))
		if strings.Count(dir, "/") != 1 {
			continue
		}
		switch base {
		case "Chart.yaml":
			chartYAML, err = io.ReadAll(tr)
		case "values.yaml":
			valuesYAML, err = io.ReadAll(tr)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	if chartYAML == nil {
		return nil, nil, fmt.Errorf("%s: no Chart.yaml", file)
	}
	return chartYAML, valuesYAML, nil
}
