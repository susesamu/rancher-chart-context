package rules

import (
	"fmt"
	"strings"

	cc "github.com/susesamu/rancher-chart-context"
)

// AutoInstall (D1) turns catalog.cattle.io/auto-install into dependency charts installed
// before the main chart. Source: chart.js:497-587 (fetchAutoInstallInfo),
// install.vue:1548-1568, Terraform structure_app_v2.go:81-101.
//
// The annotation is a comma-separated list of entries:
//
//	name            latest version
//	name=version    that exact version
//	name=match      the main chart's version ("matching" and an empty version mean the same)
//
// Dependencies keep the annotation's order. Each dependency gets the user's customized values
// for it (Input.DependencyValues) with "global" replaced by the main chart's resolved global,
// as the UI does. The release name is the dependency's catalog.cattle.io/release-name, else
// its chart name. Fixed (§9.1): the UI falls back to an undefined field. Dependencies are
// installed into Result.Target.Namespace.
//
// Terraform only supports a single name=version entry; the UI behavior wins.
var AutoInstall cc.Rule = rule{
	id:    ruleIDAutoInstall,
	match: hasAnnotation(cc.AnnotationAutoInstall),
	apply: applyAutoInstall,
}

type autoInstallEntry struct {
	name    string
	version string // "" means latest
	match   bool
}

// parseAutoInstall parses the annotation. Malformed entries are returned as errors so the
// rule can report them without dropping the valid ones.
func parseAutoInstall(s string) ([]autoInstallEntry, []string) {
	var (
		out  []autoInstallEntry
		errs []string
	)
	for _, raw := range strings.Split(s, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		name, version, hasEq := strings.Cut(raw, "=")
		name, version = strings.TrimSpace(name), strings.TrimSpace(version)
		if name == "" || strings.Contains(version, "=") {
			errs = append(errs, raw)
			continue
		}
		e := autoInstallEntry{name: name, version: version}
		if hasEq {
			switch strings.ToLower(version) {
			case "", "match", "matching":
				e.match, e.version = true, ""
			}
		}
		out = append(out, e)
	}
	return out, errs
}

func applyAutoInstall(p *cc.Plan) error {
	in := p.Input()
	entries, bad := parseAutoInstall(in.Chart.Annotation(cc.AnnotationAutoInstall))
	for _, b := range bad {
		p.Warn("", fmt.Sprintf("ignoring malformed %s entry %q", cc.AnnotationAutoInstall, b))
	}

	global, hasGlobal := p.Get("global")
	for _, e := range entries {
		version := e.version
		if e.match {
			version = in.Chart.Version
		}
		dep := cc.Dependency{
			Name:        e.name,
			Version:     version,
			ReleaseName: e.name,
			Repo:        in.Chart.Repo,
		}
		if in.Index != nil {
			found, err := in.Index.Find(in.Chart.Repo, e.name, version)
			if err != nil {
				return fmt.Errorf("look up %s %q: %w", e.name, version, err)
			}
			if found == nil {
				// Shown but not blocking in the UI today.
				p.Warn("", fmt.Sprintf("chart requires %s%s but no matching chart was found", e.name, versionSuffix(version)))
				continue
			}
			dep.Version, dep.Resolved = found.Version, true
			if rn := found.Annotation(cc.AnnotationReleaseName); rn != "" {
				dep.ReleaseName = rn
			}
		}

		vals := map[string]any{}
		for k, v := range in.DependencyValues[e.name] {
			vals[k] = v
		}
		delete(vals, "global")
		if hasGlobal {
			vals["global"] = global
		}
		dep.Values = vals
		p.AddDependency(dep)
	}
	return nil
}

func versionSuffix(v string) string {
	if v == "" {
		return ""
	}
	return " " + v
}
