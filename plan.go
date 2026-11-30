package chartcontext

import (
	"errors"
	"fmt"

	"github.com/susesamu/rancher-chart-context/internal/values"
)

// Plan is the working state rules read from and write to during Resolve.
// Paths are dotted strings (see internal/values.ParsePath). An invalid path is a bug in the
// calling rule and makes Resolve fail.
type Plan struct {
	in         Input
	values     map[string]any
	injections []Injection
	diags      []Diagnostic
	deps       []Dependency
	target     Target
	rule       string
}

// Input returns the resolve input. Treat it as read-only.
func (p *Plan) Input() Input { return p.in }

// Facts is shorthand for Input().Facts.
func (p *Plan) Facts() Facts { return p.in.Facts }

// Chart is shorthand for Input().Chart.
func (p *Plan) Chart() Chart { return p.in.Chart }

// Get returns a deep copy of the current value at path and whether the key is present
// (a key holding nil is present).
func (p *Plan) Get(path string) (any, bool) {
	v, ok := values.Get(p.values, values.MustParsePath(path))
	return values.DeepCopy(v), ok
}

// Has reports whether the key at path is present in the current values.
func (p *Plan) Has(path string) bool {
	return values.Has(p.values, values.MustParsePath(path))
}

// ChartDeclares reports whether the chart's own values.yaml has the key (with any value).
func (p *Plan) ChartDeclares(path string) bool {
	return values.Has(p.in.Chart.Values, values.MustParsePath(path))
}

// UserSet reports whether the user chose the value at path. A key counts as user-set when it
// is present (an explicit null included) and its value differs from the chart's own default
// at that path, or the path is listed in Input.PreservePaths.
//
// The default-equality rule matches the UI, which only ever sends the diff from the chart's
// values.yaml. It also keeps a full values.yaml pasted into Terraform or a values file (e.g.
// prometheus-federator's `url: ""`) from blocking every injection.
func (p *Plan) UserSet(path string) bool {
	pp := values.MustParsePath(path)
	cur, ok := values.Get(p.values, pp)
	if !ok {
		return false
	}
	if p.preserved(pp) {
		return true
	}
	def, hasDef := values.Get(p.in.Chart.Values, pp)
	return !hasDef || !values.Equal(cur, def)
}

func (p *Plan) preserved(pp values.Path) bool {
	s := pp.String()
	for _, k := range p.in.PreservePaths {
		if k == s {
			return true
		}
	}
	return false
}

// SetIfUnset places v at path unless the user set it (see UserSet). A present key already
// holding exactly v is recorded as adopted rather than changed.
func (p *Plan) SetIfUnset(path string, v any, reason string) {
	pp := values.MustParsePath(path)
	if cur, ok := values.Get(p.values, pp); ok && values.Equal(cur, v) {
		p.record(path, v, ModeAdopted, reason)
		return
	}
	if p.UserSet(path) {
		return
	}
	p.set(pp, v, ModeSetIfUnset, reason)
}

// Force places v at path, overwriting any existing value.
func (p *Plan) Force(path string, v any, reason string) {
	p.set(values.MustParsePath(path), v, ModeForce, reason)
}

func (p *Plan) set(pp values.Path, v any, mode Mode, reason string) {
	if err := values.Set(p.values, pp, v); err != nil {
		if errors.Is(err, values.ErrNotAMap) {
			p.Warn(pp.String(), fmt.Sprintf("cannot set value, a parent key is not a map: %v", err))
			return
		}
		panic(err) // only an empty path gets here, which is a rule bug
	}
	p.record(pp.String(), v, mode, reason)
}

func (p *Plan) record(path string, v any, mode Mode, reason string) {
	p.injections = append(p.injections, Injection{
		Path:   path,
		Value:  values.DeepCopy(v),
		RuleID: p.rule,
		Mode:   mode,
		Reason: reason,
	})
}

// Info, Warn and Block add diagnostics. path may be empty.
func (p *Plan) Info(path, msg string)  { p.diag(SeverityInfo, path, msg) }
func (p *Plan) Warn(path, msg string)  { p.diag(SeverityWarning, path, msg) }
func (p *Plan) Block(path, msg string) { p.diag(SeverityBlocking, path, msg) }

func (p *Plan) diag(s Severity, path, msg string) {
	p.diags = append(p.diags, Diagnostic{Severity: s, RuleID: p.rule, Path: path, Message: msg})
}

// AddDependency appends a chart to install before the main chart.
func (p *Plan) AddDependency(d Dependency) {
	d.RuleID = p.rule
	d.Values = values.CopyMap(d.Values)
	p.deps = append(p.deps, d)
}

// Target returns the current placement.
func (p *Plan) Target() Target { return p.target }

// ForceNamespace sets the target namespace and marks it forced.
func (p *Plan) ForceNamespace(ns string) {
	p.target.Namespace = ns
	p.target.NamespaceForced = true
}

// ForceReleaseName sets the target release name and marks it forced.
func (p *Plan) ForceReleaseName(name string) {
	p.target.ReleaseName = name
	p.target.ReleaseNameForced = true
}
