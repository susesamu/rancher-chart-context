// Command chartcontext installs Rancher charts with the values the Rancher UI would add.
package main

import (
	"os"

	"github.com/susesamu/rancher-chart-context/cmd/chartcontext/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:]))
}
