package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime/debug"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"
	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/charts"
	"github.com/susesamu/rancher-chart-context/rules"
	"sigs.k8s.io/yaml"
)

// Version is set at build time (-ldflags "-X .../internal/cli.Version=v1.2.3").
var Version = "dev"

func newFactsCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "facts",
		Short: "Print the facts gathered from Rancher (save them for --facts)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			f, err := o.facts(cmd.Context())
			if err != nil {
				return err
			}
			return write(o.stdout, o.output, f)
		},
	}
}

func newValuesCmd(o *options, getenv func(string) string) *cobra.Command {
	c := &chartOptions{}
	cmd := &cobra.Command{
		Use:   "values CHART",
		Short: "Print the chart's values with Rancher's values added",
		Long: `Print the chart's values with Rancher's values added, for helm -f:

  helm install rancher-monitoring rancher-charts/rancher-monitoring -n cattle-monitoring-system \
    -f <(chartcontext values rancher-charts/rancher-monitoring -f my-values.yaml)

Pass your own values with -f so Rancher's values don't override them. Diagnostics, and any
dependency charts to install first, are printed to stderr.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, s, err := resolveInstall(cmd.Context(), o, c, args[0])
			if err != nil {
				return err
			}
			defer s.close()
			if err := printDiagnostics(o.stderr, res); err != nil {
				return err
			}
			for _, d := range res.Dependencies {
				fmt.Fprintf(o.stderr, "note: install %s first: chartcontext values %s\n", depLabel(d), depRef(s.index, d))
			}
			return write(o.stdout, o.output, res.Values)
		},
	}
	c.addFlags(cmd, getenv)
	return cmd
}

func newExplainCmd(o *options, getenv func(string) string) *cobra.Command {
	c := &chartOptions{}
	cmd := &cobra.Command{
		Use:   "explain CHART",
		Short: "Show what Rancher adds to the chart and why",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, s, err := resolveInstall(cmd.Context(), o, c, args[0])
			if err != nil {
				return err
			}
			s.close()
			if o.output == "json" {
				if err := write(o.stdout, "json", res); err != nil {
					return err
				}
			} else {
				explainTable(o.stdout, res)
			}
			if res.Blocked() {
				return &ExitError{Code: ExitBlocked, Err: fmt.Errorf("blocked")}
			}
			return nil
		},
	}
	c.addFlags(cmd, getenv)
	return cmd
}

func newVersionCmd(o *options) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print versions and the rules applied",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			lib := "unknown"
			if bi, ok := debug.ReadBuildInfo(); ok {
				for _, d := range bi.Deps {
					if d.Path == "github.com/susesamu/rancher-chart-context" {
						lib = d.Version
						if d.Replace != nil {
							lib = "bundled" // built from the same source tree
						}
					}
				}
			}
			fmt.Fprintf(o.stdout, "chartcontext %s (library %s)\nrules:\n", Version, lib)
			for _, r := range rules.Default(rules.Options{EnableNewWindowsRules: true}) {
				fmt.Fprintf(o.stdout, "  %s\n", r.ID())
			}
			return nil
		},
	}
}

func explainTable(w io.Writer, res cc.Result) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	defer tw.Flush()
	t := res.Target
	fmt.Fprintf(tw, "TARGET\tnamespace=%s%s\trelease=%s%s\n", t.Namespace, forced(t.NamespaceForced), t.ReleaseName, forced(t.ReleaseNameForced))
	if len(res.Dependencies) > 0 {
		fmt.Fprintln(tw, "\nDEPENDENCIES\tVERSION\tRELEASE")
		for _, d := range res.Dependencies {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", d.Name, orDash(d.Version), d.ReleaseName)
		}
	}
	if len(res.Injections) > 0 {
		fmt.Fprintln(tw, "\nPATH\tVALUE\tRULE\tMODE")
		for _, i := range res.Injections {
			v, _ := json.Marshal(i.Value)
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", i.Path, v, i.RuleID, i.Mode)
		}
	}
	if len(res.Diagnostics) > 0 {
		fmt.Fprintln(tw, "\nDIAGNOSTICS")
		for _, d := range res.Diagnostics {
			fmt.Fprintf(tw, "%s\t[%s]\t%s\n", d.Severity, d.RuleID, d.Message)
		}
	}
}

func write(w io.Writer, format string, v any) error {
	switch format {
	case "", "yaml":
		b, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	default:
		return fmt.Errorf("unknown output format %q (want yaml or json)", format)
	}
}

func depLabel(d cc.Dependency) string {
	return strings.TrimSpace(fmt.Sprintf("%s %s (release %s)", d.Name, d.Version, d.ReleaseName))
}

func depRef(index *charts.Index, d cc.Dependency) string {
	ref := index.Ref(d.Name)
	if ref == "" {
		ref = d.Name
	}
	if d.Version != "" {
		ref += " --version " + d.Version
	}
	if index.Fetcher.RepoURL != "" {
		ref += " --repo " + index.Fetcher.RepoURL
	}
	return ref
}

func forced(b bool) string {
	if b {
		return " (forced)"
	}
	return ""
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
