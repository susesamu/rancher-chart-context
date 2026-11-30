# Rule catalog

Rules run in the order below (`rules.Default`). Each has a stable **ID** that appears in
`Injection.RuleID`, `Diagnostic.RuleID`, `Dependency.RuleID` and the injection record.
**Never rename an ID once released**, because records persisted on releases refer to it.

Mode legend (see [semantics.md](semantics.md)):
- **SIU** (set-if-unset): writes only if the user didn't set the key.
- **adopted**: the key already holds exactly the value the rule would write. It is recorded, but nothing changes.

All rules are implemented. "opt-in" rules run only with `rules.Options{EnableNewWindowsRules: true}`.

| Order | ID | Kind | Default |
|---|---|---|---|
| 1 | `global.cluster-id` | value | on |
| 2 | `global.cluster-name` | value | on |
| 3 | `global.url` | value | on |
| 4 | `global.system-project-id` | value | on |
| 5 | `global.windows` | value | on |
| 6 | `global.registry` | value | on |
| 7 | `monitoring.cluster-type` | chart value | on |
| 8 | `monitoring-dashboards.cluster-type` | chart value | on |
| 9 | `logging.provider-sources` | chart value | on |
| 10 | `longhorn.windows` | chart value | opt-in |
| 11 | `monitoring.windows` | chart value | opt-in |
| 12 | `target.namespace` | placement | on |
| 13 | `target.release-name` | placement | on |
| 14 | `deps.auto-install-gvr` | dependency | on |
| 15 | `deps.auto-install` | dependency | on |
| 16 | `deps.requires-gvr` | validation | on |
| 17 | `os.permits` | validation | on |
| 18 | `version.rancher` | validation | on (warning; blocking with `BlockOnVersionMismatch`) |
| 19 | `version.kube` | validation | on (warning; blocking with `BlockOnVersionMismatch`) |
| 20 | `scope` | validation | on |
| 21 | `resources` | validation | on |
| 22 | `managed` | validation | on |

Ordering matters in three places:
- Dependency rules run after all value rules, because they copy the main chart's fully resolved `global`.
- `deps.auto-install-gvr` runs before `deps.auto-install`, so GVR providers are installed before CRD charts, as in the UI.
- Validations run last and only produce diagnostics.

Engine diagnostics that don't come from a rule (e.g. an unreadable injection record) use the rule ID `engine`.

---

## Generic values

These apply to **every chart**. They are all SIU, and none of them writes an empty string when its fact is
missing; charts already default those keys.

### `global.cluster-id` (G1)

| | |
|---|---|
| Writes | `global.cattle.clusterId` |
| Value | `Facts.Cluster.ID`: `local`, `c-xxxxx` or `c-m-xxxxx` |
| When | `Cluster.ID` non-empty |
| Today | UI `install.vue:1354` (SIU). Terraform `structure_app_v2.go:134` (**forces** it). |
| Change vs today | The user's value wins, also on the Terraform path. |
| Charts that need it | rancher-monitoring (Grafana proxy path, Prometheus/Alertmanager `externalUrl`, `cluster_id` relabel; must be exactly `local` on the local cluster), rancher-monitoring-dashboards, prometheus-federator / helm-project-operator, rancher-istio (kiali web root), rancher-pushprox |
| Symptom when missing | `/k8s/clusters//...` URLs, a broken Grafana ingress (rancher/rancher#43406) |

### `global.cluster-name` (G2)

| | |
|---|---|
| Writes | `global.cattle.clusterName` |
| Value | `Cluster.DisplayName`, falling back to `Cluster.ID` |
| When | the result is non-empty |
| Today | UI `install.vue:1355` (`nameDisplay`). Terraform forces it. |
| Charts that need it | rancher-monitoring, rancher-monitoring-dashboards, rancher-pushprox, neuvector (`RANCHER_CLUSTER_NAME`), rancher-cis-benchmark, rancher-compliance, harvester-cloud-provider |
| Symptom when missing | Several ServiceMonitors render `metricRelabelings:` as null. rancher-pushprox renders `- {}`, an invalid Prometheus config (#43406). |

### `global.url` (G3)

| | |
|---|---|
| Writes | `global.cattle.url` |
| Value | `Facts.Rancher.ServerURL` (setting `server-url`) |
| When | non-empty. The UI writes `""` when the setting is unset; this rule writes nothing. |
| Today | UI `install.vue:1372`. Terraform: **not set at all**. |
| Charts that need it | prometheus-federator / helm-project-operator (`--cattle-url`), rancher-monitoring (`externalUrl`, together with clusterId), neuvector (`RANCHER_EP`, used for Rancher SSO, which is enabled by default) |
| Symptom when missing | Project Monitoring graphs broken (rancher/rancher#49955), broken neuvector SSO |

### `global.system-project-id` (G4)

| | |
|---|---|
| Writes | `global.cattle.systemProjectId` |
| Value | `Facts.Cluster.SystemProjectID` (`p-xxxxx`, without the cluster prefix) |
| When | non-empty |
| Today | UI `install.vue:1347`. Terraform: not set. |
| Change vs today | **Bug fixed.** The UI takes the first project named "System" across **all** clusters. The adapter must scope the lookup to the target cluster (see [facts.md](facts.md)). |
| Charts that need it | prometheus-federator / helm-project-operator. It must be a **string**, because the chart calls `len` on it and `len nil` is a render error. The rule writes a string or nothing. |
| Symptom when missing | System-project namespaces are not excluded from project monitoring, and project release namespaces are disabled |

### `global.windows` (G5)

| | |
|---|---|
| Writes | `global.cattle.windows.enabled: true` |
| When | `Cluster.WindowsWorkers > 0` |
| Today | UI `install.vue:1376` (`cluster.workerOSs`). Terraform: not set. |
| Change vs today | Dropped the UI's RKE1 fallback on provider `rke.windows`. |
| Charts that need it | rancher-logging (Windows node agents). rancher-monitoring declares the key but never reads it (see the planned `monitoring.windows`). |
| Note | A user's explicit `false` equals the chart default, so it is treated as unset and `true` is injected, exactly as the UI does. Put the path in `Input.PreservePaths` to really opt out. |

### `global.registry` (G6)

| | |
|---|---|
| Writes | `global.systemDefaultRegistry` **and** `global.cattle.systemDefaultRegistry` |
| When | the chart's `values.yaml` **declares** either key, with any value. This is the UI's `showCustomRegistry`. |
| Precedence | 1. A registry the **user set** on either path (`global.systemDefaultRegistry` is checked first) is mirrored to the other path. 2. `Cluster.PrivateRegistryURL`. 3. `Rancher.SystemDefaultRegistry`. 4. Nothing. |
| "No registry" | Send `""` **and** list the path in `Input.PreservePaths`. `""` alone equals the chart default and is treated as unset. |
| Today | UI `install.vue:146-163, 345-358, 845-850, 1357-1360`. Terraform forces the global setting read from the `local` cluster and ignores the cluster registry. |
| Change vs today | The cluster registry now wins on the Terraform path too. An explicit "no registry" choice is now supported; the UI's truthy check made `""` fall through. |
| Ordering | Must run **before** helmop's pull-secret handling, which decides whether to inject `imagePullSecrets` from `global.cattle.systemDefaultRegistry` in the request values. |
| Charts | Nearly every chart that has templates; see [current-behavior.md](current-behavior.md#what-charts-consume). No current chart reads the non-cattle `global.systemDefaultRegistry`; it is written for UI parity. |

**Not ported (RKE1 is EOL):** `global.cattle.rkePathPrefix` and `global.cattle.rkeWindowsPathPrefix` (`install.vue:1373-1374`), the RKE1 private-registry lookup (already unreachable in the UI), and the `rke` monitoring branch.

---

## Placement

Both rules apply **whenever the annotation is present**, as the UI does. Terraform only applies them
to `catalog.cattle.io/certified: rancher` charts; the UI behavior wins.

| | Install | Upgrade |
|---|---|---|
| Requested value empty | forced to the annotation | forced to the annotation |
| Requested equals annotation | forced (no message) | forced (no message) |
| Requested differs | forced to the annotation, plus an **info** diagnostic | **kept**, plus a **warning**. The deployed release's namespace and name identify it and are never changed. |

### `target.namespace` (P1)
- Annotation: `catalog.cattle.io/namespace`.
- Sets `Result.Target.Namespace` and `NamespaceForced`.
- Today: UI `install.vue:178-199`; Terraform `structure_app_v2.go:102-112`.

### `target.release-name` (P2)
- Annotation: `catalog.cattle.io/release-name`.
- Sets `Result.Target.ReleaseName` and `ReleaseNameForced`.
- Today: UI `install.vue:224-236` (new install only); Terraform as above.

---

## Dependencies

### `deps.auto-install` (D1)

`catalog.cattle.io/auto-install` is a comma-separated list. Each entry becomes a `Dependency` to install
**before** the main chart, in the annotation's order.

| Entry | Version |
|---|---|
| `name` | latest: `""` without an index, otherwise what `Index.Find(..., "")` returns |
| `name=1.2.3` | exactly `1.2.3` |
| `name=match`, `name=matching`, `name=` | the main chart's version |
| `=x`, `a=1=2` | ignored, with a **warning** |

For each dependency:
- **Release name:** the dependency chart's own `catalog.cattle.io/release-name`, else its name. **Bug fixed:** the UI falls back to an undefined field (`install.vue:1564`).
- **Values:** `Input.DependencyValues[name]` with `global` **replaced** by a copy of the main chart's resolved `global`. This is what the UI does (`crdValuesToInstall`).
- **Namespace:** `Result.Target.Namespace`.
- **With an `Index`:** `Resolved=true` and the exact version is filled in. A missing chart gives a **warning**, matching the UI where the message is shown but does not block. An index error fails `Resolve`.
- **Without an `Index`:** `Resolved=false`, and the caller resolves name and version.

Today: UI `chart.js:497-587`, `install.vue:1548-1568`. Terraform `structure_app_v2.go:81-101` supports only a single `name=version` entry.

Every auto-install chart in rancher/charts today uses `<name>-crd=match`: elemental, epinio, fleet, longhorn, neuvector, the rancher aks/eks/gke operators, rancher-backup, rancher-cis-benchmark, rancher-compliance, rancher-gatekeeper, rancher-logging, rancher-monitoring, rancher-supportability-review, sriov, ui-plugin-operator.

---

## Chart-specific values

All are SIU. The UI forces these on every form mount, but the user can change them afterwards, so they behave as defaults.

They only set keys that **the chart version's values.yaml declares**. Keys come and go between versions, and the UI writes some
that no supported version has. For example, rancher-monitoring's `k3sControllerManager`, `k3sScheduler` and `k3sProxy` are
missing from every line from 107 to 109.

A value equal to the chart's default is not written (see [semantics.md](semantics.md)). Each of these rules adds one
**info** diagnostic when it changed something.

### `monitoring.cluster-type` (C1)

Chart `rancher-monitoring`. Enables the exporters that match the cluster's distribution. The exporters are Chart.yaml dependency
`condition:`s, so values are the only way to turn them on. A chart-side `lookup` couldn't do it.

Cluster type comes from `Facts.Cluster.Type`. The groups follow the UI's ClusterSelector, which matches `status.provider` exactly:

| Group | Types | Values (when declared and not already the default) |
|---|---|---|
| rke2 | `rke2` | `rke2{ControllerManager,Scheduler,Proxy,Etcd,IngressNginx}.enabled: true` |
| k3s | `k3s` | `k3sServer.enabled: true`; `prometheus.prometheusSpec.resources.requests.memory: 1750Mi` (the limit `3000Mi` is already the default) |
| kubeadm | `kubeadm` | `kubeAdm{ControllerManager,Scheduler,Proxy,Etcd}.enabled: true` |
| managed | `aks`, `eks`, `gke` | `kube{ControllerManager,Scheduler,Etcd,Proxy}.enabled: false` (already defaults, so nothing is written) |
| other | `harvester`, `rke1`, `other` | same as managed |
| — | `gke` | also `coreDns.enabled: false`, `kubeDns.enabled: true` |
| — | all | `rkeEtcd.enabled: false` (already the default) |

- Source: `shell/chart/monitoring/ClusterSelector.vue` (every mount) and `index.vue:203-212` (new install).
- **Cluster type changes:** when the type changes between install and upgrade, the injection record drops the old type's values. The UI resets them by hand, and on leaving k3s it sets the Prometheus memory limit to `1500Mi`, which is below the chart default. The library doesn't copy that.

### `monitoring-dashboards.cluster-type` (C2)

Chart `rancher-monitoring-dashboards` (from ob-team-charts). Sets `etcd.enabled = !k3s` and `k3sServer.enabled = k3s`.
The chart defaults (`etcd: false`, `k3sServer: true`) already match k3s, so only other cluster types get values.
Source: `shell/chart/rancher-monitoring-dashboards/index.vue:120-129`.

### `logging.provider-sources` (C3)

Chart `rancher-logging`. Sets `additionalLoggingSources.<type>.enabled: true` for `rke2`, `k3s`, `aks`, `eks` and `gke`.

- Source: `shell/chart/logging/index.vue:19-36`.
- **The UI writes undeclared keys:** it uses `status.provider` split on `.` as the key, so it can write keys the chart doesn't have (e.g. `harvester`).
- **RKE1's `rke` source** is not ported.

### `longhorn.windows` (C4, opt-in)

Chart `longhorn`. Sets `global.cattle.windowsCluster.enabled: true` when the cluster has Windows workers.
- **Why:** Longhorn reads `windowsCluster.*`, not the generic `windows.enabled` the UI injects. Without this, its Linux components don't get the
  Windows-cluster tolerations and node selectors.
- **Status:** new behavior, so it's off by default until the Longhorn chart owners confirm.

### `monitoring.windows` (C5, opt-in)

Chart `rancher-monitoring`. Sets `windowsMonitoring.enabled: true` when the cluster has Windows workers.
- **Why:** the chart declares `global.cattle.windows.enabled` but never reads it.
- **Pending:** confirmation from the monitoring chart owners. The `windowsExporter` dependency condition has no values key, and its values live under
  `prometheus-windows-exporter`.

---

## More dependencies

### `deps.auto-install-gvr` (D2)

For each GVR in `catalog.cattle.io/auto-install-gvr` (comma list), this rule finds the providing chart with `Index.FindProviding` in the
same repo and adds it as a dependency before any CRD chart.
- **Values:** the main chart's resolved `global`.
- **Release name:** the provider's `catalog.cattle.io/release-name`, else its chart name.
- **Nothing provides a GVR:** **blocking**.
- **No `Index`:** **warning**, because the providers can't be resolved.
- Source: `install.vue:1528-1587`.

### `deps.requires-gvr` (D3)

Blocks when a GVR in `catalog.cattle.io/requires-gvr` is not served by the cluster.
- **Entry format:** `<schema id>` (any version) or `<schema id>/<version>`, matched against `Facts.Cluster.InstalledGVRs`.
- **Skipped** when that fact is nil (unknown).
- Source: `chart.js:228-255`.
- No chart in rancher/charts uses this annotation today.

---

## Validations

These only produce diagnostics.

| ID | Check | Severity | Skipped when | Source |
|---|---|---|---|---|
| `os.permits` (V1) | Every worker OS must be in `catalog.cattle.io/permits-os`. The annotation defaults to `linux` for Rancher repos and to unrestricted otherwise. With no worker counts, linux is assumed. | warning | third-party chart without the annotation | `catalog.ts:790-811, 950-955` |
| `version.rancher` (V2) | `catalog.cattle.io/rancher-version` vs `Rancher.Version`. Mirrors the server's index filter: when the only failure is a prerelease, it re-checks without it, so `v2.14.0-rc1` matches `>= 2.14.0-0 < 2.15.0-0`. Note that `v2.14-head` parses as `2.14.0-head` and matches, as on the server. | warning, or blocking with `BlockOnVersionMismatch` | version empty or not semver (info) | `content.go:444-463` |
| `version.kube` (V3) | `catalog.cattle.io/kube-version` **and** Chart.yaml `kubeVersion` vs `Cluster.KubernetesVersion`, with no prerelease retry (as on the server) | same as V2 | version empty or not semver (info) | `content.go:466-483` |
| `scope` (V4) | `management` charts only on the local cluster (`IsLocal` or ID `local`); `downstream` charts never on it | blocking | other values | `catalog.ts:113-137` |
| `resources` (V5) | `catalog.cattle.io/requests-cpu` / `requests-memory` vs available capacity. Quantities are parsed like the UI's `parseSi` (`4500m`, `4000Mi`, `1G`); an unknown unit is a warning, whereas the UI silently ignores it. | warning | upgrades (UI parity), unknown capacity | `chart.js:175-210` |
| `managed` (V6) | The deployed chart has `catalog.cattle.io/managed` (`true` means Rancher, otherwise the manager's name) or `fleet.cattle.io/bundle-id` (Fleet) | warning | installs | `catalog.cattle.io.app.js:115-126` |

Unparseable constraints are warnings and never block. The server keeps such versions too.

## Out of scope

These stay where they are, either because they do I/O or because they are UI form behavior rather than mandatory values:

| Behavior | Stays in |
|---|---|
| `imagePullSecrets` injection and managed pull-secret lifecycle | helmop `pull_secrets.go` |
| SUSE Application Collection pull-secret creation | helmop |
| Namespace creation, `field.cattle.io/projectId` annotation, helm-operation pod tolerations | helmop |
| Monitoring create-only defaults (`scrapeInterval`, retention…), Alertmanager secret detection, storage pickers (monitoring, rancher-backup), Istio overlay, Gatekeeper CRD form, PSP question hiding, `questions.yaml` defaults | UI |
| `rancher-project-monitoring` values | prometheus-federator's operator (`internal/helm-project-operator/controllers/project/values.go`) |
| Rancher-managed system charts (systemcharts, fleetcharts, webhookchart, hostedcluster) | Rancher (own merge-patch semantics; may reuse G6 later) |
| Cluster-provisioning add-on charts (e.g. Harvester cloud provider in `rke2.vue:1613`) | UI / provisioning |
