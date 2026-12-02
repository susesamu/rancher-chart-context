// Package cli implements the chartcontext commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
	cc "github.com/susesamu/rancher-chart-context"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/facts"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/kube"
	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/rancher"
)

// ExitError carries a process exit code.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string { return e.Err.Error() }
func (e *ExitError) Unwrap() error { return e.Err }

// ExitBlocked is the exit code when a blocking diagnostic stops the command. Other errors exit 1.
const ExitBlocked = 2

// options are the flags shared by all commands.
type options struct {
	stdout, stderr io.Writer

	kubeconfig, kubeContext string
	rancherURL, clusterID   string
	factsFile               string
	strict                  bool
	output                  string
	helmBin                 string
}

// NewRoot returns the root command. getenv supplies HELM_* defaults when run as a Helm plugin.
func NewRoot(stdout, stderr io.Writer, getenv func(string) string) *cobra.Command {
	o := &options{stdout: stdout, stderr: stderr}
	root := &cobra.Command{
		Use:           "chartcontext",
		Short:         "Install Rancher charts with the values the Rancher UI would add",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(stdout)
	root.SetErr(stderr)

	f := root.PersistentFlags()
	f.StringVar(&o.kubeconfig, "kubeconfig", "", "kubeconfig file (default: $KUBECONFIG or ~/.kube/config)")
	f.StringVar(&o.kubeContext, "kube-context", getenv("HELM_KUBECONTEXT"), "kubeconfig context")
	f.StringVar(&o.rancherURL, "rancher-url", "", "Rancher server URL (default: from the kubeconfig)")
	f.StringVar(&o.clusterID, "cluster", "", "Rancher cluster ID (default: from the kubeconfig)")
	f.StringVar(&o.factsFile, "facts", "", "read facts from this file instead of the Rancher API")
	f.BoolVar(&o.strict, "strict", false, "fail when a fact can't be read")
	f.StringVarP(&o.output, "output", "o", "", "output format: yaml or json (explain: table or json)")
	helmBin := getenv("HELM_BIN")
	if helmBin == "" {
		helmBin = "helm"
	}
	f.StringVar(&o.helmBin, "helm-bin", helmBin, "helm binary")

	root.AddCommand(newFactsCmd(o), newValuesCmd(o, getenv), newExplainCmd(o, getenv), newVersionCmd(o),
		newReleaseCmd(o, getenv, modeInstall), newReleaseCmd(o, getenv, modeUpgrade), newReleaseCmd(o, getenv, modeTemplate))
	return root
}

// Main runs the CLI and returns the process exit code.
func Main(args []string) int {
	root := NewRoot(os.Stdout, os.Stderr, os.Getenv)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	if err == nil {
		return 0
	}
	fmt.Fprintln(os.Stderr, "Error:", err)
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	return 1
}

// facts reads facts from --facts or the Rancher API. Unreadable facts are warnings, or errors with
// --strict.
func (o *options) facts(ctx context.Context) (cc.Facts, error) {
	if o.factsFile != "" {
		return facts.Load(o.factsFile)
	}
	t, err := kube.Resolve(kube.Options{Kubeconfig: o.kubeconfig, Context: o.kubeContext, RancherURL: o.rancherURL, ClusterID: o.clusterID})
	if err != nil {
		return cc.Facts{}, err
	}
	f, warnings, err := rancher.New(t.RancherURL, t.HTTP).Facts(ctx, t.ClusterID)
	if err != nil {
		return cc.Facts{}, err
	}
	for _, w := range warnings {
		if o.strict {
			return cc.Facts{}, fmt.Errorf("%s (--strict)", w)
		}
		fmt.Fprintln(o.stderr, "warning:", w)
	}
	return f, nil
}
