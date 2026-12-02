package rancher

import (
	"context"
	"fmt"

	cc "github.com/susesamu/rancher-chart-context"
	"k8s.io/apimachinery/pkg/api/resource"
)

// Facts gathers chartcontext facts for a cluster. Only a missing management cluster is fatal;
// any other fact the caller can't read is skipped and reported in warnings.
func (c *Client) Facts(ctx context.Context, clusterID string) (cc.Facts, []string, error) {
	var f cc.Facts
	var warnings []string
	skip := func(what string, err error) error {
		if IsForbidden(err) || IsNotFound(err) {
			warnings = append(warnings, fmt.Sprintf("skipping %s: %v", what, err))
			return nil
		}
		return err
	}

	for name, dst := range map[string]*string{
		"server-url":              &f.Rancher.ServerURL,
		"server-version":          &f.Rancher.Version,
		"system-default-registry": &f.Rancher.SystemDefaultRegistry,
	} {
		v, err := c.setting(ctx, name)
		if err := skip("setting "+name, err); err != nil {
			return cc.Facts{}, nil, err
		}
		*dst = v
	}

	var mc mgmtCluster
	if err := c.get(ctx, "v1/management.cattle.io.clusters/"+clusterID, nil, &mc); err != nil {
		return cc.Facts{}, nil, fmt.Errorf("read cluster %s: %w", clusterID, err)
	}
	f.Cluster = mc.facts()

	// The cluster-level registry: imported/hosted clusters keep it on the management cluster,
	// provisioning v2 clusters in the rkeConfig of the provisioning cluster.
	if f.Cluster.PrivateRegistryURL == "" && mc.Spec.FleetWorkspaceName != "" && mc.Spec.DisplayName != "" {
		var pc provCluster
		err := c.get(ctx, "v1/provisioning.cattle.io.clusters/"+mc.Spec.FleetWorkspaceName+"/"+mc.Spec.DisplayName, nil, &pc)
		switch {
		case err == nil && pc.Status.ClusterName == clusterID:
			f.Cluster.PrivateRegistryURL = pc.registry()
		case err != nil && !IsNotFound(err): // not found: not a provisioning v2 cluster
			if err := skip("cluster registry", err); err != nil {
				return cc.Facts{}, nil, err
			}
		}
	}

	// Steve ignores labelSelector, so list the cluster's projects and filter by label here. It also
	// filters lists by RBAC: a cluster member gets 200 with no System project rather than 403.
	var projects struct {
		Data []struct {
			Metadata struct {
				Name   string            `json:"name"`
				Labels map[string]string `json:"labels"`
			} `json:"metadata"`
		} `json:"data"`
	}
	err := c.get(ctx, "v1/management.cattle.io.projects/"+clusterID, nil, &projects)
	if err := skip("System project ID (needs cluster owner)", err); err != nil {
		return cc.Facts{}, nil, err
	}
	var system []string
	for _, p := range projects.Data {
		if p.Metadata.Labels["authz.management.cattle.io/system-project"] == "true" {
			system = append(system, p.Metadata.Name)
		}
	}
	switch {
	case len(system) == 1:
		f.Cluster.SystemProjectID = system[0]
	case err == nil:
		if len(system) == 0 {
			warnings = append(warnings, "skipping System project ID: not visible to this user (needs cluster owner)")
		} else {
			warnings = append(warnings, fmt.Sprintf("skipping System project ID: %d projects labeled as System", len(system)))
		}
	}
	return f, warnings, nil
}

// setting returns a setting's value, or its default when unset.
func (c *Client) setting(ctx context.Context, name string) (string, error) {
	var s struct {
		Value   string `json:"value"`
		Default string `json:"default"`
	}
	if err := c.get(ctx, "v1/management.cattle.io.settings/"+name, nil, &s); err != nil {
		return "", err
	}
	if s.Value != "" {
		return s.Value, nil
	}
	return s.Default, nil
}

type mgmtCluster struct {
	Metadata struct {
		Name string `json:"name"`
	} `json:"metadata"`
	Spec struct {
		DisplayName        string `json:"displayName"`
		Internal           bool   `json:"internal"`
		FleetWorkspaceName string `json:"fleetWorkspaceName"`
		ImportedConfig     *struct {
			PrivateRegistryURL string `json:"privateRegistryURL"`
		} `json:"importedConfig"`
	} `json:"spec"`
	Status struct {
		Provider string `json:"provider"`
		Driver   string `json:"driver"`
		Version  *struct {
			GitVersion string `json:"gitVersion"`
		} `json:"version"`
		WindowsWorkerCount int               `json:"windowsWorkerCount"`
		LinuxWorkerCount   int               `json:"linuxWorkerCount"`
		Allocatable        map[string]string `json:"allocatable"`
		Requested          map[string]string `json:"requested"`
	} `json:"status"`
}

func (m mgmtCluster) facts() cc.ClusterFacts {
	f := cc.ClusterFacts{
		ID:             m.Metadata.Name,
		DisplayName:    m.Spec.DisplayName,
		IsLocal:        m.Spec.Internal,
		Type:           cc.NormalizeClusterType(m.Status.Provider, m.Status.Driver),
		WindowsWorkers: m.Status.WindowsWorkerCount,
		LinuxWorkers:   m.Status.LinuxWorkerCount,
	}
	if m.Status.Version != nil {
		f.KubernetesVersion = m.Status.Version.GitVersion
	}
	if m.Spec.ImportedConfig != nil {
		f.PrivateRegistryURL = m.Spec.ImportedConfig.PrivateRegistryURL
	}
	f.AvailableCPUCores = available(m.Status.Allocatable["cpu"], m.Status.Requested["cpu"])
	f.AvailableMemoryBytes = available(m.Status.Allocatable["memory"], m.Status.Requested["memory"])
	return f
}

// available is allocatable minus requested, floored at 0; nil when allocatable is unknown or 0,
// as in the UI.
func available(allocatable, requested string) *float64 {
	a, err := resource.ParseQuantity(allocatable)
	if err != nil || a.Sign() <= 0 {
		return nil
	}
	r, err := resource.ParseQuantity(requested)
	if err != nil {
		r = resource.Quantity{}
	}
	v := max(a.AsApproximateFloat64()-r.AsApproximateFloat64(), 0)
	return &v
}

type provCluster struct {
	Spec struct {
		RKEConfig *struct {
			MachineGlobalConfig   map[string]any `json:"machineGlobalConfig"`
			MachineSelectorConfig []struct {
				MachineLabelSelector any            `json:"machineLabelSelector"`
				Config               map[string]any `json:"config"`
			} `json:"machineSelectorConfig"`
		} `json:"rkeConfig"`
	} `json:"spec"`
	Status struct {
		ClusterName string `json:"clusterName"`
	} `json:"status"`
}

// registry mirrors Rancher's own resolution (pkg/provisioningv2/image/resolve.go): the
// machineGlobalConfig key, else the machineSelectorConfig entry without a label selector.
func (p provCluster) registry() string {
	rc := p.Spec.RKEConfig
	if rc == nil {
		return ""
	}
	if s, ok := rc.MachineGlobalConfig["system-default-registry"].(string); ok && s != "" {
		return s
	}
	for _, m := range rc.MachineSelectorConfig {
		if m.MachineLabelSelector == nil {
			if s, ok := m.Config["system-default-registry"].(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}
