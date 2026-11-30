// Package chartcontext computes the Rancher-specific values, dependency charts, placement
// and diagnostics for installing or upgrading a Helm chart into a Rancher-managed cluster.
//
// It is the single source of truth for rules that historically lived in the Rancher UI
// (install.vue and chart-specific components), the Terraform provider, and Rancher's
// catalog API. The package is pure: it performs no I/O. Consumers gather Facts with their
// own adapters, call Engine.Resolve, and apply the Result.
//
// Typical use:
//
//	engine := chartcontext.NewEngine(rules.Default(rules.Options{})...)
//	res, err := engine.Resolve(chartcontext.Input{...})
package chartcontext

import (
	"errors"
	"fmt"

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
	// UserValues are the values the client sent. As today, these are typically only the
	// overrides relative to the chart's values.yaml.
	UserValues map[string]any
	// DependencyValues are user-customized values for dependency charts (e.g. a CRD chart),
	// keyed by dependency chart name. Their "global" is always replaced by the main chart's.
	DependencyValues map[string]map[string]any
	// Namespace and ReleaseName are what the client requested. Placement rules may override
	// them on install; see Result.Target.
	Namespace   string
	ReleaseName string
	// PreservePaths lists value paths that count as user-set even when they equal the chart's
	// default. An example is an explicit `global.cattle.systemDefaultRegistry: ""` meaning "no
	// registry". Without this, a value equal to the chart default is treated as unset, as in
	// the UI (see Plan.UserSet).
	PreservePaths []string
	// Previous is the injection Record of the deployed release (upgrade only). When present,
	// values Rancher injected earlier and the user never changed are refreshed.
	Previous *Record
	// Index resolves dependency charts. Optional: without it, dependencies are returned
	// unresolved (name + version constraint) for the caller to resolve.
	Index ChartIndex
}

// ChartIndex looks up charts in a repository. Implementations return (nil, nil) when no chart matches.
type ChartIndex interface {
	// Find returns the chart with the given name and version. An empty version means the
	// latest non-prerelease version. Implementations should compare versions the way the
	// UI does (trimmed, lower-cased, leading "v" stripped).
	Find(repo RepoRef, name, version string) (*Chart, error)
	// FindProviding returns the latest chart whose catalog.cattle.io/provides-gvr includes gvr.
	FindProviding(repo RepoRef, gvr string) (*Chart, error)
}

// Mode says how an injected value was placed.
type Mode string

const (
	// ModeSetIfUnset: the key was absent and the rule filled it in.
	ModeSetIfUnset Mode = "set-if-unset"
	// ModeForce: the rule overwrote whatever was there.
	ModeForce Mode = "force"
	// ModeAdopted: the key was already present with exactly the value the rule would inject
	// (e.g. the UI injected it). Nothing changed, but it is recorded so later upgrades can
	// refresh it.
	ModeAdopted Mode = "adopted"
)

// Injection describes one value the engine placed (or adopted).
type Injection struct {
	Path   string
	Value  any
	RuleID string
	Mode   Mode
	Reason string
}

// Severity of a Diagnostic.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityBlocking Severity = "blocking"
)

// Diagnostic is a message produced by a rule. Blocking diagnostics mean the operation must not proceed.
type Diagnostic struct {
	Severity Severity
	RuleID   string
	Path     string // optional values path the message is about
	Message  string
}

// Dependency is a chart to install before the main chart (e.g. its CRD chart).
type Dependency struct {
	Name string
	// Version is the exact version, or "" for latest when no ChartIndex was available.
	Version     string
	ReleaseName string
	Repo        RepoRef
	Values      map[string]any
	// Resolved is true when the dependency was found through the ChartIndex.
	Resolved bool
	// RuleID is the rule that requested this dependency.
	RuleID string
}

// Target is where the release goes.
type Target struct {
	Namespace         string
	ReleaseName       string
	NamespaceForced   bool
	ReleaseNameForced bool
}

// Result is the outcome of Resolve.
type Result struct {
	// Values are the user values plus injections. A new map; the input is never mutated.
	Values map[string]any
	// Injections lists every value placed or adopted, in rule order.
	Injections []Injection
	// Dependencies are charts to install first, in install order.
	Dependencies []Dependency
	Target       Target
	Diagnostics  []Diagnostic
	// Record should be persisted with the release (AnnotationRecord) so the next upgrade can
	// refresh injected values.
	Record Record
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

// Rule is one unit of chart installation logic.
type Rule interface {
	// ID is stable and unique, e.g. "global.cluster-id". It appears in injections,
	// diagnostics and records, so never rename it once released.
	ID() string
	// Matches reports whether the rule applies to the chart.
	Matches(c Chart) bool
	// Apply reads facts and values through the Plan and records its changes on it.
	Apply(p *Plan) error
}

// Engine runs an ordered set of rules.
type Engine struct {
	rules []Rule
}

// NewEngine returns an engine running rules in the given order. Rule IDs must be unique.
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

// Rules returns the engine's rules in execution order.
func (e *Engine) Rules() []Rule { return append([]Rule(nil), e.rules...) }

// Resolve runs every matching rule and returns the combined result.
// An error means invalid input or a bug in a rule; rule findings are reported as Diagnostics.
func (e *Engine) Resolve(in Input) (res Result, err error) {
	if err := validateInput(in); err != nil {
		return Result{}, err
	}

	work := values.CopyMap(in.UserValues)
	if in.Operation == Upgrade && in.Previous != nil {
		refreshRecorded(work, in.Previous)
	}

	p := &Plan{
		in:     in,
		values: work,
		target: Target{Namespace: in.Namespace, ReleaseName: in.ReleaseName},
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
		Values:       work,
		Injections:   p.injections,
		Dependencies: p.deps,
		Target:       p.target,
		Diagnostics:  p.diags,
		Record:       rec,
	}, nil
}

func validateInput(in Input) error {
	var errs []error
	switch in.Operation {
	case Install, Upgrade:
	default:
		errs = append(errs, fmt.Errorf("invalid operation %q", in.Operation))
	}
	if in.Chart.Name == "" {
		errs = append(errs, errors.New("chart name is required"))
	}
	return errors.Join(errs...)
}

// refreshRecorded removes values Rancher injected on a previous operation that still hold
// exactly the injected value, so rules treat them as unset and recompute them from current
// facts. Values the user changed since then no longer match their hash and are kept.
func refreshRecorded(work map[string]any, prev *Record) {
	for _, ri := range prev.Injections {
		path, err := values.ParsePath(ri.Path)
		if err != nil {
			continue
		}
		v, ok := values.Get(work, path)
		if !ok {
			continue
		}
		if h, err := values.Hash(v); err == nil && h == ri.ValueHash {
			values.Delete(work, path)
		}
	}
}
