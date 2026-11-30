// Package chartcontext computes the Rancher-specific values, dependencies, placement and
// diagnostics for installing or upgrading a chart in a Rancher-managed cluster.
//
// It does no I/O: callers gather Facts, call Engine.Resolve and apply the Result.
//
//	engine := chartcontext.NewEngine(rules.Default(rules.Options{})...)
//	res, err := engine.Resolve(chartcontext.Input{...})
package chartcontext

import (
	"errors"
	"fmt"
	"strings"

	"github.com/susesamu/rancher-chart-context/internal/values"
)

// Operation is the Helm operation being performed.
type Operation string

const (
	Install Operation = "install"
	Upgrade Operation = "upgrade"
)

// Input is everything Resolve needs. Resolve never mutates it.
type Input struct {
	Operation Operation
	Facts     Facts
	Chart     Chart
	// UserValues are the values the client sent.
	UserValues map[string]any
	// DependencyValues are user values for dependency charts, by chart name. Their "global" is
	// replaced by the main chart's.
	DependencyValues map[string]map[string]any
	// Namespace and ReleaseName are what the client requested.
	Namespace   string
	ReleaseName string
	// PreservePaths count as user-set even when they equal the chart default (see Plan.UserSet).
	PreservePaths []string
	// DeployedChartAnnotations are the deployed release's Chart.yaml annotations (upgrade only).
	// The injection record is read from here when Previous is nil.
	DeployedChartAnnotations map[string]string
	// Previous is the deployed release's injection record (upgrade only).
	Previous *Record
	// Index resolves dependency charts. Without it, dependencies are returned unresolved.
	Index ChartIndex
}

// ChartIndex looks up charts in a repository. It returns (nil, nil) when nothing matches.
type ChartIndex interface {
	// Find returns the named chart at version, or the latest stable version if version is "".
	Find(repo RepoRef, name, version string) (*Chart, error)
	// FindProviding returns the latest chart whose AnnotationProvidesGVR includes gvr.
	FindProviding(repo RepoRef, gvr string) (*Chart, error)
}

// Mode says how an injection was placed.
type Mode string

const (
	// ModeSetIfUnset: the key was unset and the rule wrote it.
	ModeSetIfUnset Mode = "set-if-unset"
	// ModeAdopted: the key already held the rule's value (e.g. set by the UI). Nothing changed,
	// but it is recorded so later upgrades can refresh it.
	ModeAdopted Mode = "adopted"
)

// Injection is one value a rule placed or adopted.
type Injection struct {
	Path   string `json:"path"`
	Value  any    `json:"value"`
	RuleID string `json:"ruleID"`
	Mode   Mode   `json:"mode"`
	Reason string `json:"reason,omitempty"`
}

// Severity of a Diagnostic.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityBlocking Severity = "blocking"
)

// Diagnostic is a message from a rule. Blocking means the operation must not proceed.
type Diagnostic struct {
	Severity Severity `json:"severity"`
	RuleID   string   `json:"ruleID"`
	Path     string   `json:"path,omitempty"`
	Message  string   `json:"message"`
}

// Dependency is a chart to install before the main chart, into Result.Target.Namespace.
type Dependency struct {
	Name        string         `json:"name"`
	Version     string         `json:"version,omitempty"` // "" means latest (unresolved only)
	ReleaseName string         `json:"releaseName"`
	Repo        RepoRef        `json:"repo"`
	Values      map[string]any `json:"values,omitempty"`
	Resolved    bool           `json:"resolved"` // found through the ChartIndex
	RuleID      string         `json:"ruleID"`
}

// Target is where the release goes.
type Target struct {
	Namespace         string `json:"namespace"`
	ReleaseName       string `json:"releaseName"`
	NamespaceForced   bool   `json:"namespaceForced"`
	ReleaseNameForced bool   `json:"releaseNameForced"`
}

// Result is the outcome of Resolve.
// The JSON form is stable.
type Result struct {
	Values       map[string]any `json:"values"`       // user values plus injections
	Injections   []Injection    `json:"injections"`   // in rule order
	Dependencies []Dependency   `json:"dependencies"` // in install order
	Target       Target         `json:"target"`
	Diagnostics  []Diagnostic   `json:"diagnostics"`
	// Record should be stored on the release as AnnotationRecord.
	Record Record `json:"record"`
}

// Blocked reports whether any diagnostic is blocking.
func (r Result) Blocked() bool {
	for _, d := range r.Diagnostics {
		if d.Severity == SeverityBlocking {
			return true
		}
	}
	return false
}

// Rule is one unit of installation logic.
type Rule interface {
	// ID is stable and unique. Records refer to it, so never rename a released ID.
	ID() string
	Matches(c Chart) bool
	Apply(p *Plan) error
}

// EngineRuleID is the RuleID of diagnostics the engine itself produces.
const EngineRuleID = "engine"

// Engine runs rules in order.
type Engine struct {
	rules []Rule
}

// NewEngine returns an engine that runs rules in the given order. It panics on duplicate IDs.
func NewEngine(rules ...Rule) *Engine {
	seen := make(map[string]bool, len(rules))
	for _, r := range rules {
		if seen[r.ID()] {
			panic(fmt.Sprintf("chartcontext: duplicate rule ID %q", r.ID()))
		}
		seen[r.ID()] = true
	}
	return &Engine{rules: append([]Rule(nil), rules...)}
}

// Resolve runs every matching rule. An error means invalid input, an index failure or a rule
// bug; everything else is reported as diagnostics.
func (e *Engine) Resolve(in Input) (res Result, err error) {
	if err := validateInput(in); err != nil {
		return Result{}, err
	}

	p := &Plan{
		in:     in,
		values: values.CopyMap(in.UserValues),
		target: Target{Namespace: in.Namespace, ReleaseName: in.ReleaseName},
	}
	if in.Operation == Upgrade {
		if prev := p.previousRecord(); prev != nil {
			refreshRecorded(p.values, prev)
		}
	}

	defer func() {
		if r := recover(); r != nil {
			res, err = Result{}, fmt.Errorf("rule %s panicked: %v", p.rule, r)
		}
	}()
	for _, r := range e.rules {
		if !r.Matches(in.Chart) {
			continue
		}
		p.rule = r.ID()
		if err := r.Apply(p); err != nil {
			return Result{}, fmt.Errorf("rule %s: %w", r.ID(), err)
		}
	}

	rec, err := newRecord(p.injections)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Values:       p.values,
		Injections:   p.injections,
		Dependencies: p.deps,
		Target:       p.target,
		Diagnostics:  p.diags,
		Record:       rec,
	}, nil
}

func validateInput(in Input) error {
	var errs []error
	if in.Operation != Install && in.Operation != Upgrade {
		errs = append(errs, fmt.Errorf("invalid operation %q", in.Operation))
	}
	if in.Chart.Name == "" {
		errs = append(errs, errors.New("chart name is required"))
	}
	return errors.Join(errs...)
}

// previousRecord returns Input.Previous, or the record decoded from the deployed annotations.
// An unreadable record is a warning, not an error.
func (p *Plan) previousRecord() *Record {
	if p.in.Previous != nil {
		return p.in.Previous
	}
	s := strings.TrimSpace(p.in.DeployedChartAnnotations[AnnotationRecord])
	if s == "" {
		return nil
	}
	r, err := DecodeRecord(s)
	if err != nil {
		p.rule = EngineRuleID
		p.Warn("", "ignoring the deployed release's injection record: "+err.Error())
	}
	return r
}

// refreshRecorded deletes recorded values the user hasn't changed, so rules recompute them
// from current facts.
func refreshRecorded(vals map[string]any, prev *Record) {
	for _, ri := range prev.Injections {
		path, err := values.ParsePath(ri.Path)
		if err != nil {
			continue
		}
		if v, ok := values.Get(vals, path); ok {
			if h, err := values.Hash(v); err == nil && h == ri.ValueHash {
				values.Delete(vals, path)
			}
		}
	}
}
