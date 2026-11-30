// Package rules contains the built-in chartcontext rules.
//
// Each rule documents where the behavior comes from today (UI, Terraform provider, Rancher
// server) and any intentional difference, referencing IMPLEMENTATION_PLAN.md §9 decisions.
package rules

import cc "github.com/susesamu/rancher-chart-context"

// Options tunes the default rule set.
type Options struct {
	// EnableNewWindowsRules turns on rules that fix Windows gaps the UI never handled
	// (Longhorn windowsCluster, monitoring windowsMonitoring). Off by default (§9.7).
	// Reserved: these rules ship in phase 2.
	EnableNewWindowsRules bool
}

// Default returns the built-in rules in execution order:
// generic values, then chart-specific values, then placement, then dependencies.
// Dependencies run last because they copy the main chart's resolved "global".
func Default(opts Options) []cc.Rule {
	out := []cc.Rule{
		ClusterID,
		ClusterName,
		ServerURL,
		SystemProjectID,
		Windows,
		Registry,
		Namespace,
		ReleaseName,
		AutoInstall,
	}
	_ = opts
	return out
}

// rule is a small adapter so rules can be declared as values.
type rule struct {
	id    string
	match func(cc.Chart) bool
	apply func(*cc.Plan) error
}

func (r rule) ID() string { return r.id }

func (r rule) Matches(c cc.Chart) bool {
	if r.match == nil {
		return true
	}
	return r.match(c)
}

func (r rule) Apply(p *cc.Plan) error { return r.apply(p) }
