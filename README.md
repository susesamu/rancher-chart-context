# rancher-chart-context

A Go library (`package chartcontext`) that computes what Rancher needs to add when a Helm chart
is installed or upgraded into a Rancher-managed cluster. That covers `global.cattle.*` values,
the system default registry, CRD/dependency charts, the forced namespace and release name, and
diagnostics.

These rules currently live in three drifting copies: the Rancher UI, the Terraform provider, and
Rancher's catalog API. This library is meant to replace all three, so that every installation
method that goes through Rancher code (the UI, Terraform, Fleet, and the CLI for Helm and Argo CD users) behaves
the same way.

- [docs/](docs/README.md): rule catalog, value semantics, facts reference, integration guide,
  and an inventory of how charts are installed today.

> Status: all rules implemented (22, two opt-in). Not yet used by any consumer.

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
// Persist res.Record.Encode() as the cc.AnnotationRecord chart annotation on the release. On the
// next upgrade pass the deployed chart's annotations as Input.DeployedChartAnnotations, so the
// engine reads the record and refreshes injected values.
```

## Properties

- **Pure:** no I/O. The core module targets Go 1.23, the oldest consumer. Its only dependency
  is `Masterminds/semver/v3`.
- **The user wins:** rules only fill in values the user did not set. An explicit `null` counts
  as set. A value equal to the chart's own default does not count as set (matching the UI);
  `Input.PreservePaths` marks such a value as deliberate.
- **Idempotent:** resolving a resolved result changes nothing, so the UI and server can overlap
  during migration.
- **Explainable:** every placed or adopted value is an `Injection` with its rule ID and reason.

## CLI

`cmd/chartcontext` (a separate module) gives Helm users the same result as the UI:
`chartcontext install rancher-monitoring rancher-charts/rancher-monitoring --create-namespace`, or
`helm rancher install …` as a Helm plugin. `chartcontext template` does the same for Argo CD.
See [docs/cli.md](docs/cli.md) and [docs/argocd.md](docs/argocd.md).

## Development

```sh
make            # gofmt check, go vet, go test -race
make cover
make fuzz       # fuzz path parsing and record decoding (FUZZTIME=30s per target)
make fixtures   # refresh testdata/charts from rancher/charts and ob-team-charts clones
                #   (CHARTS_REPO=../charts OB_CHARTS_REPO=../ob-team-charts)
make cli        # vet, test and build the CLI (bin/chartcontext)
make plugin     # install it as a Helm plugin (helm rancher ...)
make render     # render real charts with Helm v4 using the library's output (CHARTS_REPO=../charts)
```

Tests:
- **Unit and parity tests:** these run against fixtures taken from real charts. The fixtures cover the latest chart of every supported Rancher line (107 = 2.12, 108 = 2.13, 109 = 2.14).
- **Render tests** (`test/render`, a separate module so Helm never becomes a library dependency): each one renders a chart once as plain Helm would and once with the library's values. The plain render must show the known symptom (#43406, #49955, missing exporters, empty SSO endpoint), and the library's render must not.
