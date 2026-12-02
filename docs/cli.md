# chartcontext CLI

Computes the values the Rancher UI would add to a chart, using your Rancher kubeconfig, so Helm
installs get the same result as UI installs. It only reads from Rancher.

> Status: read-only commands (`facts`, `values`, `explain`, `version`). `install`/`upgrade`,
> `--set` flags and packaging as a Helm plugin come next.

## Build

```sh
make cli    # bin/chartcontext
```

## Usage

```sh
# What Rancher would add, and why
chartcontext explain rancher-charts/rancher-monitoring

# Install with those values (your own -f files go to chartcontext, so they win)
helm install rancher-monitoring-crd rancher-charts/rancher-monitoring-crd -n cattle-monitoring-system \
  -f <(chartcontext values rancher-charts/rancher-monitoring-crd)
helm install rancher-monitoring rancher-charts/rancher-monitoring -n cattle-monitoring-system \
  -f <(chartcontext values rancher-charts/rancher-monitoring -f my-values.yaml)
```

- **Connection:** the Rancher URL, the cluster ID and the credentials come from the current kubeconfig context. Rancher-generated
  kubeconfigs work as is, whether they embed a token or use the `rancher token` exec plugin. Authorized cluster endpoint
  contexts use the matching Rancher context in the same file. Otherwise pass `--rancher-url` and `--cluster`.
- **Charts:** fetched with your own `helm pull` (`repo/name`, `oci://…`, `--repo URL`), or read from a local path.
- **Output streams:** diagnostics and any dependency charts to install first go to stderr; values go to stdout.
- **Exit codes:** 0 OK, 1 error, 2 blocked by a blocking diagnostic.

## Offline

```sh
chartcontext facts > facts.yaml                    # with Rancher access
chartcontext --facts facts.yaml values CHART       # anywhere, e.g. CI or Argo CD
```

The facts file is the library's JSON form of `Facts`; YAML is accepted too.

## Permissions

All calls are read-only GETs. Cluster members can read everything the rules need except the System project ID,
which needs cluster owner rights. Without it, that value is skipped with a warning; `--strict` turns any
skipped fact into an error. Rancher answers a member's project list with an empty list rather than a 403,
so the warning says the project isn't visible.

## Flags

| Flag | Meaning |
|---|---|
| `--kubeconfig`, `--kube-context` | kubeconfig and context (Helm plugin env `HELM_KUBECONTEXT` is honored) |
| `--rancher-url`, `--cluster` | override what the kubeconfig says |
| `--facts FILE` | use saved facts instead of the Rancher API |
| `--strict` | fail when a fact can't be read |
| `-o yaml\|json` | output format (`explain`: table or json) |
| `-n`, `--release` | namespace and release name you intend to use |
| `--version`, `--devel`, `--repo`, `--username`, … | passed to `helm pull` |
| `-f FILE` | your values (repeatable, `-` for stdin), merged like Helm |
| `--preserve PATH` | a value that counts as yours even if it equals the chart default |
| `--dependency NAME=REF` | where to fetch an auto-install dependency (e.g. for local charts) |
| `--rancher-source` | treat the repo as a Rancher repo (mirrors) |
| `--enable-windows-rules`, `--block-on-version-mismatch` | rule options |

## Current limits

- No `--set` flags yet; use `-f`.
- `catalog.cattle.io/auto-install-gvr` is not supported; no Rancher chart uses it today.
- `values` assumes an install. For upgrades, the record of earlier injections isn't read yet.
- The newest chart in a public repo may target a newer Rancher. The `version.rancher` warning says so; pin `--version`.
