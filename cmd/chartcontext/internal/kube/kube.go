// Package kube finds the Rancher server, cluster ID and credentials from a kubeconfig.
package kube

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Options select the kubeconfig and context. RancherURL and ClusterID override what the
// kubeconfig says.
type Options struct {
	Kubeconfig string
	Context    string
	RancherURL string
	ClusterID  string
}

// Target is the Rancher server and cluster to query, with an authenticated HTTP client.
type Target struct {
	RancherURL *url.URL
	ClusterID  string
	Context    string // the kubeconfig context whose credentials are used
	HTTP       *http.Client
}

// Rancher-generated contexts point at https://<rancher>/k8s/clusters/<cluster id>.
var rancherServerRe = regexp.MustCompile(`^(https?://[^/]+(?:/.*?)?)/k8s/clusters/([^/]+)/?$`)

// ParseServer splits a Rancher proxy server URL into the Rancher URL and the cluster ID.
func ParseServer(server string) (*url.URL, string, bool) {
	m := rancherServerRe.FindStringSubmatch(server)
	if m == nil {
		return nil, "", false
	}
	u, err := url.Parse(m[1])
	if err != nil {
		return nil, "", false
	}
	return u, m[2], true
}

// Resolve loads the kubeconfig and works out the Rancher URL, cluster ID and credentials.
//
// For an authorized cluster endpoint context (which points at a node, not Rancher), it uses the
// Rancher context from the same kubeconfig: the one whose name prefixes the current context name
// (Rancher names ACE contexts "<cluster>-<node>"), or the only Rancher context if there is one.
func Resolve(o Options) (*Target, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = o.Kubeconfig
	raw, err := rules.Load()
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig: %w", err)
	}
	name := o.Context
	if name == "" {
		name = raw.CurrentContext
	}
	ctx, ok := raw.Contexts[name]
	if !ok {
		return nil, fmt.Errorf("kubeconfig context %q not found", name)
	}

	server := ""
	if c, ok := raw.Clusters[ctx.Cluster]; ok {
		server = c.Server
	}
	base, id, ok := ParseServer(server)
	if !ok {
		if alt, altBase, altID := rancherContextFor(raw, name); alt != "" {
			name, base, id = alt, altBase, altID
		}
	}
	if o.RancherURL != "" {
		if base, err = url.Parse(strings.TrimSuffix(o.RancherURL, "/")); err != nil {
			return nil, fmt.Errorf("invalid --rancher-url: %w", err)
		}
	}
	if o.ClusterID != "" {
		id = o.ClusterID
	}
	if base == nil || id == "" {
		return nil, fmt.Errorf("context %q (server %s) is not a Rancher kubeconfig; pass --rancher-url and --cluster", name, server)
	}

	cfg, err := clientcmd.NewNonInteractiveClientConfig(*raw, name, &clientcmd.ConfigOverrides{}, rules).ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("kubeconfig context %q: %w", name, err)
	}
	// The client carries the context's TLS settings and credentials (token, exec plugin or
	// client certificate) and works for any path on the same server.
	hc, err := rest.HTTPClientFor(cfg)
	if err != nil {
		return nil, fmt.Errorf("build HTTP client: %w", err)
	}
	return &Target{RancherURL: base, ClusterID: id, Context: name, HTTP: hc}, nil
}

func rancherContextFor(raw *clientcmdapi.Config, current string) (string, *url.URL, string) {
	type cand struct {
		name string
		base *url.URL
		id   string
	}
	var all []cand
	for name, ctx := range raw.Contexts {
		c, ok := raw.Clusters[ctx.Cluster]
		if !ok {
			continue
		}
		if base, id, ok := ParseServer(c.Server); ok {
			all = append(all, cand{name, base, id})
		}
	}
	sort.Slice(all, func(i, j int) bool { return len(all[i].name) > len(all[j].name) })
	for _, c := range all {
		if strings.HasPrefix(current, c.name+"-") {
			return c.name, c.base, c.id
		}
	}
	if len(all) == 1 {
		return all[0].name, all[0].base, all[0].id
	}
	return "", nil, ""
}
