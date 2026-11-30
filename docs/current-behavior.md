# How charts are installed today (reference inventory)

This page records the behavior the library replaces or must coexist with. It is the evidence behind
[rules.md](rules.md). Line numbers come from the checkouts listed in [README.md](README.md).

- [Rancher UI](#rancher-ui-dashboard)
- [Rancher server](#rancher-server)
- [Terraform provider](#terraform-provider-rancher2_app_v2)
- [What charts consume](#what-charts-consume)
- [Chart annotations](#chart-annotations)
- [Known bugs found during the inventory](#known-bugs-found-during-the-inventory)

---

## Rancher UI (dashboard)

### Main install/upgrade page
Files: `shell/pages/c/_cluster/apps/charts/install.vue` and `shell/mixins/chart.js`.

**Request building** (`actionInput`, `install.vue:1449-1590`):
- **Values:** `values = diff(chart values.yaml, form values)`. Only changed keys are sent. Keys removed from the defaults become `null`, and arrays are replaced whole (`shell/utils/object.js:226-300`). `addGlobalValuesTo` is applied **after** the diff.
- **Main chart entry:** `{chartName, version, releaseName, description, values, annotations}`. The annotations are:
  - `catalog.cattle.io/ui-source-repo-type` and `catalog.cattle.io/ui-source-repo`;
  - `apps.cattle.io/migrated: "true"` when upgrading a migrated legacy app;
  - `catalog.cattle.io/suse-application-collection: "true"` for SUSE App Collection.
- **Options:**
  - Install and upgrade: `noHooks`, `timeout` (`"600s"`), `wait` (true), `namespace`, `projectId`.
  - Upgrade only: `force`, `historyMax` (5), `cleanupOnFail`, and `resetValues` on the chart entry.
  - Install only: `disableOpenAPIValidation`, `skipCRDs`.

**`addGlobalValuesTo`** (`install.vue:1330-1387`):

| Path | Source | Semantics |
|---|---|---|
| `global.cattle.clusterId` | `cluster.id` | set if undefined |
| `global.cattle.clusterName` | `cluster.nameDisplay` (`displayName \|\| spec.displayName \|\| field.cattle.io/name \|\| name \|\| id`) | set if undefined |
| `global.cattle.systemDefaultRegistry`, `global.systemDefaultRegistry` | registry widget value | force, only if the chart declares either key; `undefined` drops the key |
| `global.imagePullSecrets` | selected pull secret | force, or delete to fall back to the repo/global defaults |
| `global.cattle.systemProjectId` | first management Project with `spec.displayName === 'System'`, from **any** cluster | set if undefined |
| `global.cattle.url` | setting `server-url` value, or `''` | set if undefined |
| `global.cattle.rkePathPrefix`, `rkeWindowsPathPrefix` | RKE1 `spec.rancherKubernetesEngineConfig.prefixPath/winPrefixPath`, or `''` | set if undefined |
| `global.cattle.windows.enabled` | `true` if `cluster.workerOSs` includes windows | set if undefined |

`setIfNotSet` checks `typeof get(obj,key) === 'undefined'`, so an explicit `null` from the user wins.

**`removeGlobalValuesFrom`** (`install.vue:1389-1431`, when loading an existing app):
- Deletes `clusterId`, `clusterName`, `url`, `rkePathPrefix`, `rkeWindowsPathPrefix` and `windows.enabled` when they equal the **current** facts, then prunes empty maps.
- They are re-added on save. That is the UI's only refresh mechanism.

**Registry** (`install.vue:146-163, 345-358, 845-850, 1080-1175`):
- The registry widget is shown only if the chart's values.yaml declares `global.systemDefaultRegistry` or `global.cattle.systemDefaultRegistry`.
- Default registry for the widget = the cluster registry, else the global setting. The cluster registry is:
  - local, imported or hosted clusters: v3 `importedConfig.privateRegistryURL`;
  - provisioning v2 clusters: `system-default-registry` from the `machineSelectorConfig` entry without a `machineLabelSelector`;
  - RKE1 branch: unreachable, because `isRke1()` returns `false`.
- On load, a value already in the user's or previous values wins, using a truthy check, so `""` falls through.

**Pull secrets:**
- The pull-secret selector is shown when `repo.spec.defaultImagePullSecrets` is non-empty.
- With "skip pull secrets" selected, the UI adds `?skipPullSecrets=true` to the action URL.
- SUSE App Collection:
  - A before-save hook creates `<targetNs>/<clientSecret>-image-pull-secret` (dockerconfigjson for the repo host).
  - It then forces `global.imagePullSecrets` to that secret (`install.vue:1031-1078, 1141-1163, 1655-1696`).

**Placement:**
- **Namespace** (`install.vue:178-199`), first match wins:
  1. the existing app's namespace;
  2. `fleet-default` for cluster templates;
  3. annotation `catalog.cattle.io/namespace`;
  4. the query `namespace`.
- **Release name** (new install): annotation `catalog.cattle.io/release-name`, else the query `name`.
- **Project:**
  - From an existing namespace's `field.cattle.io/projectId`.
  - The selector lists only projects whose `spec.clusterName` is the current cluster.
- **Namespace creation:** the UI creates the namespace if it doesn't exist (`install.vue:1237-1259`).

**Dependencies:**

| Annotation | Behavior | Blocks? |
|---|---|---|
| `catalog.cattle.io/auto-install` | `name`, `name=version`, `name=match\|matching`. Each becomes a prepended chart entry with `values = {...diff(crdDefaults, crdValues), global: main.values.global}` and `releaseName = crd release-name annotation \|\| chart.name` (undefined: bug) (`chart.js:497-587`, `install.vue:1548-1568`) | no (the error is shown) |
| `catalog.cattle.io/auto-install-gvr` | GVR resolved through `versionProviding`; `values = addGlobalValuesTo({global})` (`install.vue:1528-1587`) | yes |
| `catalog.cattle.io/requires-gvr` | GVR must exist as a schema in the cluster (`chart.js:228-255`) | yes |

**Warnings** (`chart.js:175-226`):
- `requests-cpu` / `requests-memory` vs cluster capacity (new install only).
- A rancher-gatekeeper deprecation warning.
- A managed app (`catalog.cattle.io/managed` or `fleet.cattle.io/bundle-id`).
- Monitoring old/new chart banners.

### Chart-specific components (`shell/chart/**`)
All of them mutate the form values in place.

| Component | Chart | Behavior |
|---|---|---|
| `monitoring/index.vue:177-213` | rancher-monitoring | **Create only, SIU:** `global.rbac.userRoles.create/aggregateToDefaultRoles`, `prometheusSpec.{scrapeInterval,evaluationInterval:1m, retention:10d, retentionSize:50GiB, enableAdminAPI:false}`. **Force** by provider: rke2 sets `rke2IngressNginx`, `rke2Etcd` true and `rkeEtcd` false; rke (RKE1) sets `ingressNginx` true; others set `rkeEtcd` false. |
| `monitoring/ClusterSelector.vue:30-158` | rancher-monitoring | **Every mount, force** by type from `status.provider`: managed/other set `kube{ControllerManager,Scheduler,Etcd,Proxy}` false; k3s sets `k3s*` true and memory 3000Mi/1750Mi; kubeadm sets `kubeAdm*` true; rke2 sets `rke2*` true; gke sets `coreDns` false, `kubeDns` true. Switching type resets the old keys. |
| `rancher-monitoring-dashboards/index.vue:120-129` | rancher-monitoring-dashboards | Every mount: `etcd.enabled = !k3s`, `k3sServer.enabled = k3s` |
| `logging/index.vue:19-36` | rancher-logging | Every mount (also on upgrade): `additionalLoggingSources[provider.split('.')[0]].enabled = true` |
| `monitoring/alerting`, `prometheus`, `grafana` | rancher-monitoring | Existing Alertmanager secret detection; storage and persistence defaults (UI only) |
| `rancher-backup/index.vue`, `S3.vue` | rancher-backup | Monitoring off if absent; storage source and default StorageClass; S3 validation |
| `istio.vue`, `gatekeeper.vue` | rancher-istio, rancher-gatekeeper | Overlay file handling, kiali/pilot; gatekeeper edits CRD chart values |
| `install.helpers.js` | epinio, longhorn, rancher-alerting-drivers, neuvector, prometheus-federator | Hides PSP questions only; values are untouched |

### Other UI install paths
- **`shell/dialog/InstallExtensionDialog.vue:226-310`** (UI extensions): namespace `cattle-ui-plugin-system`. It sets only `global.cattle.systemDefaultRegistry`, and only if `image.repository` starts with `rancher/` and the setting is non-empty. Extensions are also checked against `kube-version`, `rancher-version`, `ui-version` and `ui-extensions-version` (`shell/config/uiplugins.js`).
- **`shell/utils/uiplugins.ts:132-229`** (Harvester UI extension): values `{}`. `addGlobalValuesTo` is a TODO.
- **`shell/components/InstallHelmCharts.vue`** (reusable, no consumer found): shallow-spreads globals, so `extraValues.global` replaces them all. `systemProjectId` is always `''` (bug).
- **Fleet HelmOp (`shell/edit/fleet.cattle.io.helmop.vue:760-820`)** for App Collection: `global.imagePullSecrets` plus a downstream Secret.
- **RKE2 cluster create (`rke2.vue:1613-1621`)**: Harvester cloud provider add-on gets `global.cattle.clusterName = metadata.name`.

---

## Rancher server

### Catalog API install/upgrade (`pkg/catalogv2/helmop`)
**No computed chart values are injected.** Apart from pull secrets, the request is passed through.

- **CLI flags** (`operation.go:391-569`):
  - Upgrade forces `install=true` and defaults `historyMax` to 5.
  - Install with exactly one chart and no release name adds `--generate-name`.
  - Install with more than one chart runs `upgrade --install`.
  - Always adds the label `catalog.cattle.io/cluster-repo-name=<repo>`.
  - Renames flags for Helm v4 (`atomic`→`rollback-on-failure`, `force`→`force-replace`, `wait`→`--wait=watcher`).
- **Chart.yaml annotation injection** (`operation.go:613-691`): request `annotations` are written into the packaged top-level Chart.yaml. The chart's `values.yaml` is captured as `ChartBaseValues`. Charts are fetched with `skipFilter=true`, so **`kube-version` / `rancher-version` are not enforced at install time**.
- **Namespace** (`operation.go:918-983`): created if missing. It gets `field.cattle.io/projectId` from `projectId`, and the code waits up to 30s for project roles.
- **Pull secrets** (`pull_secrets.go`):
  - **Gate:** only for the repo named `rancher-charts`, and not when `?skipPullSecrets=true`.
  - **When:** only if the chart's values.yaml declares `global.cattle.imagePullSecrets`, `global.imagePullSecrets` or `imagePullSecrets`.
  - **Registry used:** `global.cattle.systemDefaultRegistry` **from the request values**. If it is empty, managed secrets are deleted.
  - **Secrets created:** for each `repo.spec.defaultImagePullSecrets`, a source secret from `cattle-system` is filtered to that registry's auth and copied into the release namespace as `<release>-<src>`.
  - **Values:** the secrets are **appended** to each declared path, keeping the user's entries.
- **Helm-operation pod:** `cattle.io/os=linux` and control-plane tolerations, plus the user's `operationTolerations`, optional `automaticCPTolerations`, and the shell image (with the cluster registry prefix when set).

### Rancher-managed system charts (`pkg/catalogv2/system`, `pkg/controllers/dashboard/*`)
Installed by Rancher itself with computed values. Desired values are JSON-merge-patched onto the live release.

| Controller | Charts | Computed values |
|---|---|---|
| systemcharts | remotedialer-proxy, rancher-webhook (downstream), rancher-turtles, system-upgrade-controller; always uninstalls rancher-operator and rancher-provisioning-capi | `global.cattle.systemDefaultRegistry` (setting; `""` when a cluster registry override is set), `global.cattle.imagePullSecrets` or top-level `imagePullSecrets`, `image.repository` with the registry override, `priorityClassName`, and the per-chart key of ConfigMap `cattle-system/rancher-config` (highest precedence) |
| webhookchart | rancher-webhook (local) | Same registry and pull secrets, `mcm.enabled`, and `WebhookDeploymentCustomization` from the local Cluster |
| fleetcharts | fleet-crd, fleet | registry, pull secrets, `apiServerURL` (server-url), `apiServerCA` (cacerts), `agentTLSMode`, `gitops.enabled`, proxy env, `bootstrap.*` |
| hostedcluster | rancher-aks/eks/gke-operator(-crd) | registry, pull secrets, proxy env, `additionalTrustedCAs` |

### Cluster facts the server already derives
These are the sources documented in [facts.md](facts.md):
- **Distribution and provider:**
  - `status.driver` is set from the version string: k3s/k3os, rke2/rancherd, or a hosted driver.
  - `status.provider` comes from kubernetes-provider-detector.
- **Windows:** `status.windowsWorkerCount` / `linuxWorkerCount` are counted from node labels.
- **Cluster registry:**
  - Imported or hosted clusters: `spec.importedConfig.privateRegistryURL`.
  - Provisioning v2: `machineGlobalConfig` or `machineSelectorConfig` (`pkg/provisioningv2/image/resolve.go`).
- **System project:** label `authz.management.cattle.io/system-project=true` (`pkg/project/project.go`).
- **Chart annotations read server-side:**
  - `rancher-version` / `kube-version` / Chart `kubeVersion` are used **only to filter the index listing** (`pkg/catalogv2/content/content.go:424-496`).
  - `auto-install`, `permits-os`, `namespace`, `release-name`, `hidden`, `certified` and `scope` are never read by the server.

---

## Terraform provider (`rancher2_app_v2`)

Files: `rancher2/resource_rancher2_app_v2.go`, `structure_app_v2.go`, `schema_app_v2.go`.

| Behavior | Where |
|---|---|
| Requires the cluster to be active | `resource_rancher2_app_v2.go:44-50` |
| `system_default_registry` defaults to setting `system-default-registry` **read from cluster `local`**. The cluster-level registry is never consulted. | `:53-60, 91-104` |
| `global` merge (`mergeGlobalMaps`): **forces** `global.systemDefaultRegistry`; forces `global.cattle.{clusterId, clusterName, systemDefaultRegistry}`, keeping other cattle keys; **replaces `global.cattle` or `global` wholesale** when absent or empty | `structure_app_v2.go:128-159` |
| Does **not** set `url`, `systemProjectId`, `windows.enabled`, or any cluster-type values | — |
| `catalog.cattle.io/auto-install`: one `name=version` entry; `""`/`match` means the main version; values `{global}`; `wait` forced when there is a dependency | `:81-101, 170-174` |
| `release-name` / `namespace` annotations forced **only for `certified: rancher`** | `:102-112` |
| Waits for the operation with no timeout and returns the pod logs on error | `resource_rancher2_app_v2.go:204-226` |

---

## What charts consume

Taken from the latest stable version of each chart in rancher/charts, ob-team-charts and prometheus-federator.

| Path | Charts | Effect when missing |
|---|---|---|
| `global.cattle.systemDefaultRegistry` | nearly every chart with templates (most `-crd` charts excepted) | images pulled from their default registry (longhorn: `docker.io`) |
| `global.cattle.clusterId` | rancher-monitoring, rancher-monitoring-dashboards, rancher-project-monitoring, prometheus-federator, helm-project-operator, rancher-istio (kiali), rancher-pushprox | `/k8s/clusters//` Grafana/Kiali URLs; `externalUrl` falls back to in-cluster; fleet ServiceMonitors need exactly `local`; namespaces not tied to Rancher projects (federator) |
| `global.cattle.clusterName` | rancher-monitoring, rancher-monitoring-dashboards, rancher-project-monitoring, rancher-pushprox, neuvector, rancher-cis-benchmark, rancher-compliance, harvester-cloud-provider | null `metricRelabelings`; pushprox renders `[{}, {}]`; empty operator env |
| `global.cattle.url` | rancher-monitoring, rancher-project-monitoring, prometheus-federator, helm-project-operator, neuvector | in-cluster URLs; broken Project Monitoring (#49955); broken neuvector SSO |
| `global.cattle.systemProjectId` | prometheus-federator, helm-project-operator | system namespaces not excluded. Must be a string. |
| `global.cattle.projectLabel` | prometheus-federator, helm-project-operator | defaults to `field.cattle.io/projectId` |
| `global.cattle.windows.enabled` | rancher-logging (read); rancher-monitoring (declared, never read) | Windows agents silently disabled |
| `global.cattle.windowsCluster.*` | longhorn | no Linux tolerations or nodeSelector on Windows clusters |
| `global.cattle.psp.enabled` | many (subcharts, operators) | off; charts default to `false`. Not injected by anyone; should stay false on k8s ≥ 1.25. |
| `global.cattle.imagePullSecrets` | harvester-csi-driver | none |
| `global.imagePullSecrets` | rancher-monitoring(-crd), rancher-monitoring-dashboards, rancher-project-monitoring, prometheus-federator, helm-project-operator, longhorn, epinio | none |
| `global.systemDefaultRegistry` (non-cattle) | **no current chart** | — |

Provider toggles:
- **rancher-monitoring, Chart.yaml dependency `condition:`s** (evaluated before templates, so a chart-side `lookup` can't flip them):
  - `rke{ControllerManager,Scheduler,Proxy,Etcd,IngressNginx}`
  - `rke2{ControllerManager,Scheduler,Proxy,Etcd,IngressNginx}`
  - `k3sServer`
  - `kubeAdm{ControllerManager,Scheduler,Proxy,Etcd}`
  - `hardenedKubelet`, `hardenedNodeExporter`, `windowsExporter`
- **rancher-monitoring, toggled in templates:** `ingressNginx`, `kube{ControllerManager,Etcd,Scheduler,Proxy}`, `windowsMonitoring.enabled`.
- **rancher-logging, toggled in templates:** `additionalLoggingSources.{rke,rke2,k3s,aks,eks,gke,kubeAudit}.enabled`, `k3s.container_engine`.

Helm behaviors that matter for rules:
- **A missing leaf renders `""`**, so `if` is false.
- **`len nil` is a render error.**
- **A missing `global.cattle` map** makes every `.Values.global.cattle.X` a nil-pointer error.
- **Commented validators still run:** templates like `#{{ fail }}` execute; only the output is commented out.
- **Live-cluster guard:** most validators sit behind `lookup` of ClusterRoles, so they only fire against a live cluster.

## Chart annotations

| Annotation | Read by | Effect |
|---|---|---|
| `catalog.cattle.io/auto-install` | UI, Terraform | install a dependency first |
| `catalog.cattle.io/auto-install-gvr` | UI | install the provider of a GVR; blocks if none |
| `catalog.cattle.io/requires-gvr` | UI | blocks if the GVR is missing (no chart uses it) |
| `catalog.cattle.io/provides-gvr` | UI | used to resolve the two above |
| `catalog.cattle.io/namespace`, `release-name` | UI (always), Terraform (certified only) | forced placement |
| `catalog.cattle.io/permits-os` | UI | disables versions for incompatible worker OSs. Defaults to `linux` for Rancher repos. (A `permit-os` typo appears in 9 old chart versions.) |
| `catalog.cattle.io/rancher-version`, `kube-version` | server (index filter), UI (extensions only) | hides incompatible versions; not checked at install time |
| `catalog.cattle.io/scope` | UI | hides `management` charts on downstream clusters and vice versa |
| `catalog.cattle.io/requests-cpu`, `requests-memory` | UI | capacity warning |
| `catalog.cattle.io/certified`, `type`, `hidden`, `deprecated`, `experimental`, `featured`, `display-name`, `ui-component`, `deploys-on-os` | UI | listing and UX only |
| `catalog.cattle.io/os` | nobody | defined, never read |

---

## Known bugs found during the inventory

To report upstream separately. Not fixed by this library unless noted.

| Where | Bug | Library |
|---|---|---|
| dashboard `install.vue:1347` | `systemProjectId` taken from any cluster's "System" project | fixed in `global.system-project-id` |
| dashboard `install.vue:1564` | CRD dependency release-name fallback is `chart.name` (undefined) | fixed in `deps.auto-install` |
| dashboard registry widget | unchecking the registry drops both keys instead of sending `""` | "no registry" supported via `PreservePaths` |
| dashboard `InstallHelmCharts.vue` | reads `spec.chartDisplayName === 'System'`, so `systemProjectId` is always `''` | n/a |
| rancher `systemcharts/controller.go:173-174` | uninstall uses `ChartName` instead of `ReleaseName` | n/a |
| rancher `pull_secrets.go:282` | source secrets always read from `cattle-system`; `SecretReference.Namespace` ignored | n/a |
| rancher `pull_secrets.go:358` | a secret with nil labels is treated as Rancher-managed and overwritten | n/a |
| terraform `structure_app_v2.go:133` | `len(global) > 0` should be `len(globalCattle) > 0` | n/a (Terraform logic replaced) |
| chart rancher-pushprox `_helpers.tpl:106-121` | always appends empty relabel dicts, producing `metricRelabelings: [{}, {}]`. This is the `- {}` symptom from #43406. | n/a (chart fix) |
| charts rancher-monitoring, -dashboards | several ServiceMonitors render null `metricRelabelings` without `clusterName` | mitigated by `global.cluster-name` |
| chart rancher-monitoring | `windowsExporter` condition has no values key; its values live under `prometheus-windows-exporter` | n/a (chart fix) |
| chart longhorn | reads `windowsCluster.enabled`, which nobody injects | planned `longhorn.windows` |
