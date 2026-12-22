from __future__ import annotations

import hashlib
import json
from pathlib import Path

import pytest
from encoder_server.app import create_app
from encoder_server.config import Settings
from encoder_server.registry import ModelSpec
from fastapi.testclient import TestClient

TOKEN = "t" * 32
LOCK = Path(__file__).resolve().parent.parent / "models.lock.json"
ROOT = Path(__file__).resolve().parents[4]
SCHEMA = json.loads((ROOT / "contracts" / "inference.schema.json").read_text(encoding="utf-8"))


class FakeEmbedding:
    """Deterministic 4-d vectors derived from the text hash; records how it was called."""

    def __init__(self) -> None:
        self.calls: list[tuple[list[str], bool]] = []

    def embed(self, texts: list[str], *, is_query: bool) -> tuple[list[list[float]], int]:
        self.calls.append((texts, is_query))
        out = []
        for t in texts:
            h = hashlib.sha256(t.encode()).digest()
            v = [h[i] / 255 - 0.5 for i in range(4)]
            norm = sum(x * x for x in v) ** 0.5
            out.append([x / norm for x in v])
        return out, sum(len(t.split()) for t in texts)


class FakeRerank:
    """Scores by the number of query words contained in the document."""

    def score(self, query: str, documents: list[str]) -> tuple[list[float], int]:
        words = set(query.lower().split())
        return [float(len(words & set(d.lower().split()))) for d in documents], len(documents)


@pytest.fixture
def loads() -> list[str]:
    return []


@pytest.fixture
def make_client(tmp_path: Path, loads: list[str]):
    def build(**over: object) -> TestClient:
        def loader(spec: ModelSpec):  # noqa: ANN202
            loads.append(spec.id)
            if spec.id == "Qwen/Qwen3-Reranker-0.6B" and over.get("fail_qwen_reranker"):
                raise OSError("not in cache")
            return FakeEmbedding() if spec.kind == "embedding" else FakeRerank()

        settings = Settings(
            lock_path=LOCK,
            cache_dir=tmp_path,
            token=over.get("token", TOKEN),  # type: ignore[arg-type]
            allow_no_auth=False,
            max_loaded=int(over.get("max_loaded", 2)),  # type: ignore[arg-type]
            max_concurrency=1,
            offline=True,
            max_body_bytes=int(over.get("max_body_bytes", 1024 * 1024)),  # type: ignore[arg-type]
        )
        return TestClient(create_app(settings, loader))

    return build


@pytest.fixture
def client(make_client) -> TestClient:
    return make_client()


@pytest.fixture
def auth() -> dict[str, str]:
    return {"Authorization": f"Bearer {TOKEN}"}
