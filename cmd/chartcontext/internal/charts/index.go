package charts

import (
	"context"
	"errors"
	"fmt"
	"strings"

	cc "github.com/susesamu/rancher-chart-context"
)

// Index resolves dependency charts next to the main chart (see Sibling), or from explicit
// overrides (--dependency NAME=REF).
type Index struct {
	Ctx       context.Context
	Fetcher   *Fetcher
	MainRef   string
	Overrides map[string]string

	files map[string]string // dependency name -> local file, for installing it later
}

// File returns the local file of a dependency the index found ("" if none).
func (i *Index) File(name string) string { return i.files[name] }

var _ cc.ChartIndex = (*Index)(nil)

// Ref returns where dependency name is fetched from, or "" if it can't be derived.
func (i *Index) Ref(name string) string {
	if ref, ok := i.Overrides[name]; ok {
		return ref
	}
	if i.Fetcher.RepoURL != "" {
		return name // pulled from the same --repo
	}
	return Sibling(i.MainRef, name)
}

func (i *Index) Find(_ cc.RepoRef, name, version string) (*cc.Chart, error) {
	ref := i.Ref(name)
	if ref == "" {
		return nil, fmt.Errorf("cannot locate dependency %s for %s; pass --dependency %s=REF", name, i.MainRef, name)
	}
	c, file, err := i.Fetcher.Load(i.Ctx, ref, version)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, nil // reported by the rule as a missing dependency
		}
		return nil, err
	}
	if i.files == nil {
		i.files = map[string]string{}
	}
	i.files[name] = file
	return &c, nil
}

func (i *Index) FindProviding(cc.RepoRef, string) (*cc.Chart, error) {
	return nil, errors.New("catalog.cattle.io/auto-install-gvr is not supported by the CLI yet")
}
