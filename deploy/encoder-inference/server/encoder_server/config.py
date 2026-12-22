"""Environment resolution and boot-time validation. Loud errors, never a half-open server."""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path

MIN_TOKEN_LENGTH = 24


class ConfigError(Exception):
    """Raised at startup when the environment cannot yield a safe configuration."""


@dataclass(frozen=True)
class Settings:
    lock_path: Path
    cache_dir: Path
    token: str | None
    allow_no_auth: bool
    max_loaded: int
    max_concurrency: int
    offline: bool
    max_body_bytes: int = 1024 * 1024
    max_inputs: int = 64
    max_documents: int = 256
    max_text_chars: int = 32000

    def validate(self) -> None:
        if self.token is None and not self.allow_no_auth:
            raise ConfigError("set ENCODER_TOKEN_FILE or ENCODER_TOKEN (ENCODER_ALLOW_NO_AUTH=1 is for tests only)")
        if self.token is not None and len(self.token) < MIN_TOKEN_LENGTH:
            raise ConfigError(f"the bearer token must be at least {MIN_TOKEN_LENGTH} characters")
        if not 1 <= self.max_loaded <= 4:
            raise ConfigError("ENCODER_MAX_LOADED must be between 1 and 4")
        if not 1 <= self.max_concurrency <= 8:
            raise ConfigError("ENCODER_MAX_CONCURRENCY must be between 1 and 8")
        if not self.lock_path.is_file():
            raise ConfigError(f"lock file not found: {self.lock_path}")


def _int(env: dict[str, str], key: str, default: int) -> int:
    raw = env.get(key)
    if raw is None or raw == "":
        return default
    try:
        return int(raw)
    except ValueError as exc:
        raise ConfigError(f"{key} must be an integer") from exc


def from_env(env: dict[str, str] | None = None) -> Settings:
    env = dict(os.environ) if env is None else env
    token: str | None = None
    token_file = env.get("ENCODER_TOKEN_FILE")
    if token_file:
        try:
            token = Path(token_file).read_text(encoding="utf-8").strip()
        except OSError as exc:
            raise ConfigError(f"cannot read ENCODER_TOKEN_FILE: {exc.strerror}") from exc
    elif env.get("ENCODER_TOKEN"):
        token = env["ENCODER_TOKEN"].strip()
    package_dir = Path(__file__).resolve().parent.parent
    settings = Settings(
        lock_path=Path(env.get("ENCODER_LOCK", str(package_dir / "models.lock.json"))),
        cache_dir=Path(env.get("ENCODER_CACHE_DIR", "/models")),
        token=token or None,
        allow_no_auth=env.get("ENCODER_ALLOW_NO_AUTH") == "1",
        max_loaded=_int(env, "ENCODER_MAX_LOADED", 2),
        max_concurrency=_int(env, "ENCODER_MAX_CONCURRENCY", 1),
        offline=env.get("HF_HUB_OFFLINE") == "1",
    )
    settings.validate()
    return settings
