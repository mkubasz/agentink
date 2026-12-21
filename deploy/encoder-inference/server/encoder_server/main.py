"""Process entry points: the ASGI factory and the one-time download."""

from __future__ import annotations

import logging
import sys

from fastapi import FastAPI

from .app import create_app
from .backends import download_all, make_loader
from .config import ConfigError, from_env
from .registry import load_lock

logging.basicConfig(level=logging.INFO, format='{"ts":"%(asctime)s","lvl":"%(levelname)s","log":"%(name)s","msg":"%(message)s"}')


def create() -> FastAPI:
    """uvicorn --factory encoder_server.main:create"""
    try:
        settings = from_env()
    except ConfigError as exc:
        sys.exit(f"encoder-server: configuration error: {exc}")
    return create_app(settings, make_loader(settings.cache_dir, settings.offline))


def download() -> None:
    """python -m encoder_server.main download [model-id ...]: fetch pinned revisions into the cache (needs network)."""
    try:
        settings = from_env()
    except ConfigError as exc:
        sys.exit(f"encoder-server: configuration error: {exc}")
    specs = load_lock(settings.lock_path)
    wanted = sys.argv[2:] or list(specs)
    unknown = [m for m in wanted if m not in specs]
    if unknown:
        sys.exit(f"encoder-server: not in the lock file: {unknown}")
    chosen = [specs[m] for m in wanted]
    for spec in chosen:
        logging.getLogger("encoder.download").info("downloading %s@%s license=%s", spec.id, spec.revision, spec.license)
    download_all(chosen, settings.cache_dir)


if __name__ == "__main__":
    if len(sys.argv) > 1 and sys.argv[1] == "download":
        download()
    else:
        sys.exit("usage: python -m encoder_server.main download [model-id ...]")
