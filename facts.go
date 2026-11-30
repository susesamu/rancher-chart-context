package chartcontext

import "strings"

// Facts is what the rules know about Rancher and the target cluster. Callers fill it;
// docs/facts.md lists where each field comes from.
type Facts struct {
	Rancher RancherFacts
	Cluster ClusterFacts
}

// RancherFacts are management-plane settings.
type RancherFacts struct {
	ServerURL             string // server-url
	Version               string // server-version
	SystemDefaultRegistry string // system-default-registry
}

// ClusterFacts describe the target cluster. Zero values mean unknown.
type ClusterFacts struct {
	ID                 string // "local", "c-xxxxx" or "c-m-xxxxx"
	DisplayName        string
	IsLocal            bool
	Type               ClusterType // see NormalizeClusterType
	KubernetesVersion  string      // e.g. "v1.34.2+rke2r1"
	WindowsWorkers     int
	LinuxWorkers       int
	PrivateRegistryURL string // cluster-level registry, if any
	SystemProjectID    string // "p-xxxxx", scoped to this cluster
	// Available capacity (allocatable minus requested); nil if unknown.
	AvailableCPUCores    *float64
	AvailableMemoryBytes *float64
	// InstalledGVRs are served API resources as "<schema id>/<version>"; nil if unknown.
	InstalledGVRs []string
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
