package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/charts"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/helmexec"
	"github.com/susesamu/rancher-chart-context/rules"
	"sigs.k8s.io/yaml"
)

// chartOptions are the flags of commands that resolve a chart.
type chartOptions struct {
	namespace, releaseName, version string
	devel, rancherSource            bool
	valueFiles, preserve, deps      []string
	windowsRules, blockVersions     bool
	// helm pull flags
	username, password, caFile, certFile, keyFile, repo string
	insecure, plainHTTP                                 bool
}

func (c *chartOptions) addFlags(cmd *cobra.Command, getenv func(string) string) {
	f := cmd.Flags()
	f.StringVarP(&c.namespace, "namespace", "n", getenv("HELM_NAMESPACE"), "release namespace")
	f.StringVar(&c.releaseName, "release", "", "release name")
	f.StringVar(&c.version, "version", "", "chart version (default: latest)")
	f.BoolVar(&c.devel, "devel", false, "use development versions too")
	f.BoolVar(&c.rancherSource, "rancher-source", false, "treat the chart repo as a Rancher repo (e.g. a mirror)")
	f.StringArrayVarP(&c.valueFiles, "values", "f", nil, "values file (repeatable; - for stdin)")
	f.StringArrayVar(&c.preserve, "preserve", nil, "value path that counts as user-set even if it equals the chart default (repeatable)")
	f.StringArrayVar(&c.deps, "dependency", nil, "where to fetch an auto-install dependency: NAME=CHARTREF (repeatable)")
	f.BoolVar(&c.windowsRules, "enable-windows-rules", false, "enable the opt-in Windows rules")
	f.BoolVar(&c.blockVersions, "block-on-version-mismatch", false, "fail on Rancher/Kubernetes version mismatches")
	f.StringVar(&c.username, "username", "", "chart repository username")
	f.StringVar(&c.password, "password", "", "chart repository password")
	f.StringVar(&c.caFile, "ca-file", "", "chart repository CA bundle")
	f.StringVar(&c.certFile, "cert-file", "", "chart repository client certificate")
	f.StringVar(&c.keyFile, "key-file", "", "chart repository client key")
	f.StringVar(&c.repo, "repo", "", "chart repository URL")
	f.BoolVar(&c.insecure, "insecure-skip-tls-verify", false, "skip TLS verification for the chart download")
	f.BoolVar(&c.plainHTTP, "plain-http", false, "use plain HTTP for the chart download")
}

func (c *chartOptions) pullArgs() []string {
	var args []string
	for _, kv := range [][2]string{
		{"--username", c.username}, {"--password", c.password}, {"--ca-file", c.caFile},
		{"--cert-file", c.certFile}, {"--key-file", c.keyFile}, {"--repo", c.repo},
	} {
		if kv[1] != "" {
			args = append(args, kv[0]+"="+kv[1])
		}
	}
	for _, f := range []struct {
		flag string
		on   bool
	}{{"--devel", c.devel}, {"--insecure-skip-tls-verify", c.insecure}, {"--plain-http", c.plainHTTP}} {
		if f.on {
			args = append(args, f.flag)
		}
	}
	return args
}

// resolve loads the chart and facts and runs the default rules for an install.
func resolve(ctx context.Context, o *options, c *chartOptions, ref string) (cc.Result, *charts.Index, error) {
	tmp, err := os.MkdirTemp("", "chartcontext-")
	if err != nil {
		return cc.Result{}, nil, err
	}
	defer os.RemoveAll(tmp)

	fetcher := &charts.Fetcher{Helm: helmexec.Helm{Bin: o.helmBin}, PullArgs: c.pullArgs(), TempDir: tmp, RepoURL: c.repo, RancherSource: c.rancherSource}
	chart, err := fetcher.Load(ctx, ref, c.version)
	if err != nil {
		return cc.Result{}, nil, err
	}
	user, err := readValueFiles(c.valueFiles, os.Stdin)
	if err != nil {
		return cc.Result{}, nil, err
	}
	f, err := o.facts(ctx)
	if err != nil {
		return cc.Result{}, nil, err
	}

	overrides := map[string]string{}
	for _, d := range c.deps {
		name, dref, ok := strings.Cut(d, "=")
		if !ok || name == "" || dref == "" {
			return cc.Result{}, nil, fmt.Errorf("invalid --dependency %q, want NAME=CHARTREF", d)
		}
		overrides[name] = dref
	}
	index := &charts.Index{Ctx: ctx, Fetcher: fetcher, MainRef: ref, Overrides: overrides}
	in := cc.Input{
		Operation: cc.Install, Facts: f, Chart: chart, UserValues: user,
		Namespace: c.namespace, ReleaseName: c.releaseName, PreservePaths: c.preserve,
	}
	// Without a way to locate dependencies (e.g. a local chart), return them unresolved.
	if index.Ref("x") != "" || len(overrides) > 0 {
		in.Index = index
	}

	engine := cc.NewEngine(rules.Default(rules.Options{EnableNewWindowsRules: c.windowsRules, BlockOnVersionMismatch: c.blockVersions})...)
	res, err := engine.Resolve(in)
	return res, index, err
}

// readValueFiles merges values files like helm -f: later files win, maps merge recursively.
func readValueFiles(files []string, stdin io.Reader) (map[string]any, error) {
	out := map[string]any{}
	for _, file := range files {
		var b []byte
		var err error
		if file == "-" {
			b, err = io.ReadAll(stdin)
		} else {
			b, err = os.ReadFile(file)
		}
		if err != nil {
			return nil, err
		}
		vals := map[string]any{}
		if err := yaml.Unmarshal(b, &vals); err != nil {
			return nil, fmt.Errorf("values file %s: %w", file, err)
		}
		out = mergeMaps(out, vals)
	}
	return out, nil
}

// mergeMaps is Helm's merge for -f files.
func mergeMaps(a, b map[string]any) map[string]any {
	out := make(map[string]any, len(a))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		if bm, ok := v.(map[string]any); ok {
			if am, ok := out[k].(map[string]any); ok {
				out[k] = mergeMaps(am, bm)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// printDiagnostics writes diagnostics to w and returns an exit error when any is blocking.
func printDiagnostics(w io.Writer, res cc.Result) error {
	for _, d := range res.Diagnostics {
		path := ""
		if d.Path != "" {
			path = " " + d.Path + ":"
		}
		fmt.Fprintf(w, "%s [%s]%s %s\n", d.Severity, d.RuleID, path, d.Message)
	}
	if res.Blocked() {
		return &ExitError{Code: ExitBlocked, Err: fmt.Errorf("blocked by the diagnostics above")}
	}
	return nil
}
