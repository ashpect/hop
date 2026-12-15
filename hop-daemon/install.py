#!/usr/bin/env python3
"""Standalone launcher for the hop onboarding wizard — equivalent to `hop init`.

Use this to run setup WITHOUT installing the package (e.g. straight from a
checkout): `python3 install.py`. If you installed the CLI (`pipx install .`),
just run `hop init` instead. The actual wizard lives in daemon/onboard.py and
the command dispatch in daemon/cli.py.
"""

from daemon.cli import main

if __name__ == "__main__":
    raise SystemExit(main(["init"]))
