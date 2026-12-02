# chartcontext CLI

Installs and upgrades Rancher charts with the values the Rancher UI would add, using your Rancher
kubeconfig and your own `helm`. Rancher is only read from; changes go through helm.

> Status: `install`, `upgrade`, `template`, `values`, `explain`, `facts`, `version`.

## Get it

| How | Command |
|---|---|
| Binary | `make cli` builds `bin/chartcontext` |
| Helm plugin | `make plugin` installs it as `helm rancher …` into the helm on `PATH` (Helm 3 or 4) |
| Image | `docker build -t chartcontext .` (chartcontext + helm, for Argo CD) |

As a plugin, every command is `helm rancher <command>`, and it runs the helm that invoked it.
Helm passes `-n`, `--kube-context` and `--kubeconfig` to plugins as environment variables. When `-n` is
not given, it arrives as `default`. `upgrade` then also looks in the chart's forced namespace, where `install` puts the release.
The `install` info line about `default` being replaced means the same thing.

## Install and upgrade

Same arguments as `helm install` / `helm upgrade`:

```sh
chartcontext install rancher-monitoring rancher-charts/rancher-monitoring --create-namespace --wait \
  -f my-values.yaml --set grafana.enabled=false
chartcontext upgrade rancher-monitoring rancher-charts/rancher-monitoring --wait
```

What happens:
1. **Values.** Your `-f`/`--set*` values are merged exactly as helm merges them, and they always win over what Rancher adds.
2. **Placement.** The chart's forced namespace and release name apply, as in the UI; `--keep-release-name` keeps yours.
3. **Dependencies.** `catalog.cattle.io/auto-install` charts (CRD charts) are installed or upgraded first, with
   `helm upgrade --install`.
4. **Record.** What was added is recorded on the release as a Chart.yaml annotation, `chartcontext.cattle.io/record`.
   It holds hashes only, and Rancher's App object shows it.
5. **Helm.** Your helm runs with one resolved values file. Other helm flags (`--wait`, `--timeout`, `--create-namespace`, …)
   are passed through. Chart-download flags (`--version`, `--repo`, `--verify`, auth) are used to fetch the chart, which
   is then installed from a local file.

On **upgrade**:
- **Previous release:** the deployed values and the record are read with `helm get values` and `helm get metadata`.
- **Refresh:** values Rancher added that you never changed are recomputed from current facts. For example, a new server URL reaches the
  release. Values you changed are kept.
- **Which values the upgrade starts from** follows helm:
  - no value flags reuses the deployed values;
  - `--reset-values` uses only the new flags;
  - `--reuse-values` and `--reset-then-reuse-values` merge the new flags over the deployed values.
- **One difference from helm:** the new chart's defaults always apply, even with `--reuse-values`.
- **Missing release:** `--install` installs it.

`--dry-run-cli` prints the helm commands and their values files instead of running them. The output includes any secrets in your values.

## Template

`chartcontext template RELEASE CHART` renders the dependency charts, then the chart, to stdout with `helm template`, using the same
values. Nothing is installed or recorded. It's meant for Argo CD; see [argocd.md](argocd.md). Template flags such as
`--kube-version`, `--api-versions` and `--include-crds` pass through.

## Values only

```sh
chartcontext explain rancher-charts/rancher-monitoring        # what Rancher would add, and why
helm install … -f <(chartcontext values rancher-charts/rancher-monitoring -f my-values.yaml)
```

`values` assumes an install and prints dependency charts to install first on stderr.

## How it connects

- **Rancher:** the Rancher URL, the cluster ID and the credentials come from the current kubeconfig context. Rancher-generated
  kubeconfigs work as is, whether they embed a token or use the `rancher token` exec plugin. Authorized cluster endpoint
  contexts use the matching Rancher context in the same file. Otherwise pass `--rancher-url` and `--cluster`.
- **Helm:** helm gets the same `--kubeconfig` / `--kube-context`, so it also goes through Rancher.
- **Charts:** fetched with your own `helm pull` (`repo/name`, `oci://…`, `--repo URL`), or read from a local path.
  Local directories are packaged with `helm package`.
- **Output:** diagnostics go to stderr.
- **Exit codes:** 0 OK, 1 error, 2 blocked by a blocking diagnostic, 3 helm failed.

## Offline

```sh
chartcontext facts > facts.yaml                    # with Rancher access
chartcontext --facts facts.yaml values CHART       # anywhere, e.g. CI or Argo CD
```

The facts file is the library's JSON form of `Facts`; YAML is accepted too.

## Permissions

All Rancher calls are read-only GETs. Cluster members can read everything the rules need except the System
project ID, which needs cluster owner rights. Without it, that value is skipped with a warning; `--strict` turns
any skipped fact into an error. Rancher answers a member's project list with an empty list rather than a 403,
so the warning says the project isn't visible.

## Flags

| Flag | Meaning |
|---|---|
| `--kubeconfig`, `--kube-context` | kubeconfig and context, also passed to helm (`HELM_KUBECONTEXT` is honored) |
| `--rancher-url`, `--cluster` | override what the kubeconfig says |
| `--facts FILE` | use saved facts instead of the Rancher API |
| `--strict` | fail when a fact can't be read |
| `-n`, `--release` (`values`/`explain`) | namespace and release name you intend to use |
| `--version`, `--devel`, `--repo`, `--verify`, `--keyring`, `--username`, … | used to fetch the chart |
| `-f`, `--set`, `--set-string`, `--set-file`, `--set-json`, `--set-literal` | your values, merged like helm |
| `--reuse-values`, `--reset-values`, `--reset-then-reuse-values` | upgrade value rules, as in helm |
| `--preserve PATH` | a value that counts as yours even if it equals the chart default |
| `--dependency NAME=REF` | where to fetch an auto-install dependency (e.g. for local charts) |
| `--skip-dependencies` | don't install dependencies (they're already installed) |
| `--no-record` | don't record what was added (upgrades then can't refresh it) |
| `--keep-release-name` | keep your release name even if the chart forces another |
| `--dry-run-cli` | print the helm commands and values instead of running them |
| `--rancher-source` | treat the repo as a Rancher repo (mirrors) |
| `--enable-windows-rules`, `--block-on-version-mismatch` | rule options |
| `-o yaml\|json` (`values`/`facts`/`explain`) | output format (`explain`: table or json) |

On `install`/`upgrade`, any flag not listed is passed to helm. One that takes a value must use the `--flag=value`
form or go after `--`.

## Current limits

- `catalog.cattle.io/auto-install-gvr` is not supported; no Rancher chart uses it today.
- `--verify` checks the chart when it's downloaded (or the local archive with its `.prov`). The installed archive
  carries the record, so it is a modified copy and has no signature of its own.
- The newest chart in a public repo may target a newer Rancher. The `version.rancher` warning says so; pin `--version`.
