package rules

import (
	"fmt"

	cc "github.com/susesamu/rancher-chart-context"
)

// Placement rules (P1, P2) apply catalog.cattle.io/namespace and catalog.cattle.io/release-name
// whenever present, as the UI does (install.vue:178-199, 224-236). Terraform only applies them
// to certified=rancher charts (structure_app_v2.go:102-112); the UI behavior wins (§9.6).
//
// On upgrade the deployed release's namespace and name identify it and are never changed. A
// mismatch with the annotation is only reported.
var (
	// Namespace (P1) forces the target namespace from catalog.cattle.io/namespace.
	Namespace cc.Rule = rule{
		id:    ruleIDNamespace,
		match: hasAnnotation(cc.AnnotationNamespace),
		apply: func(p *cc.Plan) error {
			placement(p, cc.AnnotationNamespace, "namespace", p.Target().Namespace, p.ForceNamespace)
			return nil
		},
	}

	// ReleaseName (P2) forces the release name from catalog.cattle.io/release-name.
	ReleaseName cc.Rule = rule{
		id:    ruleIDReleaseName,
		match: hasAnnotation(cc.AnnotationReleaseName),
		apply: func(p *cc.Plan) error {
			placement(p, cc.AnnotationReleaseName, "release name", p.Target().ReleaseName, p.ForceReleaseName)
			return nil
		},
	}
)

func placement(p *cc.Plan, annotation, what, requested string, force func(string)) {
	want := p.Chart().Annotation(annotation)
	switch {
	case requested == want:
		force(want)
	case p.Input().Operation == cc.Install:
		if requested != "" {
			p.Info("", fmt.Sprintf("requested %s %q replaced by %q from chart annotation %s", what, requested, want, annotation))
		}
		force(want)
	case requested == "":
		force(want)
	default:
		p.Warn("", fmt.Sprintf("release %s %q differs from %q in chart annotation %s; keeping the deployed %s", what, requested, want, annotation, what))
	}
}

func hasAnnotation(key string) func(cc.Chart) bool {
	return func(c cc.Chart) bool { return c.Annotation(key) != "" }
}
