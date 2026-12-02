# Argo CD

Argo CD renders charts itself with `helm template`, so plain Helm installs from Argo CD miss the
values the Rancher UI adds. A Config Management Plugin (CMP) running `chartcontext template` fixes
that. It renders the chart and its CRD dependency charts with Rancher's values, and Argo CD applies the result.

> Status: the command below is tested locally with Argo CD's environment variables. A full Argo CD
> installation hasn't been tested yet.

## Facts

The plugin sidecar has no Rancher credentials, so it reads the facts from a file. Generate it once per
target cluster with Rancher access, and refresh it when the cluster or Rancher changes:

```sh
chartcontext --kube-context <rancher context for the cluster> facts > facts.yaml
kubectl -n argocd create configmap chartcontext-facts-prod-east --from-file=facts.yaml
```

The file holds no secrets: cluster ID and name, Rancher URL, registry, cluster type, and capacity.

## Plugin

`chartcontext-plugin.yaml`, in a ConfigMap mounted into the sidecar at `/home/argocd/cmp-server/config/plugin.yaml`:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: ConfigManagementPlugin
metadata:
  name: chartcontext
spec:
  version: v1.0
  generate:
    command: [sh, -c]
    args:
      - >-
        chartcontext --facts /facts/facts.yaml template "$ARGOCD_APP_NAME" .
        --namespace "$ARGOCD_APP_NAMESPACE"
        --kube-version "$KUBE_VERSION" --api-versions "$KUBE_API_VERSIONS"
        ${ARGOCD_ENV_VALUES:+-f "$ARGOCD_ENV_VALUES"}
  discover:
    fileName: Chart.yaml
```

The sidecar, added to the `argocd-repo-server` Deployment:

```yaml
- name: chartcontext
  image: <your registry>/chartcontext:<tag>   # built from the repo's Dockerfile (chartcontext + helm)
  command: [/var/run/argocd/argocd-cmp-server]
  securityContext: {runAsNonRoot: true, runAsUser: 999}
  volumeMounts:
    - {name: var-files, mountPath: /var/run/argocd}
    - {name: plugins, mountPath: /home/argocd/cmp-server/plugins}
    - {name: chartcontext-plugin, mountPath: /home/argocd/cmp-server/config/plugin.yaml, subPath: plugin.yaml}
    - {name: chartcontext-facts, mountPath: /facts}
    - {name: cmp-tmp, mountPath: /tmp}
```

## Application

Point the Application at a chart directory, and select the plugin:

```yaml
spec:
  source:
    repoURL: https://github.com/your-org/charts-mirror
    path: rancher-monitoring
    plugin:
      name: chartcontext-v1.0
      env:
        - {name: VALUES, value: values-prod.yaml}
  destination:
    name: prod-east
    namespace: cattle-monitoring-system
```

Notes:
- **Facts per cluster:** each target cluster needs its own facts file. Use one facts ConfigMap per cluster, and a plugin variant or env
  parameter that selects it.
- **Dependencies:** CRD dependency charts are rendered into the same manifest stream. They are found next to the chart
  (`--dependency NAME=PATH` for a local path, since the repo has no index).
- **No record:** there's no Helm release under Argo CD, so the record isn't written. Argo CD's own diffing keeps the values current.
- **Placement:** the chart's forced namespace and release name apply. Set the Application's destination namespace to match.
