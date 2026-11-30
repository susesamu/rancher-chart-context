package chartcontext

import (
	"errors"
	"fmt"

	"github.com/susesamu/rancher-chart-context/internal/values"
)

// Plan is the state rules read and write during Resolve. Paths are dotted strings; an invalid
// path is a rule bug and fails Resolve.
type Plan struct {
	in         Input
	values     map[string]any
	injections []Injection
	diags      []Diagnostic
	deps       []Dependency
	target     Target
	rule       string
}

// Input returns the resolve input (read-only).
func (p *Plan) Input() Input { return p.in }

func (p *Plan) Facts() Facts { return p.in.Facts }

func (p *Plan) Chart() Chart { return p.in.Chart }

// Get returns a copy of the current value at path and whether the key is present.
func (p *Plan) Get(path string) (any, bool) {
	v, ok := values.Get(p.values, values.MustParsePath(path))
	return values.DeepCopy(v), ok
}

// ChartDeclares reports whether the chart's values.yaml has the key.
func (p *Plan) ChartDeclares(path string) bool {
	return values.Has(p.in.Chart.Values, values.MustParsePath(path))
}

// UserSet reports whether the user chose the value at path: the key is present (null included)
// and differs from the chart default, or the path is in Input.PreservePaths. Treating
// default-equal values as unset matches the UI, and stops a pasted values.yaml from blocking
// every injection.
func (p *Plan) UserSet(path string) bool {
	pp := values.MustParsePath(path)
	cur, ok := values.Get(p.values, pp)
	if !ok {
		return false
	}
	for _, k := range p.in.PreservePaths {
		if k == pp.String() {
			return true
		}
	}
	def, hasDef := values.Get(p.in.Chart.Values, pp)
	return !hasDef || !values.Equal(cur, def)
}

// SetIfUnset writes v at path unless the user set it, and reports whether it wrote.
// A user value equal to v is recorded as adopted. A v equal to the chart default isn't written,
// since Helm applies it anyway.
func (p *Plan) SetIfUnset(path string, v any, reason string) bool {
	pp := values.MustParsePath(path)
	if p.UserSet(path) {
		if cur, _ := values.Get(p.values, pp); values.Equal(cur, v) {
			p.record(pp, v, ModeAdopted, reason)
		}
		return false
	}
	if def, ok := values.Get(p.in.Chart.Values, pp); ok && values.Equal(def, v) {
		return false
	}
	if err := values.Set(p.values, pp, v); err != nil {
		if !errors.Is(err, values.ErrNotAMap) {
			panic(err) // empty path: rule bug
		}
		p.Warn(path, fmt.Sprintf("cannot set value: %v", err))
		return false
	}
	p.record(pp, v, ModeSetIfUnset, reason)
	return true
}

func (p *Plan) record(pp values.Path, v any, mode Mode, reason string) {
	p.injections = append(p.injections, Injection{
		Path: pp.String(), Value: values.DeepCopy(v), RuleID: p.rule, Mode: mode, Reason: reason,
	})
}

// Info, Warn and Block add diagnostics; path may be empty.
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

func (p *Plan) Target() Target { return p.target }

func (p *Plan) ForceNamespace(ns string) {
	p.target.Namespace, p.target.NamespaceForced = ns, true
}

func (p *Plan) ForceReleaseName(name string) {
	p.target.ReleaseName, p.target.ReleaseNameForced = name, true
}
