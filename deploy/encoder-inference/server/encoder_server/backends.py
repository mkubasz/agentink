"""The only module that imports torch, sentence-transformers and huggingface_hub.

Everything is imported inside functions so the rest of the service, and its tests, never
need the ML stack. Revisions come from the lock file; remote code is never enabled.
"""

from __future__ import annotations

from pathlib import Path

from .registry import Backend, ModelSpec

_BATCH = 8


def _snapshot(spec: ModelSpec, cache_dir: Path, offline: bool) -> str:
    from huggingface_hub import snapshot_download

    return snapshot_download(
        repo_id=spec.id,
        revision=spec.revision,
        cache_dir=str(cache_dir),
        local_files_only=offline,
        allow_patterns=["*.json", "*.txt", "*.safetensors", "*.jinja", "*.md", "1_*/*", "2_*/*"],
    )


class _Embedding:
    def __init__(self, model: object, spec: ModelSpec) -> None:
        self._model = model
        self._spec = spec

    def embed(self, texts: list[str], *, is_query: bool) -> tuple[list[list[float]], int]:
        kwargs: dict[str, object] = {
            "normalize_embeddings": True,
            "convert_to_numpy": True,
            "show_progress_bar": False,
            "batch_size": _BATCH,
        }
        inputs = texts
        if is_query:
            if self._spec.query_prompt_name:
                kwargs["prompt_name"] = self._spec.query_prompt_name
            elif self._spec.query_prefix:
                inputs = [self._spec.query_prefix + t for t in texts]
        vectors = self._model.encode(inputs, **kwargs)  # type: ignore[attr-defined]
        encoded = self._model.tokenizer(inputs, truncation=True, max_length=self._spec.max_seq_length)  # type: ignore[attr-defined]
        tokens = sum(len(ids) for ids in encoded["input_ids"])
        return [[float(x) for x in row] for row in vectors], tokens


class _Rerank:
    def __init__(self, model: object, spec: ModelSpec, activation: object) -> None:
        self._model = model
        self._spec = spec
        self._activation = activation

    def score(self, query: str, documents: list[str]) -> tuple[list[float], int]:
        pairs = [(query, doc) for doc in documents]
        scores = self._model.predict(  # type: ignore[attr-defined]
            pairs,
            batch_size=_BATCH,
            activation_fn=self._activation,
            show_progress_bar=False,
            convert_to_numpy=True,
        )
        encoded = self._model.tokenizer(  # type: ignore[attr-defined]
            [query] * len(documents), documents, truncation=True, max_length=self._spec.max_seq_length
        )
        tokens = sum(len(ids) for ids in encoded["input_ids"])
        return [float(s) for s in scores], tokens


def make_loader(cache_dir: Path, offline: bool):  # noqa: ANN201 - returns a Loader
    def load(spec: ModelSpec) -> Backend:
        import torch
        from sentence_transformers import CrossEncoder, SentenceTransformer

        path = _snapshot(spec, cache_dir, offline)
        model_kwargs = {"dtype": torch.float32, "attn_implementation": "sdpa"}
        if spec.kind == "embedding":
            model = SentenceTransformer(
                path,
                device="cpu",
                trust_remote_code=False,
                model_kwargs=model_kwargs,
            )
            model.max_seq_length = spec.max_seq_length
            return _Embedding(model, spec)
        cross = CrossEncoder(
            path,
            device="cpu",
            max_length=spec.max_seq_length,
            trust_remote_code=False,
            model_kwargs=model_kwargs,
        )
        activation = torch.nn.Sigmoid() if spec.score_activation == "sigmoid" else torch.nn.Identity()
        return _Rerank(cross, spec, activation)

    return load


def download_all(specs: list[ModelSpec], cache_dir: Path) -> None:
    """One-time, network-using step (the download Job and the runbook call it)."""
    for spec in specs:
        _snapshot(spec, cache_dir, offline=False)
