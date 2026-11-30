package rules

import (
	"fmt"

	cc "github.com/susesamu/rancher-chart-context"
)

// Chart-specific rules only set keys the chart version declares: keys vary across versions, and
// the UI writes some no supported version has (e.g. monitoring's k3sControllerManager).

// setDeclared sets path if the chart declares it and reports whether it wrote.
func setDeclared(p *cc.Plan, path string, v any) bool {
	return p.ChartDeclares(path) && p.SetIfUnset(path, v, fmt.Sprintf("cluster type %s", p.Facts().Cluster.Type))
}

// monitoringGroup mirrors the UI's monitoring ClusterSelector, which treats every type it
// doesn't list (harvester, RKE1, unknown) as "other".
func monitoringGroup(t cc.ClusterType) string {
	switch t {
	case cc.ClusterTypeRKE2, cc.ClusterTypeK3s, cc.ClusterTypeKubeadm:
		return string(t)
	case cc.ClusterTypeAKS, cc.ClusterTypeEKS, cc.ClusterTypeGKE:
		return "managed"
	default:
		return "other"
	}
}

var (
	// MonitoringClusterType enables the rancher-monitoring exporters for the cluster's
	// distribution. They are Chart.yaml dependency conditions, so only values can turn them on.
	MonitoringClusterType cc.Rule = rule{
		id:    idMonitoringClusterType,
		match: chartNamed("rancher-monitoring"),
		apply: func(p *cc.Plan) error {
			t := p.Facts().Cluster.Type
			wrote := false
			set := func(path string, v any) { wrote = setDeclared(p, path, v) || wrote }
			enable := func(v bool, keys ...string) {
				for _, k := range keys {
					set(k+".enabled", v)
				}
			}
			switch monitoringGroup(t) {
			case "rke2":
				enable(true, "rke2ControllerManager", "rke2Scheduler", "rke2Proxy", "rke2Etcd", "rke2IngressNginx")
			case "k3s":
				enable(true, "k3sControllerManager", "k3sScheduler", "k3sProxy", "k3sServer")
				set("prometheus.prometheusSpec.resources.limits.memory", "3000Mi")
				set("prometheus.prometheusSpec.resources.requests.memory", "1750Mi")
			case "kubeadm":
				enable(true, "kubeAdmControllerManager", "kubeAdmScheduler", "kubeAdmProxy", "kubeAdmEtcd")
			default:
				enable(false, "kubeControllerManager", "kubeScheduler", "kubeEtcd", "kubeProxy")
			}
			if t == cc.ClusterTypeGKE {
				set("coreDns.enabled", false)
				set("kubeDns.enabled", true)
			}
			set("rkeEtcd.enabled", false)
			if wrote {
				p.Info("", fmt.Sprintf("configured exporters for cluster type %s", t))
			}
			return nil
		},
	}

	// DashboardsClusterType picks the etcd dashboards source: etcd unless the cluster is k3s.
	DashboardsClusterType cc.Rule = rule{
		id:    idDashboardsClusterType,
		match: chartNamed("rancher-monitoring-dashboards"),
		apply: func(p *cc.Plan) error {
			k3s := p.Facts().Cluster.Type == cc.ClusterTypeK3s
			wrote := setDeclared(p, "etcd.enabled", !k3s)
			if setDeclared(p, "k3sServer.enabled", k3s) || wrote {
				p.Info("", fmt.Sprintf("configured dashboards for cluster type %s", p.Facts().Cluster.Type))
			}
			return nil
		},
	}

	// LoggingProviderSources enables the rancher-logging source for the cluster's distribution.
	LoggingProviderSources cc.Rule = rule{
		id:    idLoggingSources,
		match: chartNamed("rancher-logging"),
		apply: func(p *cc.Plan) error {
			switch t := p.Facts().Cluster.Type; t {
			case cc.ClusterTypeRKE2, cc.ClusterTypeK3s, cc.ClusterTypeAKS, cc.ClusterTypeEKS, cc.ClusterTypeGKE:
				path := "additionalLoggingSources." + string(t) + ".enabled"
				if setDeclared(p, path, true) {
					p.Info(path, fmt.Sprintf("enabled the %s log source", t))
				}
			}
			return nil
		},
	}

	// LonghornWindows (opt-in): Longhorn reads windowsCluster.*, not the windows.enabled the UI sets.
	LonghornWindows cc.Rule = rule{
		id:    idLonghornWindows,
		match: chartNamed("longhorn"),
		apply: func(p *cc.Plan) error {
			if p.Facts().Cluster.HasWindowsWorkers() {
				setDeclared(p, "global.cattle.windowsCluster.enabled", true)
			}
			return nil
		},
	}

	// MonitoringWindows (opt-in): rancher-monitoring reads windowsMonitoring.enabled, not
	// windows.enabled.
	MonitoringWindows cc.Rule = rule{
		id:    idMonitoringWindows,
		match: chartNamed("rancher-monitoring"),
		apply: func(p *cc.Plan) error {
			if p.Facts().Cluster.HasWindowsWorkers() {
				setDeclared(p, "windowsMonitoring.enabled", true)
			}
			return nil
		},
	}
)
