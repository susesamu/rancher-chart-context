# Rule catalog

Rules run in the order below (`rules.Default`). Each has a stable **ID** that appears in
`Injection.RuleID`, `Diagnostic.RuleID`, `Dependency.RuleID` and the injection record.
**Never rename an ID once released**, because records persisted on releases refer to it.

Mode legend (see [semantics.md](semantics.md)):
- **SIU** (set-if-unset): writes only if the user didn't set the key.
- **adopted**: the key already holds exactly the value the rule would write. It is recorded, but nothing changes.

Status: ✅ implemented, 🗓 planned (IMPLEMENTATION_PLAN.md §11).

| Order | ID | Kind | Status |
|---|---|---|---|
| 1 | `global.cluster-id` | value | ✅ |
| 2 | `global.cluster-name` | value | ✅ |
| 3 | `global.url` | value | ✅ |
| 4 | `global.system-project-id` | value | ✅ |
| 5 | `global.windows` | value | ✅ |
| 6 | `global.registry` | value | ✅ |
| 7 | `target.namespace` | placement | ✅ |
| 8 | `target.release-name` | placement | ✅ |
| 9 | `deps.auto-install` | dependency | ✅ |

Ordering matters in two places:
- Dependency rules run **last**, because they copy the main chart's fully resolved `global`.
- Chart-specific rules (planned) run between the generic values and placement.

---

## Generic values

These apply to **every chart**. They are all SIU, and none of them writes an empty string when its fact is
missing (§9.4); charts already default those keys.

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
| Value | `Cluster.DisplayName`, falling back to `Cluster.ID` (§9.8) |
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
| Change vs today | **Bug fixed (§9.1).** The UI takes the first project named "System" across **all** clusters. The adapter must scope the lookup to the target cluster (see [facts.md](facts.md)). |
| Charts that need it | prometheus-federator / helm-project-operator. It must be a **string**, because the chart calls `len` on it and `len nil` is a render error. The rule writes a string or nothing. |
| Symptom when missing | System-project namespaces are not excluded from project monitoring, and project release namespaces are disabled |

### `global.windows` (G5)

| | |
|---|---|
| Writes | `global.cattle.windows.enabled: true` |
| When | `Cluster.WindowsWorkers > 0` |
| Today | UI `install.vue:1376` (`cluster.workerOSs`). Terraform: not set. |
| Change vs today | Dropped the UI's RKE1 fallback on provider `rke.windows` (§9.2). |
| Charts that need it | rancher-logging (Windows node agents). rancher-monitoring declares the key but never reads it (see the planned `monitoring.windows`). |
| Note | A user's explicit `false` equals the chart default, so it is treated as unset and `true` is injected, exactly as the UI does. Put the path in `Input.PreservePaths` to really opt out. |

### `global.registry` (G6)

| | |
|---|---|
| Writes | `global.systemDefaultRegistry` **and** `global.cattle.systemDefaultRegistry` |
| When | the chart's `values.yaml` **declares** either key, with any value. This is the UI's `showCustomRegistry`. |
| Precedence | 1. A registry the **user set** on either path (`global.systemDefaultRegistry` is checked first) is mirrored to the other path. 2. `Cluster.PrivateRegistryURL`. 3. `Rancher.SystemDefaultRegistry`. 4. Nothing (§9.4). |
| "No registry" | Send `""` **and** list the path in `Input.PreservePaths`. `""` alone equals the chart default and is treated as unset (§9.1). |
| Today | UI `install.vue:146-163, 345-358, 845-850, 1357-1360`. Terraform forces the global setting read from the `local` cluster and ignores the cluster registry. |
| Change vs today | The cluster registry now wins on the Terraform path too (§9.3). An explicit "no registry" choice is now supported; the UI's truthy check made `""` fall through. |
| Ordering | Must run **before** helmop's pull-secret handling, which decides whether to inject `imagePullSecrets` from `global.cattle.systemDefaultRegistry` in the request values. |
| Charts | Nearly every chart that has templates; see [current-behavior.md](current-behavior.md#what-charts-consume). No current chart reads the non-cattle `global.systemDefaultRegistry`; it is written for UI parity. |

**Not ported (§9.2, RKE1 is EOL):** `global.cattle.rkePathPrefix` and `global.cattle.rkeWindowsPathPrefix` (`install.vue:1373-1374`), the RKE1 private-registry lookup (already unreachable in the UI), and the `rke` monitoring branch.

---

## Placement

Both rules apply **whenever the annotation is present**, as the UI does. Terraform only applies them
to `catalog.cattle.io/certified: rancher` charts; the UI behavior wins (§9.6).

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
- **Release name:** the dependency chart's own `catalog.cattle.io/release-name`, else its name. **Bug fixed (§9.1):** the UI falls back to an undefined field (`install.vue:1564`).
- **Values:** `Input.DependencyValues[name]` with `global` **replaced** by a copy of the main chart's resolved `global`. This is what the UI does (`crdValuesToInstall`).
- **Namespace:** `Result.Target.Namespace`.
- **With an `Index`:** `Resolved=true` and the exact version is filled in. A missing chart gives a **warning**, matching the UI where the message is shown but does not block. An index error fails `Resolve`.
- **Without an `Index`:** `Resolved=false`, and the caller resolves name and version.

Today: UI `chart.js:497-587`, `install.vue:1548-1568`. Terraform `structure_app_v2.go:81-101` supports only a single `name=version` entry.

Every auto-install chart in rancher/charts today uses `<name>-crd=match`: elemental, epinio, fleet, longhorn, neuvector, the rancher aks/eks/gke operators, rancher-backup, rancher-cis-benchmark, rancher-compliance, rancher-gatekeeper, rancher-logging, rancher-monitoring, rancher-supportability-review, sriov, ui-plugin-operator.

---

## Planned rules

| ID | Kind | Effect | Source today | Notes |
|---|---|---|---|---|
| `monitoring.cluster-type` (C1) | chart | rancher-monitoring exporters by cluster type (listed below) | `shell/chart/monitoring/ClusterSelector.vue:30-158`, `index.vue:203-212` | SIU (§9.5). The toggles are Chart.yaml `condition:`s, so values are the only way to flip them. |
| `monitoring-dashboards.cluster-type` (C2) | chart | `etcd.enabled = !k3s`, `k3sServer.enabled = k3s` | `shell/chart/rancher-monitoring-dashboards/index.vue:120-129` | SIU |
| `logging.provider-sources` (C3) | chart | `additionalLoggingSources.<type>.enabled = true` for rke2, k3s, aks, eks, gke | `shell/chart/logging/index.vue:19-36` | SIU. The UI forces it on every mount, including upgrades. |
| `longhorn.windows` (C4) | chart | `global.cattle.windowsCluster.enabled = true` on clusters with Windows workers | new | Off by default (§9.7). Longhorn reads `windowsCluster.*`, not `windows.enabled`. |
| `monitoring.windows` (C5) | chart | `windowsMonitoring.enabled = true` on clusters with Windows workers | new | Off by default (§9.7) |
| `deps.auto-install-gvr` (D2) | dependency | `catalog.cattle.io/auto-install-gvr` is resolved through `Index.FindProviding`. **Blocking** if nothing provides it. | `install.vue:1528-1587` | |
| `deps.requires-gvr` (D3) | validation | **Blocking** if the GVR is not installed | `chart.js:228-255` | No chart uses it today |
| `os.permits` (V1) | validation | `catalog.cattle.io/permits-os` vs worker OSs. Defaults to `linux` for Rancher repos. | `catalog.ts:790-811, 950-955` | warning |
| `version.rancher` (V2) | validation | `catalog.cattle.io/rancher-version` vs `Rancher.Version` | server: index listing only (`content.go:444-463`) | warning, blocking by option (§9.10) |
| `version.kube` (V3) | validation | `catalog.cattle.io/kube-version` and Chart `kubeVersion` vs the cluster version | server: index listing only | warning, blocking by option (§9.10) |
| `scope` (V4) | validation | `catalog.cattle.io/scope` (`management`/`downstream`) vs `Cluster.IsLocal` | UI hides the chart (`catalog.ts:113-137`) | blocking |
| `resources` (V5) | validation | `catalog.cattle.io/requests-cpu/memory` vs available capacity | `chart.js:175-226` | warning, install only |
| `managed` (V6) | validation | Installed app has `catalog.cattle.io/managed` or `fleet.cattle.io/bundle-id` | `chart.js` | warning |

C1 by cluster type:
- `rke2`: `rke2{ControllerManager,Scheduler,Proxy,Etcd,IngressNginx}` true; `rkeEtcd` false.
- `k3s`: `k3s{ControllerManager,Scheduler,Proxy,Server}` true; Prometheus memory limit 3000Mi and request 1750Mi.
- `kubeadm`: `kubeAdm{ControllerManager,Scheduler,Proxy,Etcd}` true.
- `aks`/`eks`/`gke`/`other`: `kube{ControllerManager,Scheduler,Etcd,Proxy}` false.
- `gke` also: `coreDns` false, `kubeDns` true.

## Out of scope

These stay where they are, either because they do I/O or because they are UI form behavior rather than mandatory values:

| Behavior | Stays in |
|---|---|
| `imagePullSecrets` injection and managed pull-secret lifecycle | helmop `pull_secrets.go` |
| SUSE Application Collection pull-secret creation | helmop (uses `Chart.Repo.IsAppCollection`) |
| Namespace creation, `field.cattle.io/projectId` annotation, helm-operation pod tolerations | helmop |
| Monitoring create-only defaults (`scrapeInterval`, retention…), Alertmanager secret detection, storage pickers (monitoring, rancher-backup), Istio overlay, Gatekeeper CRD form, PSP question hiding, `questions.yaml` defaults | UI |
| `rancher-project-monitoring` values | prometheus-federator's operator (`internal/helm-project-operator/controllers/project/values.go`) |
| Rancher-managed system charts (systemcharts, fleetcharts, webhookchart, hostedcluster) | Rancher (own merge-patch semantics; may reuse G6 later) |
| Cluster-provisioning add-on charts (e.g. Harvester cloud provider in `rke2.vue:1613`) | UI / provisioning |
