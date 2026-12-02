// Package facts reads and writes facts files: the library's JSON form of chartcontext.Facts.
// YAML is accepted too.
package facts

import (
	"fmt"
	"os"

	cc "github.com/susesamu/rancher-chart-context"
	"sigs.k8s.io/yaml"
)

// Load reads a facts file in JSON or YAML. Unknown fields are rejected to catch typos.
func Load(path string) (cc.Facts, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return cc.Facts{}, err
	}
	var f cc.Facts
	if err := yaml.UnmarshalStrict(b, &f); err != nil {
		return cc.Facts{}, fmt.Errorf("facts file %s: %w", path, err)
	}
	return f, nil
}
