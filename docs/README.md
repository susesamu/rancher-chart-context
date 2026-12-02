# rancher-chart-context documentation

| Document | What it covers |
|---|---|
| [rules.md](rules.md) | The rule catalog: every rule, its ID, what it writes, when, and where the behavior came from. |
| [semantics.md](semantics.md) | How values are read and written: "user set", set-if-unset vs adopted, chart-default equality, `PreservePaths`, merging, upgrade refresh, the injection record. |
| [facts.md](facts.md) | Every `Facts` field and exactly where a Rancher adapter must read it from (settings, v3 Cluster, provisioning Cluster, Projects). |
| [integration.md](integration.md) | How a consumer calls the library and applies the result, with the ordering constraints for Rancher's catalog API (helmop). |
| [cli.md](cli.md) | The `chartcontext` CLI: install, upgrade, template, values; getting it (plugin, binary, image); flags. |
| [argocd.md](argocd.md) | Using `chartcontext template` as an Argo CD Config Management Plugin. |
| [current-behavior.md](current-behavior.md) | Reference inventory of how charts are installed **today**: the UI, Rancher server, Terraform provider, and what each chart consumes. Includes known bugs found upstream. |

Source references (`file:line`) were taken from these checkouts and will drift:

| Repo | Commit |
|---|---|
| rancher/rancher | `11eb6e0de4` |
| rancher/dashboard | `300e0de01` |
| rancher/charts | `67d7179a2` |
| rancher/terraform-provider-rancher2 | `8ccd8ec6` |
| rancher/webhook | `72c2f71` |
