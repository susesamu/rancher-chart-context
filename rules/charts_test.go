package rules_test

import (
	"testing"

	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/rules"
)

func withType(t cc.ClusterType) cc.Facts {
	f := downstreamRKE2()
	f.Cluster.Type = t
	return f
}

// C1 on every supported rancher-monitoring line.
func TestMonitoringClusterType(t *testing.T) {
	for _, name := range []string{"rancher-monitoring", "rancher-monitoring@108", "rancher-monitoring@107"} {
		chart := loadChart(t, name)
		t.Run(name, func(t *testing.T) {
			t.Run("rke2", func(t *testing.T) {
				res := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeRKE2), Chart: chart})
				for _, k := range []string{"rke2ControllerManager", "rke2Scheduler", "rke2Proxy", "rke2Etcd", "rke2IngressNginx"} {
					wantValue(t, res.Values, k+".enabled", true)
				}
				wantAbsent(t, res.Values, "rkeEtcd") // false is already the chart default
				if !hasDiag(res, cc.SeverityInfo, "monitoring.cluster-type") {
					t.Error("expected an info diagnostic")
				}
			})
			t.Run("k3s", func(t *testing.T) {
				res := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeK3s), Chart: chart})
				wantValue(t, res.Values, "k3sServer.enabled", true)
				// Keys the UI writes but no supported chart version declares:
				wantAbsent(t, res.Values, "k3sControllerManager")
				wantAbsent(t, res.Values, "k3sScheduler")
				wantAbsent(t, res.Values, "k3sProxy")
				wantValue(t, res.Values, "prometheus.prometheusSpec.resources.requests.memory", "1750Mi")
				wantAbsent(t, res.Values, "prometheus.prometheusSpec.resources.limits") // 3000Mi is the default
				wantAbsent(t, res.Values, "rke2Etcd")
			})
			t.Run("kubeadm", func(t *testing.T) {
				res := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeKubeadm), Chart: chart})
				for _, k := range []string{"kubeAdmControllerManager", "kubeAdmScheduler", "kubeAdmProxy", "kubeAdmEtcd"} {
					wantValue(t, res.Values, k+".enabled", true)
				}
			})
			t.Run("gke", func(t *testing.T) {
				res := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeGKE), Chart: chart})
				wantValue(t, res.Values, "coreDns.enabled", false)
				wantValue(t, res.Values, "kubeDns.enabled", true)
				wantAbsent(t, res.Values, "kubeEtcd") // false is the default
			})
			t.Run("other types write nothing beyond defaults", func(t *testing.T) {
				for _, ty := range []cc.ClusterType{cc.ClusterTypeAKS, cc.ClusterTypeEKS, cc.ClusterTypeHarvester, cc.ClusterTypeRKE1, cc.ClusterTypeOther} {
					res := resolve(t, cc.Input{Facts: withType(ty), Chart: chart})
					for _, inj := range res.Injections {
						if inj.RuleID == "monitoring.cluster-type" {
							t.Errorf("%s: unexpected injection %+v", ty, inj)
						}
					}
				}
			})
			t.Run("user choice wins", func(t *testing.T) {
				user := map[string]any{"rke2Etcd": map[string]any{"enabled": false}}
				in := cc.Input{Facts: withType(cc.ClusterTypeRKE2), Chart: chart, UserValues: user, PreservePaths: []string{"rke2Etcd.enabled"}}
				wantValue(t, resolve(t, in).Values, "rke2Etcd.enabled", false)
			})
		})
	}
}

// Changing the cluster type between install and upgrade drops the old type's injected values.
func TestMonitoringClusterTypeChangeOnUpgrade(t *testing.T) {
	chart := loadChart(t, "rancher-monitoring")
	installed := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeRKE2), Chart: chart})
	res := resolve(t, cc.Input{Operation: cc.Upgrade, Facts: withType(cc.ClusterTypeK3s), Chart: chart,
		UserValues: installed.Values, Previous: &installed.Record})
	wantAbsent(t, res.Values, "rke2Etcd")
	wantValue(t, res.Values, "k3sServer.enabled", true)
}

func TestDashboardsClusterType(t *testing.T) {
	chart := loadChart(t, "rancher-monitoring-dashboards")
	res := resolve(t, cc.Input{Facts: withType(cc.ClusterTypeRKE2), Chart: chart})
	wantValue(t, res.Values, "etcd.enabled", true)
	wantValue(t, res.Values, "k3sServer.enabled", false)

	res = resolve(t, cc.Input{Facts: withType(cc.ClusterTypeK3s), Chart: chart})
	wantAbsent(t, res.Values, "etcd") // chart defaults already match k3s
	wantAbsent(t, res.Values, "k3sServer")
}

func TestLoggingProviderSources(t *testing.T) {
	for _, name := range []string{"rancher-logging", "rancher-logging@108", "rancher-logging@107"} {
		chart := loadChart(t, name)
		for _, ty := range []cc.ClusterType{cc.ClusterTypeRKE2, cc.ClusterTypeK3s, cc.ClusterTypeAKS, cc.ClusterTypeEKS, cc.ClusterTypeGKE} {
			res := resolve(t, cc.Input{Facts: withType(ty), Chart: chart})
			wantValue(t, res.Values, "additionalLoggingSources."+string(ty)+".enabled", true)
		}
		for _, ty := range []cc.ClusterType{cc.ClusterTypeHarvester, cc.ClusterTypeKubeadm, cc.ClusterTypeRKE1, cc.ClusterTypeOther} {
			res := resolve(t, cc.Input{Facts: withType(ty), Chart: chart})
			wantAbsent(t, res.Values, "additionalLoggingSources")
		}
	}
}

func TestNewWindowsRulesAreOptIn(t *testing.T) {
	f := downstreamRKE2()
	f.Cluster.WindowsWorkers = 2
	longhorn, mon := loadChart(t, "longhorn"), loadChart(t, "rancher-monitoring")

	wantAbsent(t, resolve(t, cc.Input{Facts: f, Chart: longhorn}).Values, "global.cattle.windowsCluster")
	wantAbsent(t, resolve(t, cc.Input{Facts: f, Chart: mon}).Values, "windowsMonitoring")

	engine := cc.NewEngine(rules.Default(rules.Options{EnableNewWindowsRules: true})...)
	res, err := engine.Resolve(cc.Input{Operation: cc.Install, Facts: f, Chart: longhorn})
	if err != nil {
		t.Fatal(err)
	}
	wantValue(t, res.Values, "global.cattle.windowsCluster.enabled", true)
	res, err = engine.Resolve(cc.Input{Operation: cc.Install, Facts: f, Chart: mon})
	if err != nil {
		t.Fatal(err)
	}
	wantValue(t, res.Values, "windowsMonitoring.enabled", true)

	f.Cluster.WindowsWorkers = 0
	res, _ = engine.Resolve(cc.Input{Operation: cc.Install, Facts: f, Chart: longhorn})
	wantAbsent(t, res.Values, "global.cattle.windowsCluster")
}
