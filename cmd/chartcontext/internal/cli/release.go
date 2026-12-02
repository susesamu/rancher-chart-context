package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/charts"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/helmargs"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/helmexec"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/valueflags"
	"sigs.k8s.io/yaml"
)

// ExitHelmFailed is the exit code when a helm install/upgrade fails.
const ExitHelmFailed = 3

const releaseHelp = `Takes helm's arguments. chartcontext:
  - merges your -f/--set* values (they always win over what Rancher adds);
  - installs auto-install dependencies (CRD charts) first, with helm upgrade --install;
  - records what it added on the release (a Chart.yaml annotation), so upgrades refresh it;
  - runs your helm with one resolved values file. Other helm flags are passed through.

chartcontext flags: --facts, --rancher-url, --cluster, --strict, --helm-bin, --dependency NAME=REF,
--preserve PATH, --skip-dependencies, --no-record, --keep-release-name, --dry-run-cli (print the
helm commands and values, including any secrets in them, instead of running them),
--rancher-source, --enable-windows-rules, --block-on-version-mismatch.`

func newReleaseCmd(o *options, getenv func(string) string, upgrade bool) *cobra.Command {
	verb, short := "install", "Install a chart with the values the Rancher UI would add"
	if upgrade {
		verb, short = "upgrade", "Upgrade a release, refreshing the values Rancher added"
	}
	return &cobra.Command{
		Use:                verb + " RELEASE CHART [flags] [-- helm flags]",
		Short:              short,
		Long:               short + ".\n\n" + releaseHelp,
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			a, err := helmargs.Parse(args)
			if err != nil {
				return err
			}
			if a.Bool("help") {
				return cmd.Help()
			}
			if len(a.Positionals) != 2 {
				return fmt.Errorf("usage: chartcontext %s RELEASE CHART [flags]", verb)
			}
			ro, c := o.withArgs(a), chartOptionsFrom(a, getenv)
			return runRelease(cmd.Context(), ro, c, a, upgrade, a.Positionals[0], a.Positionals[1])
		},
	}
}

// withArgs returns a copy of o with the global flags given on the release command line.
func (o *options) withArgs(a *helmargs.Args) *options {
	c := *o
	for name, dst := range map[string]*string{
		"kubeconfig": &c.kubeconfig, "kube-context": &c.kubeContext, "rancher-url": &c.rancherURL,
		"cluster": &c.clusterID, "facts": &c.factsFile, "helm-bin": &c.helmBin,
	} {
		if a.Has(name) {
			*dst = a.String(name)
		}
	}
	if a.Has("strict") {
		c.strict = a.Bool("strict")
	}
	return &c
}

func chartOptionsFrom(a *helmargs.Args, getenv func(string) string) *chartOptions {
	ns := a.String("namespace")
	if ns == "" {
		ns = getenv("HELM_NAMESPACE")
	}
	return &chartOptions{
		namespace: ns, version: a.String("version"), devel: a.Bool("devel"), rancherSource: a.Bool("rancher-source"),
		values: valueflags.Options{
			ValueFiles: a.Strings("values"), Values: a.Strings("set"), StringValues: a.Strings("set-string"),
			FileValues: a.Strings("set-file"), JSONValues: a.Strings("set-json"), LiteralValues: a.Strings("set-literal"),
		},
		preserve: a.Strings("preserve"), deps: a.Strings("dependency"),
		windowsRules: a.Bool("enable-windows-rules"), blockVersions: a.Bool("block-on-version-mismatch"),
		username: a.String("username"), password: a.String("password"), caFile: a.String("ca-file"),
		certFile: a.String("cert-file"), keyFile: a.String("key-file"), repo: a.String("repo"), keyring: a.String("keyring"),
		insecure: a.Bool("insecure-skip-tls-verify"), plainHTTP: a.Bool("plain-http"), verify: a.Bool("verify"),
		passCredentials: a.Bool("pass-credentials"),
	}
}

type helmCall struct {
	desc   string
	args   []string
	values map[string]any
	file   string // where values are written; args reference it
}

func runRelease(ctx context.Context, o *options, c *chartOptions, a *helmargs.Args, upgrade bool, release, ref string) error {
	s, err := newSession(ctx, o, c, ref)
	if err != nil {
		return err
	}
	defer s.close()
	helm := helmexec.Helm{Bin: o.helmBin}

	newVals, err := valueflags.Merge(c.values)
	if err != nil {
		return err
	}
	in := cc.Input{Operation: cc.Install, UserValues: newVals, Namespace: c.namespace, ReleaseName: release}
	if upgrade {
		ns := c.namespace
		if ns == "" {
			ns = s.chart.Annotation(cc.AnnotationNamespace)
		}
		d, err := getDeployed(ctx, helm, a.Conn, release, ns)
		switch {
		case err != nil:
			return err
		case d == nil && !a.Bool("install"):
			return fmt.Errorf("release %q not found in namespace %q (use --install to install it)", release, ns)
		case d != nil:
			in.Operation, in.Namespace, in.DeployedChartAnnotations = cc.Upgrade, d.namespace, d.annotations
			in.UserValues = upgradeValues(a, d.values, newVals)
			if a.Bool("reuse-values") {
				fmt.Fprintln(o.stderr, "info: --reuse-values applies the new chart's defaults, like --reset-then-reuse-values")
			}
		}
	}

	res, err := s.resolve(ctx, o, c, in)
	if err != nil {
		return err
	}
	if err := printDiagnostics(o.stderr, res); err != nil {
		return err
	}
	target := res.Target
	if a.Bool("keep-release-name") {
		target.ReleaseName = release
	}

	calls, err := planCalls(ctx, s, a, res, target, in.Operation == cc.Upgrade)
	if err != nil {
		return err
	}
	if a.Bool("dry-run-cli") {
		return printCalls(o, calls)
	}
	for _, call := range calls {
		b, err := yaml.Marshal(call.values)
		if err != nil {
			return err
		}
		if err := os.WriteFile(call.file, b, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(o.stderr, "chartcontext: %s\n", call.desc)
		if err := helm.Stream(ctx, o.stdout, o.stderr, call.args...); err != nil {
			return &ExitError{Code: ExitHelmFailed, Err: err}
		}
	}
	return nil
}

// planCalls builds the helm commands: dependencies first, then the main chart.
func planCalls(ctx context.Context, s *session, a *helmargs.Args, res cc.Result, target cc.Target, upgrade bool) ([]helmCall, error) {
	nsArg := func(args []string) []string {
		if target.Namespace != "" {
			args = append(args, "--namespace="+target.Namespace)
		}
		return args
	}
	var calls []helmCall
	if !a.Bool("skip-dependencies") {
		for _, d := range res.Dependencies {
			file := s.index.File(d.Name)
			if !d.Resolved || file == "" {
				return nil, fmt.Errorf("dependency %s is not resolved; pass --dependency %s=CHARTREF, or --skip-dependencies if it is installed", d.Name, d.Name)
			}
			archive, err := s.fetcher.Archive(ctx, file)
			if err != nil {
				return nil, err
			}
			vf := filepath.Join(s.tmp, d.Name+"-values.yaml")
			args := nsArg([]string{"upgrade", "--install", d.ReleaseName, archive, "--reset-values", "--values=" + vf})
			calls = append(calls, helmCall{
				desc: fmt.Sprintf("installing/upgrading dependency %s %s", d.Name, d.Version), values: d.Values, file: vf,
				args: append(args, a.ForwardDeps...),
			})
		}
	}

	archive, err := s.fetcher.Archive(ctx, s.file)
	if err != nil {
		return nil, err
	}
	if !a.Bool("no-record") {
		enc, err := res.Record.Encode()
		if err != nil {
			return nil, err
		}
		dst := filepath.Join(s.tmp, "recorded-"+filepath.Base(archive))
		if err := charts.WithAnnotations(archive, dst, map[string]string{cc.AnnotationRecord: enc}); err != nil {
			return nil, err
		}
		archive = dst
	}
	vf := filepath.Join(s.tmp, "values.yaml")
	args := []string{"install", target.ReleaseName, archive}
	desc := "installing " + target.ReleaseName
	if upgrade || a.Bool("install") {
		args = []string{"upgrade", target.ReleaseName, archive, "--reset-values"}
		if a.Bool("install") {
			args = append(args, "--install")
		}
		desc = "upgrading " + target.ReleaseName
	}
	args = append(nsArg(args), "--values="+vf)
	calls = append(calls, helmCall{desc: desc, values: res.Values, file: vf, args: append(args, a.Forward...)})
	return calls, nil
}

func printCalls(o *options, calls []helmCall) error {
	for _, call := range calls {
		b, err := yaml.Marshal(call.values)
		if err != nil {
			return err
		}
		fmt.Fprintf(o.stdout, "# %s\n# %s:\n%s", call.desc, call.file, indentComment(string(b)))
		quoted := make([]string, len(call.args))
		for i, arg := range call.args {
			quoted[i] = shellQuote(arg)
		}
		fmt.Fprintf(o.stdout, "%s %s\n\n", shellQuote(o.helmBin), strings.Join(quoted, " "))
	}
	return nil
}

func indentComment(s string) string {
	var b strings.Builder
	for _, l := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("#   " + l + "\n")
	}
	return b.String()
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:,+@%", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type deployedRelease struct {
	namespace   string
	values      map[string]any
	annotations map[string]string
}

// getDeployed reads a release's user values and Chart.yaml annotations (where the injection
// record lives) through helm. It returns nil when the release doesn't exist.
func getDeployed(ctx context.Context, helm helmexec.Helm, conn []string, release, ns string) (*deployedRelease, error) {
	args := append([]string{}, conn...)
	if ns != "" {
		args = append(args, "--namespace="+ns)
	}
	var meta struct {
		Namespace   string            `json:"namespace"`
		Annotations map[string]string `json:"annotations"`
	}
	if err := helm.JSON(ctx, &meta, append([]string{"get", "metadata", release, "--output=json"}, args...)...); err != nil {
		if strings.Contains(err.Error(), "not found") {
			return nil, nil
		}
		return nil, err
	}
	var vals map[string]any // "null" when the release has no user values
	if err := helm.JSON(ctx, &vals, append([]string{"get", "values", release, "--output=json"}, args...)...); err != nil {
		return nil, err
	}
	return &deployedRelease{namespace: meta.Namespace, values: vals, annotations: meta.Annotations}, nil
}

// upgradeValues applies helm's rules for which values an upgrade starts from.
func upgradeValues(a *helmargs.Args, previous, newVals map[string]any) map[string]any {
	switch {
	case a.Bool("reset-values"):
		return newVals
	case a.Bool("reuse-values"), a.Bool("reset-then-reuse-values"):
		return mergeMaps(previous, newVals)
	case len(newVals) == 0:
		return previous
	default:
		return newVals
	}
}
