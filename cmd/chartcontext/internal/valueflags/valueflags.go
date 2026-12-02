// Package valueflags merges -f/--set* exactly as helm does, using helm's own code.
package valueflags

import (
	"github.com/spf13/pflag"
	"helm.sh/helm/v4/pkg/cli"
	"helm.sh/helm/v4/pkg/cli/values"
	"helm.sh/helm/v4/pkg/getter"
)

// Options are helm's value flags.
type Options = values.Options

// AddFlags registers -f, --set, --set-string, --set-file, --set-json and --set-literal.
func AddFlags(f *pflag.FlagSet, o *Options) {
	f.StringArrayVarP(&o.ValueFiles, "values", "f", nil, "values file or URL (repeatable; - for stdin)")
	f.StringArrayVar(&o.Values, "set", nil, "set values (key1=val1,key2=val2)")
	f.StringArrayVar(&o.StringValues, "set-string", nil, "set STRING values")
	f.StringArrayVar(&o.FileValues, "set-file", nil, "set values from files (key=path)")
	f.StringArrayVar(&o.JSONValues, "set-json", nil, "set JSON values (key=jsonval)")
	f.StringArrayVar(&o.LiteralValues, "set-literal", nil, "set a literal STRING value")
}

// Merge applies the options in helm's order: -f files, then --set-json, --set, --set-string,
// --set-file, --set-literal. Values files may be URLs, fetched with helm's getters.
func Merge(o Options) (map[string]any, error) {
	return o.MergeValues(getter.All(cli.New()))
}
