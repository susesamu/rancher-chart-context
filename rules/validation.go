package rules

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
	cc "github.com/susesamu/rancher-chart-context"
)

// Validations only produce diagnostics.
var (
	// RequiresGVR blocks when a GVR in catalog.cattle.io/requires-gvr ("<id>" or "<id>/<version>")
	// isn't served. Skipped when InstalledGVRs is unknown.
	RequiresGVR cc.Rule = rule{
		id:    idRequiresGVR,
		match: hasAnnotation(cc.AnnotationRequiresGVR),
		apply: func(p *cc.Plan) error {
			installed := p.Facts().Cluster.InstalledGVRs
			if installed == nil {
				return nil
			}
			for _, req := range splitList(p.Chart().Annotation(cc.AnnotationRequiresGVR)) {
				if !gvrInstalled(installed, req) {
					p.Block("", fmt.Sprintf("chart requires %s, which the cluster does not serve", req))
				}
			}
			return nil
		},
	}

	// PermitsOS warns when the cluster has workers on an OS the chart doesn't permit. Rancher
	// repos default to linux; with no worker counts, linux is assumed.
	PermitsOS cc.Rule = rule{
		id: idPermitsOS,
		apply: func(p *cc.Plan) error {
			permitted := splitList(strings.ToLower(p.Chart().Annotation(cc.AnnotationPermitsOS)))
			if len(permitted) == 0 {
				if !p.Chart().Repo.IsRancherRepo {
					return nil
				}
				permitted = []string{"linux"}
			}
			c := p.Facts().Cluster
			var workers []string
			if c.WindowsWorkers > 0 {
				workers = append(workers, "windows")
			}
			if c.LinuxWorkers > 0 || c.WindowsWorkers == 0 {
				workers = append(workers, "linux")
			}
			for _, os := range workers {
				if !slices.Contains(permitted, os) {
					p.Warn("", fmt.Sprintf("chart supports %s workers only, but the cluster has %s workers", strings.Join(permitted, ", "), os))
				}
			}
			return nil
		},
	}

	// Scope blocks "management" charts outside the local cluster and "downstream" charts on it.
	Scope cc.Rule = rule{
		id:    idScope,
		match: hasAnnotation(cc.AnnotationScope),
		apply: func(p *cc.Plan) error {
			c := p.Facts().Cluster
			local := c.IsLocal || c.ID == "local"
			switch strings.ToLower(p.Chart().Annotation(cc.AnnotationScope)) {
			case "management":
				if !local {
					p.Block("", "chart can only be installed on the Rancher local cluster")
				}
			case "downstream":
				if local {
					p.Block("", "chart cannot be installed on the Rancher local cluster")
				}
			}
			return nil
		},
	}

	// Resources warns on install when requests-cpu/requests-memory exceed available capacity.
	Resources cc.Rule = rule{
		id: idResources,
		match: func(c cc.Chart) bool {
			return c.Annotation(cc.AnnotationRequestsCPU) != "" || c.Annotation(cc.AnnotationRequestsMemory) != ""
		},
		apply: func(p *cc.Plan) error {
			if p.Input().Operation != cc.Install {
				return nil
			}
			c := p.Facts().Cluster
			checkCapacity(p, cc.AnnotationRequestsCPU, c.AvailableCPUCores, func(v float64) string { return fmt.Sprintf("%.2f cores", v) })
			checkCapacity(p, cc.AnnotationRequestsMemory, c.AvailableMemoryBytes, func(v float64) string { return fmt.Sprintf("%.0fMi", v/(1<<20)) })
			return nil
		},
	}

	// Managed warns when upgrading a release managed by Rancher or Fleet.
	Managed cc.Rule = rule{
		id: idManaged,
		apply: func(p *cc.Plan) error {
			if p.Input().Operation != cc.Upgrade {
				return nil
			}
			a := p.Input().DeployedChartAnnotations
			manager := strings.TrimSpace(a[cc.AnnotationManaged])
			switch {
			case manager == "true":
				manager = "Rancher"
			case manager == "" && strings.TrimSpace(a[cc.AnnotationFleetBundleID]) != "":
				manager = "Fleet"
			case manager == "":
				return nil
			}
			p.Warn("", fmt.Sprintf("release is managed by %s; manual upgrades may be reverted", manager))
			return nil
		},
	}
)

// RancherVersion checks catalog.cattle.io/rancher-version like the server's index filter: if the
// only failure is a prerelease, it retries without it, so v2.14.0-rc1 matches ">= 2.14.0-0".
func RancherVersion(block bool) cc.Rule {
	return rule{
		id:    idRancherVersion,
		match: hasAnnotation(cc.AnnotationRancherVersion),
		apply: func(p *cc.Plan) error {
			v, ok := parseVersion(p, "Rancher", p.Facts().Rancher.Version)
			if !ok {
				return nil
			}
			c, ok := parseConstraint(p, cc.AnnotationRancherVersion, p.Chart().Annotation(cc.AnnotationRancherVersion))
			if !ok {
				return nil
			}
			match, errs := c.Validate(v)
			if !match && onlyPrereleaseErrors(errs) {
				stripped, _ := v.SetPrerelease("")
				match = c.Check(&stripped)
			}
			if !match {
				report(p, block, fmt.Sprintf("chart requires Rancher %s, but this is Rancher %s", c, v.Original()))
			}
			return nil
		},
	}
}

// KubeVersion checks catalog.cattle.io/kube-version and Chart.yaml kubeVersion against the
// cluster version, like the server (no prerelease retry).
func KubeVersion(block bool) cc.Rule {
	return rule{
		id: idKubeVersion,
		match: func(c cc.Chart) bool {
			return c.Annotation(cc.AnnotationKubeVersion) != "" || strings.TrimSpace(c.KubeVersion) != ""
		},
		apply: func(p *cc.Plan) error {
			v, ok := parseVersion(p, "Kubernetes", p.Facts().Cluster.KubernetesVersion)
			if !ok {
				return nil
			}
			for source, raw := range map[string]string{
				cc.AnnotationKubeVersion: p.Chart().Annotation(cc.AnnotationKubeVersion),
				"Chart.yaml kubeVersion": strings.TrimSpace(p.Chart().KubeVersion),
			} {
				if raw == "" {
					continue
				}
				if c, ok := parseConstraint(p, source, raw); ok && !c.Check(v) {
					report(p, block, fmt.Sprintf("chart requires Kubernetes %s (%s), but the cluster runs %s", raw, source, v.Original()))
				}
			}
			return nil
		},
	}
}

// parseVersion skips the check for empty versions, and reports non-semver ones as info.
func parseVersion(p *cc.Plan, what, raw string) (*semver.Version, bool) {
	v, err := semver.NewVersion(raw)
	if err != nil && raw != "" {
		p.Info("", fmt.Sprintf("%s version %q is not semver; skipping the check", what, raw))
	}
	return v, err == nil
}

// parseConstraint warns on an unparseable constraint; the server keeps such versions too.
func parseConstraint(p *cc.Plan, source, raw string) (*semver.Constraints, bool) {
	c, err := semver.NewConstraint(raw)
	if err != nil {
		p.Warn("", fmt.Sprintf("cannot parse %s %q: %v", source, raw, err))
	}
	return c, err == nil
}

func onlyPrereleaseErrors(errs []error) bool {
	for _, err := range errs {
		if strings.Contains(err.Error(), "the constraint is only looking for release versions") {
			return true
		}
	}
	return false
}

func report(p *cc.Plan, block bool, msg string) {
	if block {
		p.Block("", msg)
	} else {
		p.Warn("", msg)
	}
}

func checkCapacity(p *cc.Plan, annotation string, have *float64, format func(float64) string) {
	raw := p.Chart().Annotation(annotation)
	if raw == "" || have == nil {
		return
	}
	need, err := parseQuantity(raw)
	if err != nil {
		p.Warn("", fmt.Sprintf("cannot parse %s: %v", annotation, err))
		return
	}
	if *have < need {
		p.Warn("", fmt.Sprintf("chart requests %s (%s), but only %s is available", raw, annotation, format(*have)))
	}
}

func gvrInstalled(installed []string, req string) bool {
	id, version, hasVersion := strings.Cut(req, "/")
	for _, have := range installed {
		hid, hversion, _ := strings.Cut(have, "/")
		if hid == id && (!hasVersion || hversion == version) {
			return true
		}
	}
	return false
}

// splitList splits a comma list, trimming and dropping empty entries.
func splitList(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}
