package chartcontext

import "strings"

// Facts is what the rules know about Rancher and the target cluster. Callers fill it;
// docs/facts.md lists where each field comes from. The JSON form is stable.
type Facts struct {
	Rancher RancherFacts `json:"rancher"`
	Cluster ClusterFacts `json:"cluster"`
}

// RancherFacts are management-plane settings.
type RancherFacts struct {
	ServerURL             string `json:"serverURL,omitempty"`             // server-url
	Version               string `json:"version,omitempty"`               // server-version
	SystemDefaultRegistry string `json:"systemDefaultRegistry,omitempty"` // system-default-registry
}

// ClusterFacts describe the target cluster. Zero values mean unknown.
type ClusterFacts struct {
	ID                 string      `json:"id,omitempty"` // "local", "c-xxxxx" or "c-m-xxxxx"
	DisplayName        string      `json:"displayName,omitempty"`
	IsLocal            bool        `json:"isLocal,omitempty"`
	Type               ClusterType `json:"type,omitempty"`              // see NormalizeClusterType
	KubernetesVersion  string      `json:"kubernetesVersion,omitempty"` // e.g. "v1.34.2+rke2r1"
	WindowsWorkers     int         `json:"windowsWorkers,omitempty"`
	LinuxWorkers       int         `json:"linuxWorkers,omitempty"`
	PrivateRegistryURL string      `json:"privateRegistryURL,omitempty"` // cluster-level registry, if any
	SystemProjectID    string      `json:"systemProjectID,omitempty"`    // "p-xxxxx", scoped to this cluster
	// Available capacity (allocatable minus requested); nil if unknown.
	AvailableCPUCores    *float64 `json:"availableCPUCores,omitempty"`
	AvailableMemoryBytes *float64 `json:"availableMemoryBytes,omitempty"`
	// InstalledGVRs are served API resources as "<schema id>/<version>"; nil if unknown.
	InstalledGVRs []string `json:"installedGVRs"` // no omitempty: [] (none) differs from null (unknown)
}

func (c ClusterFacts) HasWindowsWorkers() bool { return c.WindowsWorkers > 0 }

// NameOrID returns the display name, or the ID if it is empty.
func (c ClusterFacts) NameOrID() string {
	if c.DisplayName != "" {
		return c.DisplayName
	}
	return c.ID
}

// ClusterType is a normalized distribution or hosting provider.
type ClusterType string

const (
	ClusterTypeRKE2      ClusterType = "rke2"
	ClusterTypeK3s       ClusterType = "k3s"
	ClusterTypeAKS       ClusterType = "aks"
	ClusterTypeEKS       ClusterType = "eks"
	ClusterTypeGKE       ClusterType = "gke"
	ClusterTypeKubeadm   ClusterType = "kubeadm"
	ClusterTypeHarvester ClusterType = "harvester"
	ClusterTypeRKE1      ClusterType = "rke1" // recognized only; RKE1 is EOL
	ClusterTypeOther     ClusterType = "other"
)

// NormalizeClusterType maps status.provider (or status.driver when the provider is empty) to a
// ClusterType.
func NormalizeClusterType(provider, driver string) ClusterType {
	p := strings.ToLower(strings.TrimSpace(provider))
	if p == "" {
		p = strings.ToLower(strings.TrimSpace(driver))
	}
	switch {
	case strings.HasPrefix(p, "rke2"):
		return ClusterTypeRKE2
	case p == "rke" || strings.HasPrefix(p, "rke."):
		return ClusterTypeRKE1
	}
	switch base, _, _ := strings.Cut(p, "."); base {
	case "k3s":
		return ClusterTypeK3s
	case "aks":
		return ClusterTypeAKS
	case "eks":
		return ClusterTypeEKS
	case "gke":
		return ClusterTypeGKE
	case "kubeadm":
		return ClusterTypeKubeadm
	case "harvester":
		return ClusterTypeHarvester
	default:
		return ClusterTypeOther
	}
}
