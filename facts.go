package chartcontext

import "strings"

// Facts is everything the rules know about the Rancher installation and the target cluster.
// The library never gathers facts itself: consumers (Rancher's catalog API, the CLI, the
// facts ConfigMap publisher) fill this struct through their own adapters.
type Facts struct {
	Rancher RancherFacts
	Cluster ClusterFacts
}

// RancherFacts are management-plane settings.
type RancherFacts struct {
	// ServerURL is the "server-url" setting.
	ServerURL string
	// Version is the "server-version" setting.
	Version string
	// SystemDefaultRegistry is the global "system-default-registry" setting.
	SystemDefaultRegistry string
	// GlobalPullSecrets is the "system-default-registry-pull-secrets" setting, split on commas
	// (secret names in cattle-system). Informational: pull secret handling stays in helmop.
	GlobalPullSecrets []string
}

// ClusterFacts describe the cluster a chart is installed into.
type ClusterFacts struct {
	// ID is the management cluster name: "local", "c-xxxxx" or "c-m-xxxxx".
	ID string
	// DisplayName is the cluster's spec.displayName.
	DisplayName string
	// IsLocal is true for the cluster Rancher runs in (spec.internal).
	IsLocal bool
	// Type is the normalized distribution/provider. Use NormalizeClusterType to derive it.
	Type ClusterType
	// RawProvider and RawDriver are status.provider and status.driver, kept for diagnostics.
	RawProvider string
	RawDriver   string
	// KubernetesVersion is the cluster's git version, e.g. "v1.34.2+rke2r1".
	KubernetesVersion string
	// WindowsWorkers and LinuxWorkers are status.windowsWorkerCount / status.linuxWorkerCount.
	WindowsWorkers int
	LinuxWorkers   int
	// PrivateRegistryURL is the cluster-level system default registry, already resolved by the
	// adapter (imported/hosted: spec.importedConfig.privateRegistryURL; provisioning v2:
	// the system-default-registry key of the rkeConfig machine config). Empty if none.
	PrivateRegistryURL string
	// SystemProjectID is the ID of this cluster's System project, without the cluster prefix
	// ("p-xxxxx"). Adapters must scope the lookup to this cluster.
	SystemProjectID string
}

// HasWindowsWorkers reports whether the cluster has at least one Windows worker node.
func (c ClusterFacts) HasWindowsWorkers() bool { return c.WindowsWorkers > 0 }

// NameOrID returns the display name, falling back to the cluster ID (IMPLEMENTATION_PLAN.md §9.8).
func (c ClusterFacts) NameOrID() string {
	if c.DisplayName != "" {
		return c.DisplayName
	}
	return c.ID
}

// ClusterType is a normalized Kubernetes distribution / hosting provider.
type ClusterType string

const (
	ClusterTypeRKE2      ClusterType = "rke2"
	ClusterTypeK3s       ClusterType = "k3s"
	ClusterTypeAKS       ClusterType = "aks"
	ClusterTypeEKS       ClusterType = "eks"
	ClusterTypeGKE       ClusterType = "gke"
	ClusterTypeKubeadm   ClusterType = "kubeadm"
	ClusterTypeHarvester ClusterType = "harvester"
	// ClusterTypeRKE1 is recognized so it is not misreported, but no rule targets it (RKE1 is EOL).
	ClusterTypeRKE1  ClusterType = "rke1"
	ClusterTypeOther ClusterType = "other"
)

// NormalizeClusterType derives a ClusterType from status.provider (set by
// kubernetes-provider-detector), falling back to status.driver when the provider is empty.
//
// It replaces three slightly different UI checks: monitoring/index.vue (prefix "rke2"),
// monitoring/ClusterSelector.vue (exact match) and logging/index.vue (split on ".").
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
