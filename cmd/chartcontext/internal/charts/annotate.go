package charts

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"sigs.k8s.io/yaml"
)

// WithAnnotations copies archive to dst, adding annotations to the top-level Chart.yaml (not
// subcharts'), as Rancher's catalog API does with the request annotations.
func WithAnnotations(archive, dst string, annotations map[string]string) error {
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return fmt.Errorf("%s: %w", archive, err)
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	gzw := gzip.NewWriter(out)
	tw := tar.NewWriter(gzw)

	tr := tar.NewReader(gz)
	found := false
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("%s: %w", archive, err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return err
		}
		if dir, base := path.Split(path.Clean(h.Name)); base == "Chart.yaml" && strings.Count(dir, "/") == 1 {
			if body, err = addAnnotations(body, annotations); err != nil {
				return fmt.Errorf("%s: %w", archive, err)
			}
			h.Size = int64(len(body))
			found = true
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(body); err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("%s: no Chart.yaml", archive)
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gzw.Close()
}

func addAnnotations(chartYAML []byte, annotations map[string]string) ([]byte, error) {
	var meta map[string]any
	if err := yaml.Unmarshal(chartYAML, &meta); err != nil {
		return nil, fmt.Errorf("Chart.yaml: %w", err)
	}
	ann, _ := meta["annotations"].(map[string]any)
	if ann == nil {
		ann = map[string]any{}
	}
	for k, v := range annotations {
		ann[k] = v
	}
	meta["annotations"] = ann
	return yaml.Marshal(meta)
}
