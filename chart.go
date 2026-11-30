package chartcontext

import "strings"

// Chart annotations (Chart.yaml metadata.annotations) read by the rules.
const (
	AnnotationAutoInstall    = "catalog.cattle.io/auto-install"
	AnnotationAutoInstallGVR = "catalog.cattle.io/auto-install-gvr"
	AnnotationRequiresGVR    = "catalog.cattle.io/requires-gvr"
	AnnotationProvidesGVR    = "catalog.cattle.io/provides-gvr"
	AnnotationNamespace      = "catalog.cattle.io/namespace"
	AnnotationReleaseName    = "catalog.cattle.io/release-name"
	AnnotationCertified      = "catalog.cattle.io/certified"
	AnnotationPermitsOS      = "catalog.cattle.io/permits-os"
	AnnotationKubeVersion    = "catalog.cattle.io/kube-version"
	AnnotationRancherVersion = "catalog.cattle.io/rancher-version"
	AnnotationScope          = "catalog.cattle.io/scope"
	AnnotationRequestsCPU    = "catalog.cattle.io/requests-cpu"
	AnnotationRequestsMemory = "catalog.cattle.io/requests-memory"

	// AnnotationRecord carries the injection Record of a release (see record.go).
	AnnotationRecord = "chartcontext.cattle.io/record"
)

// Chart is the chart being installed or upgraded.
type Chart struct {
	Name    string
	Version string
	Repo    RepoRef
	// Annotations are the Chart.yaml metadata annotations.
	Annotations map[string]string
	// Values is the chart's own values.yaml. Rules use it to detect which keys a chart declares.
	Values map[string]any
}

// RepoRef identifies the repository a chart comes from.
type RepoRef struct {
	Name string
	// Type is "cluster" (ClusterRepo) or "namespace".
	Type string
	// IsRancherRepo is true for Rancher's own chart repositories (e.g. rancher-charts).
	IsRancherRepo bool
	// IsAppCollection is true for the SUSE Application Collection.
	IsAppCollection bool
}

// Annotation returns a trimmed annotation value ("" if absent).
func (c Chart) Annotation(key string) string {
	return strings.TrimSpace(c.Annotations[key])
}
