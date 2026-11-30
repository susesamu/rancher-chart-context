#!/usr/bin/env python3
"""Refresh testdata/charts from a local rancher/charts clone.

For each chart in CHARTS, picks the latest *stable* version directory (a prerelease is a
version with "-" before any "+", e.g. 109.0.4-rc.1+up80.9.1; "+up0.15.8-alpha.1" is upstream
build metadata and still stable), and writes testdata/charts/<name>.json with:

    {"name", "version", "annotations", "values"}

JSON keeps the Go module free of a YAML dependency. Usage:

    python3 -I scripts/refresh-fixtures.py ../charts
"""
import json
import pathlib
import re
import sys

import yaml

CHARTS = [
    "rancher-monitoring",
    "rancher-monitoring-crd",
    "prometheus-federator",
    "rancher-logging",
    "longhorn",
    "neuvector",
    "rancher-backup",
    "fleet-crd",
    "harvester-csi-driver",
]


def version_key(v):
    core = re.split(r"[+-]", v, maxsplit=1)[0]
    return tuple(int(x) if x.isdigit() else 0 for x in core.split("."))


def is_prerelease(v):
    return "-" in v.split("+", 1)[0]


def latest_stable(chart_dir):
    versions = [d.name for d in chart_dir.iterdir() if d.is_dir()]
    stable = [v for v in versions if not is_prerelease(v)] or versions
    return max(stable, key=version_key)


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    repo = pathlib.Path(sys.argv[1]) / "charts"
    out_dir = pathlib.Path(__file__).resolve().parent.parent / "testdata" / "charts"
    out_dir.mkdir(parents=True, exist_ok=True)

    for name in CHARTS:
        version = latest_stable(repo / name)
        src = repo / name / version
        chart = yaml.safe_load((src / "Chart.yaml").read_text())
        values_file = src / "values.yaml"
        values = yaml.safe_load(values_file.read_text()) if values_file.exists() else {}
        fixture = {
            "name": chart["name"],
            "version": chart["version"],
            "annotations": chart.get("annotations") or {},
            "values": values or {},
        }
        (out_dir / f"{name}.json").write_text(json.dumps(fixture, indent=1, sort_keys=True, default=str) + "\n")
        print(f"{name}: {version}")


if __name__ == "__main__":
    main()
