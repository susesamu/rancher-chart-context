package rules

import (
	"fmt"
	"strings"

	cc "github.com/susesamu/rancher-chart-context"
)

// AutoInstall installs the charts in catalog.cattle.io/auto-install before the main chart.
// Entries are "name" (latest), "name=version", or "name=match" (the main chart's version;
// "matching" and "name=" mean the same).
var AutoInstall cc.Rule = rule{
	id:    idAutoInstall,
	match: hasAnnotation(cc.AnnotationAutoInstall),
	apply: func(p *cc.Plan) error {
		in := p.Input()
		entries, bad := parseAutoInstall(in.Chart.Annotation(cc.AnnotationAutoInstall))
		for _, b := range bad {
			p.Warn("", fmt.Sprintf("ignoring malformed %s entry %q", cc.AnnotationAutoInstall, b))
		}
		for _, e := range entries {
			version := e.version
			if e.match {
				version = in.Chart.Version
			}
			dep := cc.Dependency{Name: e.name, Version: version, ReleaseName: e.name, Repo: in.Chart.Repo}
			if in.Index != nil {
				found, err := in.Index.Find(in.Chart.Repo, e.name, version)
				if err != nil {
					return fmt.Errorf("look up %s %q: %w", e.name, version, err)
				}
				if found == nil {
					p.Warn("", fmt.Sprintf("chart requires %s but no matching chart was found", strings.TrimSpace(e.name+" "+version)))
					continue
				}
				dep = resolved(found, in.Chart.Repo)
			}
			dep.Values = map[string]any{}
			for k, v := range in.DependencyValues[e.name] {
				dep.Values[k] = v
			}
			addWithGlobal(p, dep)
		}
		return nil
	},
}

// AutoInstallGVR installs the chart providing each GVR in catalog.cattle.io/auto-install-gvr.
// It blocks when nothing provides one.
var AutoInstallGVR cc.Rule = rule{
	id:    idAutoInstallGVR,
	match: hasAnnotation(cc.AnnotationAutoInstallGVR),
	apply: func(p *cc.Plan) error {
		in := p.Input()
		gvrs := splitList(in.Chart.Annotation(cc.AnnotationAutoInstallGVR))
		if in.Index == nil {
			p.Warn("", fmt.Sprintf("cannot resolve %v without a chart index; install the providing charts first", gvrs))
			return nil
		}
		for _, gvr := range gvrs {
			found, err := in.Index.FindProviding(in.Chart.Repo, gvr)
			if err != nil {
				return fmt.Errorf("look up provider of %s: %w", gvr, err)
			}
			if found == nil {
				p.Block("", fmt.Sprintf("chart requires another chart that provides %s, but none was found", gvr))
				continue
			}
			addWithGlobal(p, resolved(found, in.Chart.Repo))
		}
		return nil
	},
}

func resolved(c *cc.Chart, repo cc.RepoRef) cc.Dependency {
	name := c.Annotation(cc.AnnotationReleaseName)
	if name == "" {
		name = c.Name
	}
	return cc.Dependency{Name: c.Name, Version: c.Version, ReleaseName: name, Repo: repo, Resolved: true}
}

// addWithGlobal replaces the dependency's global with the main chart's resolved one.
func addWithGlobal(p *cc.Plan, d cc.Dependency) {
	if d.Values == nil {
		d.Values = map[string]any{}
	}
	delete(d.Values, "global")
	if g, ok := p.Get("global"); ok {
		d.Values["global"] = g
	}
	p.AddDependency(d)
}

type autoInstallEntry struct {
	name, version string
	match         bool
}

// parseAutoInstall returns the valid entries and the malformed ones.
func parseAutoInstall(s string) (entries []autoInstallEntry, bad []string) {
	for _, raw := range splitList(s) {
		name, version, hasEq := strings.Cut(raw, "=")
		name, version = strings.TrimSpace(name), strings.TrimSpace(version)
		if name == "" || strings.Contains(version, "=") {
			bad = append(bad, raw)
			continue
		}
		e := autoInstallEntry{name: name, version: version}
		if v := strings.ToLower(version); hasEq && (v == "" || v == "match" || v == "matching") {
			e.match, e.version = true, ""
		}
		entries = append(entries, e)
	}
	return entries, bad
}
