"""The lock file and the lazy, bounded model registry. Pure Python, no ML imports."""

from __future__ import annotations

import json
import logging
import re
import threading
from collections import OrderedDict
from collections.abc import Callable
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, Protocol

log = logging.getLogger("encoder.registry")

Kind = Literal["embedding", "rerank"]
_SHA = re.compile(r"^[0-9a-f]{40}$")
_ID = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$")
_ALLOWED_KEYS = {
    "id", "revision", "kind", "license", "license_note", "language", "max_seq_length",
    "query_prefix", "query_prompt_name", "score_activation", "note", "source",
}


class LockError(Exception):
    """The lock file is not a valid pinned model list."""


class UnknownModel(Exception):
    pass


class WrongKind(Exception):
    def __init__(self, model_id: str, have: str, want: str) -> None:
        super().__init__(f"model {model_id} is a {have} model, not a {want} model")


class ModelLoadError(Exception):
    pass


@dataclass(frozen=True)
class ModelSpec:
    id: str
    revision: str
    kind: Kind
    license: str
    language: str
    max_seq_length: int
    query_prefix: str = ""
    query_prompt_name: str | None = None
    score_activation: Literal["identity", "sigmoid"] = "identity"
    source: str = ""


class EmbeddingBackend(Protocol):
    def embed(self, texts: list[str], *, is_query: bool) -> tuple[list[list[float]], int]:
        """Return L2-normalised vectors and the number of prompt tokens."""


class RerankBackend(Protocol):
    def score(self, query: str, documents: list[str]) -> tuple[list[float], int]:
        """Return one score per document, in input order, and the number of prompt tokens."""


Backend = EmbeddingBackend | RerankBackend
Loader = Callable[[ModelSpec], Backend]


def load_lock(path: Path) -> dict[str, ModelSpec]:
    try:
        raw = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as exc:
        raise LockError(f"cannot read lock file {path}: {exc}") from exc
    if raw.get("schema") != 1 or not isinstance(raw.get("models"), list) or not raw["models"]:
        raise LockError("lock file needs schema 1 and a non-empty models list")
    specs: dict[str, ModelSpec] = {}
    for entry in raw["models"]:
        unknown = set(entry) - _ALLOWED_KEYS
        if unknown:
            raise LockError(f"{entry.get('id')}: unsupported keys {sorted(unknown)} (trust_remote_code is never allowed)")
        model_id = entry.get("id", "")
        if not _ID.match(model_id):
            raise LockError(f"invalid model id {model_id!r}")
        if model_id in specs:
            raise LockError(f"duplicate model id {model_id}")
        if not _SHA.match(entry.get("revision", "")):
            raise LockError(f"{model_id}: revision must be a 40-character commit SHA")
        if entry.get("kind") not in ("embedding", "rerank"):
            raise LockError(f"{model_id}: kind must be embedding or rerank")
        if not entry.get("license"):
            raise LockError(f"{model_id}: license is required")
        seq = entry.get("max_seq_length")
        if not isinstance(seq, int) or not 16 <= seq <= 8192:
            raise LockError(f"{model_id}: max_seq_length must be an integer in 16..8192")
        activation = entry.get("score_activation", "identity")
        if activation not in ("identity", "sigmoid"):
            raise LockError(f"{model_id}: score_activation must be identity or sigmoid")
        specs[model_id] = ModelSpec(
            id=model_id,
            revision=entry["revision"],
            kind=entry["kind"],
            license=entry["license"],
            language=entry.get("language", ""),
            max_seq_length=seq,
            query_prefix=entry.get("query_prefix", ""),
            query_prompt_name=entry.get("query_prompt_name"),
            score_activation=activation,
            source=entry.get("source", ""),
        )
    return specs


class Registry:
    """Lazy loading with at most max_loaded models resident; least recently used leaves first."""

    def __init__(self, specs: dict[str, ModelSpec], loader: Loader, max_loaded: int) -> None:
        self._specs = specs
        self._loader = loader
        self._max = max_loaded
        self._loaded: OrderedDict[str, Backend] = OrderedDict()
        self._lock = threading.Lock()

    @property
    def specs(self) -> list[ModelSpec]:
        return list(self._specs.values())

    def is_loaded(self, model_id: str) -> bool:
        with self._lock:
            return model_id in self._loaded

    def spec(self, model_id: str) -> ModelSpec:
        try:
            return self._specs[model_id]
        except KeyError:
            raise UnknownModel(model_id) from None

    def get(self, model_id: str, kind: Kind) -> tuple[ModelSpec, Backend]:
        spec = self.spec(model_id)
        if spec.kind != kind:
            raise WrongKind(model_id, spec.kind, kind)
        with self._lock:
            backend = self._loaded.get(model_id)
            if backend is not None:
                self._loaded.move_to_end(model_id)
                return spec, backend
            log.info("loading model=%s revision=%s license=%s", spec.id, spec.revision, spec.license)
            try:
                backend = self._loader(spec)
            except Exception as exc:  # the loader wraps Hub, disk and ML errors; none may crash the process
                raise ModelLoadError(f"model {model_id} could not be loaded: {type(exc).__name__}") from exc
            self._loaded[model_id] = backend
            while len(self._loaded) > self._max:
                evicted, _ = self._loaded.popitem(last=False)
                log.info("evicted model=%s", evicted)
            return spec, backend
