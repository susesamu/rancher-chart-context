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
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/valueflags"
	"github.com/susesamu/rancher-chart-context/rules"
)

// chartOptions are the flags of commands that resolve a chart.
type chartOptions struct {
	namespace, releaseName, version string
	devel, rancherSource            bool
	values                          valueflags.Options
	preserve, deps                  []string
	windowsRules, blockVersions     bool
	// chart download
	username, password, caFile, certFile, keyFile, repo, keyring string
	insecure, plainHTTP, verify, passCredentials                 bool
}

func (c *chartOptions) addFlags(cmd *cobra.Command, getenv func(string) string) {
	f := cmd.Flags()
	f.StringVarP(&c.namespace, "namespace", "n", getenv("HELM_NAMESPACE"), "release namespace")
	f.StringVar(&c.releaseName, "release", "", "release name")
	f.StringVar(&c.version, "version", "", "chart version (default: latest)")
	f.BoolVar(&c.devel, "devel", false, "use development versions too")
	f.BoolVar(&c.rancherSource, "rancher-source", false, "treat the chart repo as a Rancher repo (e.g. a mirror)")
	valueflags.AddFlags(f, &c.values)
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
	f.StringVar(&c.keyring, "keyring", "", "keyring for --verify")
	f.BoolVar(&c.verify, "verify", false, "verify the chart's provenance when downloading it")
	f.BoolVar(&c.insecure, "insecure-skip-tls-verify", false, "skip TLS verification for the chart download")
	f.BoolVar(&c.plainHTTP, "plain-http", false, "use plain HTTP for the chart download")
	f.BoolVar(&c.passCredentials, "pass-credentials", false, "pass credentials to all domains")
}

func (c *chartOptions) pullArgs() []string {
	var args []string
	for _, kv := range [][2]string{
		{"--username", c.username}, {"--password", c.password}, {"--ca-file", c.caFile},
		{"--cert-file", c.certFile}, {"--key-file", c.keyFile}, {"--repo", c.repo}, {"--keyring", c.keyring},
	} {
		if kv[1] != "" {
			args = append(args, kv[0]+"="+kv[1])
		}
	}
	for _, f := range []struct {
		flag string
		on   bool
	}{
		{"--devel", c.devel}, {"--verify", c.verify}, {"--insecure-skip-tls-verify", c.insecure},
		{"--plain-http", c.plainHTTP}, {"--pass-credentials", c.passCredentials},
	} {
		if f.on {
			args = append(args, f.flag)
		}
	}
	return args
}

func (c *chartOptions) ruleOptions() rules.Options {
	return rules.Options{EnableNewWindowsRules: c.windowsRules, BlockOnVersionMismatch: c.blockVersions}
}

// session holds a fetched chart and its temporary files until the command finishes.
type session struct {
	tmp     string
	fetcher *charts.Fetcher
	index   *charts.Index
	chart   cc.Chart
	file    string // the chart's local file (archive or directory)
}

func newSession(ctx context.Context, o *options, c *chartOptions, ref string) (*session, error) {
	tmp, err := os.MkdirTemp("", "chartcontext-")
	if err != nil {
		return nil, err
	}
	s := &session{tmp: tmp}
	s.fetcher = &charts.Fetcher{
		Helm: helmexec.Helm{Bin: o.helmBin}, PullArgs: c.pullArgs(), TempDir: tmp,
		RepoURL: c.repo, RancherSource: c.rancherSource, Verify: c.verify, Keyring: c.keyring,
	}
	overrides := map[string]string{}
	for _, d := range c.deps {
		name, dref, ok := strings.Cut(d, "=")
		if !ok || name == "" || dref == "" {
			s.close()
			return nil, fmt.Errorf("invalid --dependency %q, want NAME=CHARTREF", d)
		}
		overrides[name] = dref
	}
	s.index = &charts.Index{Ctx: ctx, Fetcher: s.fetcher, MainRef: ref, Overrides: overrides}
	if s.chart, s.file, err = s.fetcher.Load(ctx, ref, c.version); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *session) close() { _ = os.RemoveAll(s.tmp) }

// resolve runs the default rules. Without a way to locate dependencies (e.g. a local chart and no
// --dependency), they come back unresolved.
func (s *session) resolve(ctx context.Context, o *options, c *chartOptions, in cc.Input) (cc.Result, error) {
	f, err := o.facts(ctx)
	if err != nil {
		return cc.Result{}, err
	}
	in.Facts, in.Chart, in.PreservePaths = f, s.chart, c.preserve
	if s.index.Ref("x") != "" || len(s.index.Overrides) > 0 {
		in.Index = s.index
	}
	return cc.NewEngine(rules.Default(c.ruleOptions())...).Resolve(in)
}

// resolveInstall is what values and explain show: the chart resolved for an install. The caller
// closes the session.
func resolveInstall(ctx context.Context, o *options, c *chartOptions, ref string) (cc.Result, *session, error) {
	s, err := newSession(ctx, o, c, ref)
	if err != nil {
		return cc.Result{}, nil, err
	}
	user, err := valueflags.Merge(c.values)
	if err != nil {
		s.close()
		return cc.Result{}, nil, err
	}
	res, err := s.resolve(ctx, o, c, cc.Input{
		Operation: cc.Install, UserValues: user, Namespace: c.namespace, ReleaseName: c.releaseName,
	})
	if err != nil {
		s.close()
		return cc.Result{}, nil, err
	}
	return res, s, nil
}

// mergeMaps overlays b on a, merging maps recursively (helm's CoalesceTables for user values).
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
