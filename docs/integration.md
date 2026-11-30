# Integration guide

## Calling the library

```go
engine := chartcontext.NewEngine(rules.Default(rules.Options{
	EnableNewWindowsRules:  false, // longhorn.windows, monitoring.windows
	BlockOnVersionMismatch: false, // version.rancher / version.kube block instead of warn
})...) // build once, reuse; it is stateless

res, err := engine.Resolve(chartcontext.Input{
	Operation:        chartcontext.Install,      // or Upgrade
	Facts:            facts,                     // see facts.md
	Chart:            chart,                     // Name, Version, Repo, Annotations, Values (its values.yaml)
	UserValues:       request.Values,            // what the client sent for the main chart
	DependencyValues: crdValues,                 // optional: user values for CRD/dependency charts, by chart name
	Namespace:        request.Namespace,
	ReleaseName:      request.ReleaseName,
	PreservePaths:    nil,                       // optional, see semantics.md
	DeployedChartAnnotations: deployed,          // upgrade: Chart.yaml annotations of the deployed release
	                                             // (App CR spec.chart.metadata.annotations); the record is read from here
	Index:            index,                     // optional: resolves auto-install and auto-install-gvr dependencies
})
```

Then:

1. On `err != nil`, fail the request. It means invalid input, an index error, or a library bug.
2. If `res.Blocked()`, fail the request with the blocking diagnostics.
3. Surface warnings and info diagnostics to the user: in the operation log, an API response field, CLI output, or status conditions.
4. Install `res.Dependencies` in order, then the main chart with `res.Values` into `res.Target.Namespace` / `res.Target.ReleaseName`.
5. Persist `res.Record.Encode()` as the annotation `chartcontext.AnnotationRecord` on the main release.

## Serialization

`Facts` and `Result` (with its injections, diagnostics, dependencies, target and record) have a
stable JSON form, for facts files, `explain -o json` or API responses. Field names are camelCase and
pinned by `json_test.go`. Empty optional fields are omitted, except `installedGVRs`: `null` means
unknown and `[]` means none installed.

## Rancher catalog API (helmop)

This is the first consumer. It covers the UI, Terraform `rancher2_app_v2`, and any client of
`POST /v1/catalog.cattle.io.clusterrepos/<repo>?action=install|upgrade`.

| Step | Where | Notes |
|---|---|---|
| Build `Facts` | new `pkg/catalogv2/helmop/chartcontext.go` | from settings, the v3 Cluster, the provisioning Cluster and Projects (facts.md) |
| Build `Chart` | `getChartCommand`, which already loads the chart tarball and captures `values.yaml` as `ChartBaseValues` (`operation.go:613-691`) | parse `ChartBaseValues` into `Chart.Values`, and the Chart.yaml annotations into `Chart.Annotations` |
| Deployed annotations | upgrade only | pass the deployed release's chart annotations (the `App` CR's `spec.chart.metadata.annotations`) as `DeployedChartAnnotations`. The engine reads the record from there, and the `managed` check uses them too. |
| Optional facts | — | `AvailableCPUCores` / `AvailableMemoryBytes` and `InstalledGVRs` enable `resources` and `deps.requires-gvr`. Leave them nil if they are costly to gather; the checks are then skipped. |
| Call `Resolve` | `getInstallCommand` / `getUpgradeCommand`, once per main chart | today the request's `charts[]` already holds the CRD chart sent by the UI or Terraform. During migration, pass it as `DependencyValues` and keep the client's entry if the library returns the same dependency. |
| Apply values | replace `ChartInstall.Values` / `ChartUpgrade.Values` | **before** `createNamespaceAndPullSecrets`. Pull-secret injection reads `global.cattle.systemDefaultRegistry` from these values. |
| Persist record | add it to the request `Annotations` | helmop already injects request annotations into the packaged Chart.yaml (`addAnnotations`), so the record travels with the release with no new storage |
| Feature flag | `chart-context-values`, off by default | while off, run `Resolve` in dry-run mode and log the differences to measure UI/Terraform drift safely |

Ordering constraints:
- Run the library **before** pull-secret handling (see above).
- Only the main chart carries the record. Dependency charts get their `global` copied from the main chart on every operation, so they need no refresh tracking.
- On upgrade, pass the **deployed** namespace and release name. Placement rules never move an existing release.

## Migration overlap with the UI

The UI keeps injecting `global.cattle.*` until phase 5. That is safe:
- The UI only sets keys that are unset, and the library adopts identical values (`ModeAdopted`), so nothing is written twice or differently.
- Adopted values go into the record, so the first upgrade after enabling the flag already refreshes them.
- Values the UI sends that differ from the current facts, like a stale server URL on an old release, look user-set and are kept. They are refreshed only once a record exists.

## Version and dependency constraints

- The core module targets **Go 1.23**. Its only dependency is `github.com/Masterminds/semver/v3` (≥ v3.3.0), which every consumer already
  pulls in: rancher and fleet at v3.5.0, terraform-provider-rancher2 at v3.3.0. CI enforces this allow-list.
- It doesn't import Kubernetes, wrangler, Helm, or rancher/rancher types, so it fits consumers on apimachinery 0.32 to 0.37 and on Helm v3 or v4.
