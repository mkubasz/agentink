"""Opt-in smoke test: downloads ONE pinned model and runs it for real (CPU).

    ENCODER_SMOKE=1 python scripts/smoke.py [model-id]

Default model: sdadas/polish-reranker-base-ranknet (about 500 MB). It uses the same loader, lock file and
HTTP app as the service, in-process, with a throw-away token. It needs the full requirements.txt
(torch). It is not part of the unit tests, which never download anything.
"""

from __future__ import annotations

import os
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from encoder_server.app import create_app  # noqa: E402
from encoder_server.backends import make_loader  # noqa: E402
from encoder_server.config import Settings  # noqa: E402
from fastapi.testclient import TestClient  # noqa: E402

if os.environ.get("ENCODER_SMOKE") != "1":
    sys.exit("refusing to download models: set ENCODER_SMOKE=1")

model = sys.argv[1] if len(sys.argv) > 1 else "sdadas/polish-reranker-base-ranknet"
cache = Path(os.environ.get("ENCODER_CACHE_DIR", "/tmp/encoder-smoke-cache"))
cache.mkdir(parents=True, exist_ok=True)
token = "smoke-" + "x" * 32
settings = Settings(
    lock_path=Path(__file__).resolve().parent.parent / "models.lock.json",
    cache_dir=cache,
    token=token,
    allow_no_auth=False,
    max_loaded=1,
    max_concurrency=1,
    offline=False,
)
settings.validate()
client = TestClient(create_app(settings, make_loader(cache, offline=False)))
headers = {"Authorization": f"Bearer {token}"}
kind = next(m["kind"] for m in client.get("/v1/models", headers=headers).json()["data"] if m["id"] == model)

started = time.monotonic()
if kind == "embedding":
    r = client.post("/v1/embeddings", headers=headers, json={"model": model, "input": ["Jak dożyć 100 lat?", "How to live to 100?"], "input_type": "query"})
    assert r.status_code == 200, r.text
    vectors = [d["embedding"] for d in r.json()["data"]]
    norm = sum(x * x for x in vectors[0]) ** 0.5
    assert abs(norm - 1) < 1e-3, norm
    print(f"ok embeddings dim={len(vectors[0])} norm={norm:.4f}")
else:
    docs = ["Trzeba zdrowo się odżywiać i uprawiać sport.", "Gdy trwała kampania politycy zapewniali, że rozprawią się z zakazem niedzielnego handlu."]
    q = "Jak dożyć 100 lat?" if "polish" in model else "What is the capital of China?"
    if "polish" not in model:
        docs = ["The capital of China is Beijing.", "Gravity is a force that attracts two bodies towards each other."]
    r = client.post("/v1/rerank", headers=headers, json={"model": model, "query": q, "documents": docs})
    assert r.status_code == 200, r.text
    results = r.json()["results"]
    assert results[0]["index"] == 0, results
    print("ok rerank", [(x["index"], round(x["relevance_score"], 4)) for x in results])
print(f"first call incl. download and load: {time.monotonic() - started:.1f}s")
