package chartcontext

import "strings"

// Chart.yaml annotations used by the rules.
const (
	AnnotationAutoInstall    = "catalog.cattle.io/auto-install"
	AnnotationAutoInstallGVR = "catalog.cattle.io/auto-install-gvr"
	AnnotationRequiresGVR    = "catalog.cattle.io/requires-gvr"
	AnnotationProvidesGVR    = "catalog.cattle.io/provides-gvr"
	AnnotationNamespace      = "catalog.cattle.io/namespace"
	AnnotationReleaseName    = "catalog.cattle.io/release-name"
	AnnotationPermitsOS      = "catalog.cattle.io/permits-os"
	AnnotationKubeVersion    = "catalog.cattle.io/kube-version"
	AnnotationRancherVersion = "catalog.cattle.io/rancher-version"
	AnnotationScope          = "catalog.cattle.io/scope"
	AnnotationRequestsCPU    = "catalog.cattle.io/requests-cpu"
	AnnotationRequestsMemory = "catalog.cattle.io/requests-memory"
	AnnotationManaged        = "catalog.cattle.io/managed" // on a deployed chart
	AnnotationFleetBundleID  = "fleet.cattle.io/bundle-id" // on a deployed chart
	AnnotationRecord         = "chartcontext.cattle.io/record"
)

// Chart is the chart being installed or upgraded.
type Chart struct {
	Name        string
	Version     string
	KubeVersion string // Chart.yaml kubeVersion
	Repo        RepoRef
	Annotations map[string]string
	Values      map[string]any // the chart's values.yaml
}

// RepoRef identifies a chart repository.
type RepoRef struct {
	Name          string `json:"name,omitempty"`
	Type          string `json:"type,omitempty"` // "cluster" or "namespace"
	IsRancherRepo bool   `json:"isRancherRepo,omitempty"`
}

// Annotation returns the trimmed annotation value.
func (c Chart) Annotation(key string) string {
	return strings.TrimSpace(c.Annotations[key])
}
