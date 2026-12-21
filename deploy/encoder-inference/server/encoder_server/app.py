"""HTTP surface: OpenAI-compatible embeddings, Jina/Cohere-style rerank, health, model list."""

from __future__ import annotations

import hmac
import json
import logging
import os
import threading
import time
from collections.abc import AsyncIterator
from pathlib import Path
from typing import Annotated, Any

from fastapi import FastAPI, Request
from fastapi.concurrency import run_in_threadpool
from fastapi.exceptions import RequestValidationError
from fastapi.responses import JSONResponse
from pydantic import BaseModel, ConfigDict, Field, ValidationError

from .config import Settings
from .registry import (
    Loader,
    ModelLoadError,
    Registry,
    UnknownModel,
    WrongKind,
    load_lock,
)

log = logging.getLogger("encoder.http")

Text = Annotated[str, Field(min_length=1, max_length=32000)]
ModelName = Annotated[str, Field(min_length=1, max_length=128)]


class APIError(Exception):
    def __init__(self, status: int, code: str, message: str, kind: str = "invalid_request_error") -> None:
        super().__init__(message)
        self.status, self.code, self.message, self.kind = status, code, message, kind


class EmbeddingsRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    model: ModelName
    input: Text | Annotated[list[Text], Field(min_length=1, max_length=64)]
    input_type: Annotated[str, Field(pattern="^(query|document)$")] = "document"
    encoding_format: Annotated[str, Field(pattern="^float$")] = "float"


class RerankRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")
    model: ModelName
    query: Text
    documents: Annotated[list[Text], Field(min_length=1, max_length=256)]
    top_n: Annotated[int, Field(ge=1, le=256)] | None = None
    return_documents: bool = False


def _error(status: int, code: str, message: str, kind: str = "invalid_request_error") -> JSONResponse:
    return JSONResponse(status_code=status, content={"error": {"message": message, "type": kind, "code": code}})


def create_app(settings: Settings, loader: Loader) -> FastAPI:
    registry = Registry(load_lock(settings.lock_path), loader, settings.max_loaded)
    slots = threading.BoundedSemaphore(settings.max_concurrency)
    app = FastAPI(title="AgentInk encoder inference", docs_url=None, redoc_url=None, openapi_url=None)
    app.state.registry = registry

    @app.middleware("http")
    async def access_log(request: Request, call_next):  # noqa: ANN001, ANN202
        started = time.monotonic()
        response = await call_next(request)
        route = request.scope.get("route")
        path = getattr(route, "path", "unmatched")
        log.info("%s %s %d %.0fms", request.method, path, response.status_code, (time.monotonic() - started) * 1000)
        return response

    @app.exception_handler(APIError)
    async def _api_error(_: Request, exc: APIError) -> JSONResponse:
        return _error(exc.status, exc.code, exc.message, exc.kind)

    @app.exception_handler(RequestValidationError)
    async def _validation(_: Request, exc: RequestValidationError) -> JSONResponse:
        return _error(400, "invalid_request", "invalid request")

    def authenticate(request: Request) -> None:
        if settings.token is None:
            return
        header = request.headers.get("authorization", "")
        scheme, _, supplied = header.partition(" ")
        if scheme.lower() != "bearer" or not hmac.compare_digest(supplied.encode(), settings.token.encode()):
            raise APIError(401, "invalid_api_key", "missing or invalid bearer token", "authentication_error")

    async def read_json(request: Request) -> Any:
        declared = request.headers.get("content-length")
        if declared and declared.isdigit() and int(declared) > settings.max_body_bytes:
            raise APIError(413, "payload_too_large", "request body too large")
        chunks: list[bytes] = []
        size = 0
        stream: AsyncIterator[bytes] = request.stream()
        async for chunk in stream:
            size += len(chunk)
            if size > settings.max_body_bytes:
                raise APIError(413, "payload_too_large", "request body too large")
            chunks.append(chunk)
        try:
            return json.loads(b"".join(chunks))
        except (ValueError, UnicodeDecodeError):
            raise APIError(400, "invalid_json", "body is not valid JSON") from None

    def parse[T: BaseModel](model: type[T], body: Any) -> T:
        try:
            return model.model_validate(body)
        except ValidationError:
            # Field names only; never echo the input back (it may be private text).
            raise APIError(400, "invalid_request", "request does not match the schema") from None

    def resolve(model_id: str, kind: str):  # noqa: ANN202
        try:
            return registry.get(model_id, kind)  # type: ignore[arg-type]
        except UnknownModel:
            raise APIError(404, "model_not_found", f"unknown model {model_id}") from None
        except WrongKind as exc:
            raise APIError(400, "wrong_model_kind", str(exc)) from None
        except ModelLoadError as exc:
            log.error("%s", exc)
            raise APIError(503, "model_unavailable", str(exc), "server_error") from None

    def limited(fn):  # noqa: ANN001, ANN202
        with slots:  # bounds concurrent CPU inference
            return fn()

    @app.get("/healthz/live")
    async def live() -> dict[str, str]:
        return {"status": "ok"}

    @app.get("/healthz/ready")
    async def ready() -> Any:
        checks = {
            "lock": settings.lock_path.is_file(),
            "cache": os.access(Path(settings.cache_dir), os.R_OK) if settings.cache_dir.exists() else settings.offline is False,
        }
        ok = all(checks.values())
        return JSONResponse(status_code=200 if ok else 503, content={"status": "ok" if ok else "unavailable", "checks": checks})

    @app.get("/v1/models")
    async def models(request: Request) -> dict[str, Any]:
        authenticate(request)
        return {
            "object": "list",
            "data": [
                {
                    "id": s.id,
                    "object": "model",
                    "owned_by": s.id.split("/")[0],
                    "kind": s.kind,
                    "license": s.license,
                    "revision": s.revision,
                    "loaded": registry.is_loaded(s.id),
                }
                for s in registry.specs
            ],
        }

    @app.post("/v1/embeddings")
    async def embeddings(request: Request) -> dict[str, Any]:
        authenticate(request)
        req = parse(EmbeddingsRequest, await read_json(request))
        spec, backend = await run_in_threadpool(resolve, req.model, "embedding")
        texts = [req.input] if isinstance(req.input, str) else list(req.input)
        is_query = req.input_type == "query"
        vectors, tokens = await run_in_threadpool(lambda: limited(lambda: backend.embed(texts, is_query=is_query)))
        return {
            "object": "list",
            "model": spec.id,
            "data": [{"object": "embedding", "index": i, "embedding": v} for i, v in enumerate(vectors)],
            "usage": {"prompt_tokens": tokens, "total_tokens": tokens},
        }

    @app.post("/v1/rerank")
    async def rerank(request: Request) -> dict[str, Any]:
        authenticate(request)
        req = parse(RerankRequest, await read_json(request))
        spec, backend = await run_in_threadpool(resolve, req.model, "rerank")
        scores, tokens = await run_in_threadpool(lambda: limited(lambda: backend.score(req.query, req.documents)))
        order = sorted(range(len(scores)), key=lambda i: (-scores[i], i))
        if req.top_n is not None:
            order = order[: req.top_n]
        results = []
        for i in order:
            item: dict[str, Any] = {"index": i, "relevance_score": scores[i]}
            if req.return_documents:
                item["document"] = req.documents[i]
            results.append(item)
        return {"model": spec.id, "results": results, "usage": {"prompt_tokens": tokens, "total_tokens": tokens}}

    return app
