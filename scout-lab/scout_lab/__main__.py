"""Module entrypoint for `python -m scout_lab` and `scout-lab` script."""

from scout_lab.cli import main

if __name__ == "__main__":
    raise SystemExit(main())
