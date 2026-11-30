#!/usr/bin/env python3
"""Refresh testdata/charts from local rancher/charts and ob-team-charts clones.

Writes <name>.json (latest stable version) and <name>@<line>.json (latest of each older
supported line; 107 = Rancher 2.12, 108 = 2.13, ...). A prerelease has "-" before any "+".

Usage: python3 -I scripts/refresh-fixtures.py <rancher/charts> <ob-team-charts>
"""
import json
import pathlib
import re
import sys

import yaml

# Bump when a Rancher minor leaves support.
OLDEST_LINE = 107

# Chart name -> source repo. Charts in both repos come from rancher/charts.
CHARTS = {
    "rancher-monitoring": "charts",
    "rancher-monitoring-crd": "charts",
    "prometheus-federator": "charts",
    "rancher-logging": "charts",
    "longhorn": "charts",
    "neuvector": "charts",
    "rancher-backup": "charts",
    "fleet-crd": "charts",
    "harvester-csi-driver": "charts",
    "rancher-monitoring-dashboards": "ob",
}


def core(v):
    return re.split(r"[+-]", v, maxsplit=1)[0]


def version_key(v):
    return tuple(int(x) if x.isdigit() else 0 for x in core(v).split("."))


def is_prerelease(v):
    return "-" in v.split("+", 1)[0]


def line(v):
    major = core(v).split(".")[0]
    return int(major) if major.isdigit() else None


def pick_versions(chart_dir):
    """Return {"latest": v, <line>: v, ...}, preferring stable versions."""
    versions = [d.name for d in chart_dir.iterdir() if d.is_dir()]
    stable = [v for v in versions if not is_prerelease(v)] or versions
    latest = max(stable, key=version_key)
    out = {"latest": latest}
    latest_line = line(latest)
    # Only charts versioned by Rancher line (1xx.y.z) have older lines.
    if latest_line is not None and latest_line >= 100:
        for ln in range(OLDEST_LINE, latest_line):
            in_line = [v for v in stable if line(v) == ln]
            if in_line:
                out[ln] = max(in_line, key=version_key)
    return out


def write_fixture(src, dest):
    chart = yaml.safe_load((src / "Chart.yaml").read_text())
    values_file = src / "values.yaml"
    values = yaml.safe_load(values_file.read_text()) if values_file.exists() else {}
    fixture = {
        "name": chart["name"],
        "version": chart["version"],
        "kubeVersion": chart.get("kubeVersion") or "",
        "annotations": chart.get("annotations") or {},
        "values": values or {},
    }
    dest.write_text(json.dumps(fixture, indent=1, sort_keys=True, default=str) + "\n")


def main():
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    repos = {"charts": pathlib.Path(sys.argv[1]) / "charts", "ob": pathlib.Path(sys.argv[2]) / "charts"}
    out_dir = pathlib.Path(__file__).resolve().parent.parent / "testdata" / "charts"
    out_dir.mkdir(parents=True, exist_ok=True)
    for old in out_dir.glob("*.json"):
        old.unlink()

    for name, repo in CHARTS.items():
        chart_dir = repos[repo] / name
        for key, version in pick_versions(chart_dir).items():
            fname = f"{name}.json" if key == "latest" else f"{name}@{key}.json"
            write_fixture(chart_dir / version, out_dir / fname)
            print(f"{fname}: {version}")


if __name__ == "__main__":
    main()
