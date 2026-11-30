# rancher-chart-context

A Go library (`package chartcontext`) that computes what Rancher needs to add when a Helm chart
is installed or upgraded into a Rancher-managed cluster. That covers `global.cattle.*` values,
the system default registry, CRD/dependency charts, the forced namespace and release name, and
diagnostics.

These rules currently live in three drifting copies: the Rancher UI, the Terraform provider, and
Rancher's catalog API. This library is meant to replace all three, so that every installation
method (UI, Terraform, Fleet, the CLI and Argo CD, and charts reading a facts ConfigMap) behaves
the same way.

- [docs/](docs/README.md): rule catalog, value semantics, facts reference, integration guide,
  and an inventory of how charts are installed today.
- [IMPLEMENTATION_PLAN.md](IMPLEMENTATION_PLAN.md): design rationale, decisions and roadmap.

> Status: phase 1 of the plan, not yet used by any consumer.

## Usage

```go
import (
	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/rules"
)

engine := cc.NewEngine(rules.Default(rules.Options{})...)

res, err := engine.Resolve(cc.Input{
	Operation:  cc.Install,
	Facts:      facts,       // gathered by the caller (Rancher, CLI, ...)
	Chart:      chart,       // name, version, annotations, values.yaml
	UserValues: userValues,  // what the client sent
	Namespace:  "default",
	Index:      index,       // optional: resolves auto-install dependencies
})
if err != nil { /* invalid input or a rule bug */ }
if res.Blocked() { /* report res.Diagnostics */ }

// Install res.Dependencies first, then the chart with res.Values into res.Target.
// Persist res.Record.Encode() as the cc.AnnotationRecord annotation on the release and pass
// it back as Input.Previous on the next upgrade so injected values are refreshed.
```

## Properties

- **Pure:** no I/O. The core module has no dependencies outside the standard library and
  targets Go 1.23, the oldest consumer.
- **The user wins:** rules only fill in values the user did not set. An explicit `null` counts
  as set. A value equal to the chart's own default does not count as set (matching the UI);
  `Input.PreservePaths` marks such a value as deliberate.
- **Idempotent:** resolving a resolved result changes nothing, so the UI and server can overlap
  during migration.
- **Explainable:** every placed or adopted value is an `Injection` with its rule ID and reason.

## Development

```sh
make            # gofmt check, go vet, go test -race
make cover
make fixtures   # refresh testdata/charts from a rancher/charts clone (CHARTS_REPO=../charts)
```
