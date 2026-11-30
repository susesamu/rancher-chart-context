# Value semantics

## Values model

- Values are JSON-compatible trees: `map[string]any`, `[]any`, `string`, `bool`, numbers, and `nil`. This is what Helm uses.
- Paths are dotted strings: `global.cattle.clusterId`.
  - A literal dot in a key is written `\.` and a literal backslash `\\`, as in `labels.app\.kubernetes\.io/name`.
  - Empty paths and empty segments are invalid.
- Lists are atomic. They are never merged element by element.
- `Resolve` never mutates its input. `Result.Values` and `Dependency.Values` are deep copies.

## When is a value "user set"?

`Plan.UserSet(path)` is true when **all** of these hold:

1. The key is **present** in the user values. An explicit `null` counts as present, matching the UI's
   `typeof get(obj,key) === 'undefined'` check.
2. **And** one of:
   - the value **differs** from the chart's own `values.yaml` default at that path, or
   - the chart declares no default there, or
   - the path is listed in `Input.PreservePaths`.

Why chart-default equality counts as unset:
- The UI only ever sends the diff between the form and `values.yaml`, so a value equal to the default never reaches the server.
- Clients that send a full `values.yaml`, such as Terraform users pasting the chart's file, would otherwise block every injection. prometheus-federator, for example, declares `url: ""`, `clusterId: ""` and `systemProjectId: ""`.

The cost is that a deliberate choice equal to the default looks like "no choice". `PreservePaths` exists for that case:

```go
// The user really wants no registry, although "" is also the chart default.
in.UserValues = map[string]any{"global": map[string]any{"cattle": map[string]any{"systemDefaultRegistry": ""}}}
in.PreservePaths = []string{"global.cattle.systemDefaultRegistry"}
```

## Modes

| Mode | Meaning | Recorded? |
|---|---|---|
| `set-if-unset` | The key was not user-set and the rule wrote it. A chart-default value already there is replaced. | yes |
| (no-op) | The value the rule would write **equals the chart's default** and the user didn't set the key. Nothing is written, because Helm applies the default anyway. This matches the UI, which never sends default-equal values. | no |
| `adopted` | The key already held **exactly** the value the rule would write (typically injected by the UI). Nothing changed. | yes |

Adoption is checked before "user set". So during the migration, values the UI already injected end up in the
record, and later upgrades can refresh them even though the server never placed them.

## Write safety

- Missing intermediate maps are created. An intermediate key holding `null` is replaced by a map.
- An intermediate key holding anything else (e.g. `global.cattle: "oops"`) is **never overwritten**. The rule's write
  is skipped with a **warning** diagnostic, and the tree is left untouched.
- Rules **merge into** `global` and never replace it. Charts dereference `.Values.global.cattle.X` directly, so a
  missing `global.cattle` map is a nil-pointer render error.

## Idempotence

`Resolve(in with UserValues = Resolve(in).Values)` returns the same values and the same record, and every
injection in the second pass is `adopted`. This is what allows the UI (still injecting) and the server
(running the library) to overlap safely.

## Upgrades and the injection record

`Result.Record` lists every injected or adopted path with the rule ID and a **hash** of the value. Values
themselves are never stored, so URLs and names don't leak into annotations.

```json
{"v":1,"i":[{"p":"global.cattle.clusterId","r":"global.cluster-id","h":"3f1c…"}]}
```

The consumer persists `Record.Encode()` as the annotation `chartcontext.cattle.io/record` on the release. On the next
upgrade it passes the deployed release's chart annotations as `Input.DeployedChartAnnotations`, and the engine decodes the
record from there. A consumer can also decode it itself and pass `Input.Previous`, which takes precedence. An unreadable
record is ignored with an `engine` **warning**.

When `Operation == Upgrade` and a record is available, before any rule runs:

- **A recorded path still holds the hashed value:** the user never touched it. It is removed, so the rules recompute it from current facts.
  - For example, a changed `server-url` reaches the release.
  - If the fact is gone, the value disappears too, for example `windows.enabled` after the Windows workers are removed.
- **A recorded path holds a different value:** the user changed it, so it is kept.
- **The path is not recorded:** normal rules apply.

When there is **no record** (releases installed before the library), a stale injected value looks user-set and is
kept. Once the release has gone through one upgrade with the library, it carries a record.

This replaces the UI's `removeGlobalValuesFrom` (`install.vue:1389-1431`). That function deletes values equal to the
*current* facts, so it can't refresh a value whose fact changed, and it can't tell a user who chose the same value.

`DecodeRecord` rejects unknown schema versions, so an older library never misreads a newer format. The upgrade then proceeds
without a record.

## Diagnostics

| Severity | Meaning |
|---|---|
| `info` | Something was overridden by design, e.g. the requested namespace was replaced by the chart annotation. |
| `warning` | The operation can proceed, but something is off: a dependency was not found, a malformed annotation entry, a value that couldn't be placed. |
| `blocking` | The operation must not proceed. Check with `Result.Blocked()`. |

`Resolve` returns an **error** only for invalid input (unknown operation, missing chart name), an index error,
or a bug inside a rule (an invalid path, or a panic, which is recovered and reported with the rule ID).
