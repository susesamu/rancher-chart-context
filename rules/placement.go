package rules

import (
	"fmt"

	cc "github.com/susesamu/rancher-chart-context"
)

// Placement rules apply the namespace and release-name annotations. On upgrade the deployed
// release is never moved; a mismatch is only reported.
var (
	Namespace cc.Rule = rule{
		id:    idNamespace,
		match: hasAnnotation(cc.AnnotationNamespace),
		apply: func(p *cc.Plan) error {
			place(p, cc.AnnotationNamespace, "namespace", p.Target().Namespace, p.ForceNamespace)
			return nil
		},
	}

	ReleaseName cc.Rule = rule{
		id:    idReleaseName,
		match: hasAnnotation(cc.AnnotationReleaseName),
		apply: func(p *cc.Plan) error {
			place(p, cc.AnnotationReleaseName, "release name", p.Target().ReleaseName, p.ForceReleaseName)
			return nil
		},
	}
)

func place(p *cc.Plan, annotation, what, requested string, force func(string)) {
	want := p.Chart().Annotation(annotation)
	switch {
	case requested == want || requested == "":
		force(want)
	case p.Input().Operation == cc.Install:
		p.Info("", fmt.Sprintf("requested %s %q replaced by %q from %s", what, requested, want, annotation))
		force(want)
	default:
		p.Warn("", fmt.Sprintf("deployed %s %q differs from %q in %s; keeping it", what, requested, want, annotation))
	}
}
