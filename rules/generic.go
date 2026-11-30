package rules

import cc "github.com/susesamu/rancher-chart-context"

// Paths written by the generic rules.
const (
	PathClusterID       = "global.cattle.clusterId"
	PathClusterName     = "global.cattle.clusterName"
	PathURL             = "global.cattle.url"
	PathSystemProjectID = "global.cattle.systemProjectId"
	PathWindowsEnabled  = "global.cattle.windows.enabled"
	PathRegistry        = "global.systemDefaultRegistry"
	PathCattleRegistry  = "global.cattle.systemDefaultRegistry"
)

// fromFact sets path to a fact, skipping empty facts (charts already default those keys).
func fromFact(id, path string, fact func(cc.Facts) string) cc.Rule {
	return rule{id: id, apply: func(p *cc.Plan) error {
		if v := fact(p.Facts()); v != "" {
			p.SetIfUnset(path, v, "from facts")
		}
		return nil
	}}
}

// Generic rules apply to every chart.
var (
	ClusterID   = fromFact(idClusterID, PathClusterID, func(f cc.Facts) string { return f.Cluster.ID })
	ClusterName = fromFact(idClusterName, PathClusterName, func(f cc.Facts) string { return f.Cluster.NameOrID() })
	ServerURL   = fromFact(idServerURL, PathURL, func(f cc.Facts) string { return f.Rancher.ServerURL })
	// SystemProjectID is never null: prometheus-federator calls len on it.
	SystemProjectID = fromFact(idSystemProjectID, PathSystemProjectID, func(f cc.Facts) string { return f.Cluster.SystemProjectID })

	Windows cc.Rule = rule{id: idWindows, apply: func(p *cc.Plan) error {
		if p.Facts().Cluster.HasWindowsWorkers() {
			p.SetIfUnset(PathWindowsEnabled, true, "cluster has Windows workers")
		}
		return nil
	}}

	// Registry sets both registry paths, only for charts that declare one. A registry the user set
	// on either path is mirrored to the other; otherwise the cluster registry, then the global one.
	// It must run before helmop's pull-secret handling, which reads the cattle path.
	Registry cc.Rule = rule{id: idRegistry, apply: func(p *cc.Plan) error {
		paths := []string{PathRegistry, PathCattleRegistry}
		if !p.ChartDeclares(PathRegistry) && !p.ChartDeclares(PathCattleRegistry) {
			return nil
		}
		var reg any
		reason := ""
		for _, src := range paths {
			if p.UserSet(src) {
				reg, _ = p.Get(src)
				reason = "mirrors " + src
				break
			}
		}
		if reason == "" {
			f := p.Facts()
			reg, reason = f.Cluster.PrivateRegistryURL, "cluster registry"
			if reg == "" {
				reg, reason = f.Rancher.SystemDefaultRegistry, "global registry"
			}
			if reg == "" {
				return nil
			}
		}
		for _, dst := range paths {
			p.SetIfUnset(dst, reg, reason)
		}
		return nil
	}}
)
