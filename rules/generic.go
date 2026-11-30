package rules

import cc "github.com/susesamu/rancher-chart-context"

// Value paths written by the generic rules.
const (
	PathClusterID             = "global.cattle.clusterId"
	PathClusterName           = "global.cattle.clusterName"
	PathURL                   = "global.cattle.url"
	PathSystemProjectID       = "global.cattle.systemProjectId"
	PathWindowsEnabled        = "global.cattle.windows.enabled"
	PathRegistry              = "global.systemDefaultRegistry"
	PathCattleRegistry        = "global.cattle.systemDefaultRegistry"
	ruleIDClusterID           = "global.cluster-id"
	ruleIDClusterName         = "global.cluster-name"
	ruleIDServerURL           = "global.url"
	ruleIDSystemProjectID     = "global.system-project-id"
	ruleIDWindows             = "global.windows"
	ruleIDRegistry            = "global.registry"
	ruleIDNamespace           = "target.namespace"
	ruleIDReleaseName         = "target.release-name"
	ruleIDAutoInstall         = "deps.auto-install"
	reasonFromClusterFacts    = "from cluster facts"
	reasonFromRancherSettings = "from Rancher settings"
)

// Generic rules apply to every chart. They are all set-if-unset, and none writes an empty
// string for a missing fact (§9.4): charts already default those keys.
//
// Not ported, RKE1 only and EOL (§9.2): global.cattle.rkePathPrefix and
// global.cattle.rkeWindowsPathPrefix (install.vue:1373-1374).
var (
	// ClusterID (G1) sets global.cattle.clusterId. Source: install.vue:1354.
	// Terraform forces it (structure_app_v2.go:134); here the user wins.
	ClusterID cc.Rule = rule{id: ruleIDClusterID, apply: func(p *cc.Plan) error {
		if id := p.Facts().Cluster.ID; id != "" {
			p.SetIfUnset(PathClusterID, id, reasonFromClusterFacts)
		}
		return nil
	}}

	// ClusterName (G2) sets global.cattle.clusterName to spec.displayName, falling back to
	// the cluster ID (§9.8). Source: install.vue:1355 (nameDisplay).
	ClusterName cc.Rule = rule{id: ruleIDClusterName, apply: func(p *cc.Plan) error {
		if name := p.Facts().Cluster.NameOrID(); name != "" {
			p.SetIfUnset(PathClusterName, name, reasonFromClusterFacts)
		}
		return nil
	}}

	// ServerURL (G3) sets global.cattle.url from the server-url setting. Source:
	// install.vue:1372. The UI writes "" when unset; this rule writes nothing (§9.4).
	ServerURL cc.Rule = rule{id: ruleIDServerURL, apply: func(p *cc.Plan) error {
		if u := p.Facts().Rancher.ServerURL; u != "" {
			p.SetIfUnset(PathURL, u, reasonFromRancherSettings)
		}
		return nil
	}}

	// SystemProjectID (G4) sets global.cattle.systemProjectId. Source: install.vue:1347.
	// Fixed (§9.1): the UI takes the first "System" project of any cluster; the fact must be
	// scoped to the target cluster by the adapter. prometheus-federator calls len on it, so
	// it must be a string or absent, never null.
	SystemProjectID cc.Rule = rule{id: ruleIDSystemProjectID, apply: func(p *cc.Plan) error {
		if id := p.Facts().Cluster.SystemProjectID; id != "" {
			p.SetIfUnset(PathSystemProjectID, id, reasonFromClusterFacts)
		}
		return nil
	}}

	// Windows (G5) sets global.cattle.windows.enabled=true when the cluster has Windows
	// workers. Source: install.vue:1376 (workerOSs). The UI's RKE1 fallback on provider
	// "rke.windows" is dropped (§9.2).
	Windows cc.Rule = rule{id: ruleIDWindows, apply: func(p *cc.Plan) error {
		if p.Facts().Cluster.HasWindowsWorkers() {
			p.SetIfUnset(PathWindowsEnabled, true, "cluster has Windows workers")
		}
		return nil
	}}

	// Registry (G6) sets global.systemDefaultRegistry and global.cattle.systemDefaultRegistry.
	// Source: install.vue:146-163, 345-358, 845-850, 1357-1360.
	//
	//   - Only for charts whose values.yaml declares either key (the UI's showCustomRegistry).
	//   - A registry the user set on either path (see Plan.UserSet) wins and is mirrored to the
	//     other one. "No registry" is an explicit "" plus the path in Input.PreservePaths
	//     (§9.1), because "" is also the chart default. The UI reads this with a truthy check,
	//     so "" always fell through to the default.
	//   - Otherwise the cluster's registry, then the global setting (§9.3). Terraform forces
	//     the global setting and ignores the cluster registry.
	//   - Nothing is written when there is no registry (§9.4).
	//
	// Must run before helmop's pull-secret handling, which reads
	// global.cattle.systemDefaultRegistry from the request values.
	Registry cc.Rule = rule{id: ruleIDRegistry, apply: func(p *cc.Plan) error {
		paths := []string{PathRegistry, PathCattleRegistry}
		if !p.ChartDeclares(PathRegistry) && !p.ChartDeclares(PathCattleRegistry) {
			return nil
		}
		for _, src := range paths {
			if !p.UserSet(src) {
				continue
			}
			if v, ok := p.Get(src); ok {
				for _, dst := range paths {
					p.SetIfUnset(dst, v, "mirrors the registry the user set on "+src)
				}
				return nil
			}
		}
		f := p.Facts()
		reg, reason := f.Cluster.PrivateRegistryURL, "cluster private registry"
		if reg == "" {
			reg, reason = f.Rancher.SystemDefaultRegistry, "global system-default-registry setting"
		}
		if reg == "" {
			return nil
		}
		for _, dst := range paths {
			p.SetIfUnset(dst, reg, reason)
		}
		return nil
	}}
)
