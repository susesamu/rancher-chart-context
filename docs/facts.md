# Facts reference

The library never reads Kubernetes or Rancher itself. Each consumer fills `chartcontext.Facts`. This page says
where a **Rancher adapter** (planned inside rancher/rancher, next to `pkg/catalogv2/helmop`) must read each field,
and which rules use it. Paths are relative to the rancher/rancher repo.

## `RancherFacts`

| Field | Source | Used by |
|---|---|---|
| `ServerURL` | setting `server-url` (`pkg/settings/setting.go:122`). Use `server-url`, not `internal-server-url`; it is what the UI injects and what users reach. | `global.url` |
| `Version` | setting `server-version` (`setting.go:123`) | `version.rancher` |
| `SystemDefaultRegistry` | setting `system-default-registry` (`setting.go:328`, env `CATTLE_BASE_REGISTRY`) | `global.registry` |

## `ClusterFacts`

All from the management cluster `management.cattle.io/v3 Cluster` (`pkg/apis/management.cattle.io/v3/cluster_types.go`),
unless noted.

| Field | Source | Used by |
|---|---|---|
| `ID` | `metadata.name` (`local`, `c-xxxxx`, `c-m-xxxxx`) | `global.cluster-id`, `global.cluster-name` (fallback) |
| `DisplayName` | `spec.displayName`. The UI's `nameDisplay` chain also tries the `field.cattle.io/name` annotation, then the name. | `global.cluster-name` |
| `IsLocal` | `spec.internal == true`. `scope` also treats ID `local` as local. | `scope` |
| `Type` | `chartcontext.NormalizeClusterType(status.provider, status.driver)`. `status.provider` is set by kubernetes-provider-detector (`cluster_types.go:314`); `status.driver` is at line 313. | chart-specific rules |
| `KubernetesVersion` | `status.version.gitVersion`, e.g. `v1.34.2+rke2r1` | `version.kube` |
| `WindowsWorkers` / `LinuxWorkers` | `status.windowsWorkerCount` / `status.linuxWorkerCount` (lines 336-337), counted from worker nodes' `kubernetes.io/os` label in `pkg/controllers/management/clusterstats/statsaggregator.go:117-136` | `global.windows`, `os.permits`, `longhorn.windows`, `monitoring.windows` |
| `PrivateRegistryURL` | see below | `global.registry` |
| `SystemProjectID` | see below | `global.system-project-id` |
| `AvailableCPUCores` / `AvailableMemoryBytes` | `status.allocatable.{cpu,memory}` minus `status.requested.{cpu,memory}`, floored at 0. **Nil** when allocatable is 0 or unknown, as in the UI (`management.cattle.io.cluster.js:654-674`). | `resources` |
| `InstalledGVRs` | API resources the downstream cluster serves, as `<steve schema id>/<version>`, e.g. `monitoring.coreos.com.prometheus/v1` (the format of the `*-gvr` annotations). **Nil** means unknown, and GVR requirements are then not checked. | `deps.requires-gvr` |

### `PrivateRegistryURL` (cluster-level registry)

Resolve it in this order. Leave it empty when there is no cluster-level registry; the rule then falls back to the global setting.

1. **Local, imported, or hosted (AKS/EKS/GKE) clusters:** v3 `spec.importedConfig.privateRegistryURL` (`cluster_types.go:301-305`).
2. **Provisioning v2 (RKE2/K3s) clusters,** using `provisioning.cattle.io/v1 Cluster` `spec.rkeConfig`:
   - the `system-default-registry` key of `machineGlobalConfig`, else
   - the same key in the `machineSelectorConfig` entry that has **no** `machineLabelSelector`.

   This is the server's own logic (`pkg/provisioningv2/image/resolve.go:76-114`). Note that the UI only checks
   `machineSelectorConfig` (`provisioning.cattle.io.cluster.js:770-775`), which is a divergence the adapter fixes.

Do **not** fall back to the global setting inside the adapter. Keeping the two separate lets the rule explain which source it used.

### `SystemProjectID`

List `management.cattle.io/v3 Project` objects **in the cluster's namespace** (the namespace named after the
cluster ID) with label `authz.management.cattle.io/system-project=true`. `pkg/project/project.go:17-35`
(`GetSystemProject`) already does this. Use the project's `metadata.name` (`p-xxxxx`).

Don't do what the UI does (`install.vue:1347`): it searches **all** projects for `spec.displayName == "System"`
and can return another cluster's project.

## Other adapters

| Adapter | How it fills Facts |
|---|---|
| CLI (planned) | Rancher API with a token, or the published ConfigMap |
| Facts ConfigMap (planned) | `cattle-system/rancher-cluster-info` is written by Rancher in every managed cluster. Its codec lives in this repo so the schema has one owner. |
| Tests | literal structs (see `rules/helpers_test.go`) |
