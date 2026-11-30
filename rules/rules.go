// Package rules holds the built-in rules. docs/rules.md documents each one and where its
// behavior comes from.
package rules

import cc "github.com/susesamu/rancher-chart-context"

// Rule IDs. Records refer to them, so never rename a released ID.
const (
	idClusterID             = "global.cluster-id"
	idClusterName           = "global.cluster-name"
	idServerURL             = "global.url"
	idSystemProjectID       = "global.system-project-id"
	idWindows               = "global.windows"
	idRegistry              = "global.registry"
	idMonitoringClusterType = "monitoring.cluster-type"
	idDashboardsClusterType = "monitoring-dashboards.cluster-type"
	idLoggingSources        = "logging.provider-sources"
	idLonghornWindows       = "longhorn.windows"
	idMonitoringWindows     = "monitoring.windows"
	idNamespace             = "target.namespace"
	idReleaseName           = "target.release-name"
	idAutoInstallGVR        = "deps.auto-install-gvr"
	idAutoInstall           = "deps.auto-install"
	idRequiresGVR           = "deps.requires-gvr"
	idPermitsOS             = "os.permits"
	idRancherVersion        = "version.rancher"
	idKubeVersion           = "version.kube"
	idScope                 = "scope"
	idResources             = "resources"
	idManaged               = "managed"
)

// Options tunes the default rule set.
type Options struct {
	// EnableNewWindowsRules adds longhorn.windows and monitoring.windows, which the UI never had.
	EnableNewWindowsRules bool
	// BlockOnVersionMismatch makes version.rancher and version.kube blocking instead of warnings.
	BlockOnVersionMismatch bool
}

// Default returns the built-in rules in order: values, chart-specific values, placement,
// dependencies (which copy the resolved global), then validations.
func Default(opts Options) []cc.Rule {
	out := []cc.Rule{
		ClusterID, ClusterName, ServerURL, SystemProjectID, Windows, Registry,
		MonitoringClusterType, DashboardsClusterType, LoggingProviderSources,
	}
	if opts.EnableNewWindowsRules {
		out = append(out, LonghornWindows, MonitoringWindows)
	}
	return append(out,
		Namespace, ReleaseName,
		AutoInstallGVR, AutoInstall, // GVR providers install before CRD charts, as in the UI
		RequiresGVR, PermitsOS,
		RancherVersion(opts.BlockOnVersionMismatch), KubeVersion(opts.BlockOnVersionMismatch),
		Scope, Resources, Managed,
	)
}

// rule lets rules be declared as values. A nil match matches every chart.
type rule struct {
	id    string
	match func(cc.Chart) bool
	apply func(*cc.Plan) error
}

func (r rule) ID() string { return r.id }

func (r rule) Matches(c cc.Chart) bool { return r.match == nil || r.match(c) }

func (r rule) Apply(p *cc.Plan) error { return r.apply(p) }

func hasAnnotation(key string) func(cc.Chart) bool {
	return func(c cc.Chart) bool { return c.Annotation(key) != "" }
}

func chartNamed(name string) func(cc.Chart) bool {
	return func(c cc.Chart) bool { return c.Name == name }
}
