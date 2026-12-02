// Command fakehelm stands in for helm in tests. It logs every call to $FAKEHELM_LOG and keeps
// releases as JSON files in $FAKEHELM_STATE.
//
//	env                          prints HELM_REPOSITORY_CONFIG=$FAKEHELM_REPOS
//	pull REF --destination D     copies $FAKEHELM_ARCHIVES/<name>.tgz into D ("not found" if absent)
//	package DIR --destination D  archives a chart directory
//	verify FILE                  succeeds when FILE.prov exists
//	template REL ARCHIVE         prints a fake manifest naming the chart and its values
//	install|upgrade REL ARCHIVE  stores the release (values file and Chart.yaml annotations);
//	                             a release named "fail" fails
//	get metadata|values REL      prints the stored release as JSON
package main

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"
)

type release struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace"`
	Chart       string            `json:"chart"`
	Version     string            `json:"version"`
	Revision    int               `json:"revision"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Values      map[string]any    `json:"-"`
}

func main() {
	args := os.Args[1:]
	if f, err := os.OpenFile(os.Getenv("FAKEHELM_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	if err := run(args); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// flag returns the value of --name=v, --name v (or -short v).
func flag(args []string, name, short string) string {
	for i, a := range args {
		if v, ok := strings.CutPrefix(a, "--"+name+"="); ok {
			return v
		}
		if (a == "--"+name || short != "" && a == "-"+short) && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func has(args []string, name string) bool {
	for _, a := range args {
		if a == "--"+name {
			return true
		}
	}
	return false
}

func positionals(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--destination" || a == "--version" || a == "--namespace" || a == "-n" || a == "--values" || a == "-f" {
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") {
			out = append(out, a)
		}
	}
	return out
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("no command")
	}
	pos := positionals(args[1:])
	switch args[0] {
	case "env":
		fmt.Printf("HELM_REPOSITORY_CONFIG=%q\n", os.Getenv("FAKEHELM_REPOS"))
		return nil
	case "pull":
		name := path.Base(pos[0])
		src := filepath.Join(os.Getenv("FAKEHELM_ARCHIVES"), name+".tgz")
		if _, err := os.Stat(src); err != nil {
			return fmt.Errorf("chart %q not found", name)
		}
		return copyFile(src, filepath.Join(flag(args, "destination", ""), name+".tgz"))
	case "package":
		return packageDir(pos[0], flag(args, "destination", ""))
	case "verify":
		if _, err := os.Stat(pos[0] + ".prov"); err != nil {
			return fmt.Errorf("could not load provenance file %s.prov", pos[0])
		}
		return nil
	case "install", "upgrade":
		return installOrUpgrade(args[0], args[1:], pos)
	case "template":
		chart, version, _, err := chartMeta(pos[1])
		if err != nil {
			return err
		}
		vals, _ := os.ReadFile(flag(args, "values", "f"))
		fmt.Printf("---\n# Source: %s/templates/fake.yaml\n# release=%s namespace=%s chart=%s-%s\n", chart, pos[0], flag(args, "namespace", "n"), chart, version)
		for _, l := range strings.Split(strings.TrimSpace(string(vals)), "\n") {
			fmt.Println("# values: " + l)
		}
		return nil
	case "get":
		r, err := load(flag(args, "namespace", "n"), pos[1])
		if err != nil {
			return err
		}
		if pos[0] == "values" {
			b, _ := json.Marshal(r.Values)
			fmt.Println(string(b))
			return nil
		}
		b, _ := json.Marshal(r)
		fmt.Println(string(b))
		return nil
	}
	return fmt.Errorf("unexpected command %v", args)
}

func statePath(ns, name string) string {
	if ns == "" {
		ns = "default"
	}
	return filepath.Join(os.Getenv("FAKEHELM_STATE"), ns+"__"+name+".json")
}

func load(ns, name string) (*release, error) {
	b, err := os.ReadFile(statePath(ns, name))
	if err != nil {
		return nil, fmt.Errorf("release: not found")
	}
	var stored struct {
		release
		Values map[string]any `json:"values"`
	}
	if err := json.Unmarshal(b, &stored); err != nil {
		return nil, err
	}
	r := stored.release
	r.Values = stored.Values
	return &r, nil
}

func installOrUpgrade(cmd string, args, pos []string) error {
	name, archive, ns := pos[0], pos[1], flag(args, "namespace", "n")
	if name == "fail" {
		return fmt.Errorf("simulated failure")
	}
	prev, err := load(ns, name)
	switch {
	case cmd == "install" && err == nil:
		return fmt.Errorf("cannot re-use a name that is still in use")
	case cmd == "upgrade" && err != nil && !has(args, "install"):
		return fmt.Errorf("%q has no deployed releases", name)
	}
	chartName, version, annotations, err := chartMeta(archive)
	if err != nil {
		return err
	}
	values := map[string]any{}
	if vf := flag(args, "values", "f"); vf != "" {
		b, err := os.ReadFile(vf)
		if err != nil {
			return err
		}
		if err := yaml.Unmarshal(b, &values); err != nil {
			return err
		}
	}
	rev := 1
	if prev != nil {
		rev = prev.Revision + 1
	}
	if ns == "" {
		ns = "default"
	}
	b, _ := json.Marshal(struct {
		release
		Values map[string]any `json:"values"`
	}{release{name, ns, chartName, version, rev, annotations, nil}, values})
	return os.WriteFile(statePath(ns, name), b, 0o644)
}

func chartMeta(archive string) (name, version string, annotations map[string]string, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", "", nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", "", nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err != nil {
			return "", "", nil, fmt.Errorf("%s: no Chart.yaml", archive)
		}
		if dir, base := path.Split(path.Clean(h.Name)); base == "Chart.yaml" && strings.Count(dir, "/") == 1 {
			b, _ := io.ReadAll(tr)
			var m struct {
				Name        string            `json:"name"`
				Version     string            `json:"version"`
				Annotations map[string]string `json:"annotations"`
			}
			if err := yaml.Unmarshal(b, &m); err != nil {
				return "", "", nil, err
			}
			return m.Name, m.Version, m.Annotations, nil
		}
	}
}

func packageDir(dir, dest string) error {
	b, err := os.ReadFile(filepath.Join(dir, "Chart.yaml"))
	if err != nil {
		return err
	}
	var m struct{ Name, Version string }
	if err := yaml.Unmarshal(b, &m); err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(dest, m.Name+"-"+m.Version+".tgz"))
	if err != nil {
		return err
	}
	defer out.Close()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if err := tw.WriteHeader(&tar.Header{Name: m.Name + "/" + filepath.ToSlash(rel), Mode: 0o644, Size: int64(len(body))}); err != nil {
			return err
		}
		_, err = tw.Write(body)
		return err
	})
	if err != nil {
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
