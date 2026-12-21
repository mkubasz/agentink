"""Request/response contract, validation and auth, against fake models (no network, no torch)."""

from __future__ import annotations

import json

import pytest
from conftest import ROOT, SCHEMA
from jsonschema import Draft202012Validator

POL = "OPI-PIB/PolDense-150M"
POL_RR = "sdadas/polish-reranker-base-ranknet"
QWEN = "Qwen/Qwen3-Embedding-0.6B"
QWEN_RR = "Qwen/Qwen3-Reranker-0.6B"
VALIDATOR = Draft202012Validator(SCHEMA)


def conforms(doc: object) -> bool:
    return VALIDATOR.is_valid(doc)


def test_health_needs_no_token(client) -> None:
    assert client.get("/healthz/live").json() == {"status": "ok"}
    r = client.get("/healthz/ready")
    assert r.status_code == 200 and r.json()["status"] == "ok"


def test_models_lists_four_pinned_models_without_loading(client, auth, loads) -> None:
    body = client.get("/v1/models", headers=auth).json()
    ids = {m["id"] for m in body["data"]}
    assert ids == {POL, POL_RR, QWEN, QWEN_RR}
    assert all(len(m["revision"]) == 40 and not m["loaded"] for m in body["data"])
    assert loads == []


@pytest.mark.parametrize("path", ["/v1/models", "/v1/embeddings", "/v1/rerank"])
@pytest.mark.parametrize("header", [{}, {"Authorization": "Bearer wrong"}, {"Authorization": "Basic abc"}])
def test_v1_requires_the_bearer_token(client, path, header) -> None:
    r = client.request("GET" if path == "/v1/models" else "POST", path, headers=header, json={})
    assert r.status_code == 401
    assert r.json()["error"]["code"] == "invalid_api_key"


def test_embeddings_single_string_matches_contract(client, auth) -> None:
    req = {"model": POL, "input": "Jak dożyć 100 lat?"}
    assert conforms(req)
    r = client.post("/v1/embeddings", json=req, headers=auth)
    assert r.status_code == 200
    body = r.json()
    assert conforms(body)
    assert body["object"] == "list" and body["model"] == POL
    assert [d["index"] for d in body["data"]] == [0]
    assert abs(sum(x * x for x in body["data"][0]["embedding"]) - 1) < 1e-6


def test_embeddings_batch_keeps_order_and_query_type(client, auth) -> None:
    req = {"model": QWEN, "input": ["a b", "c"], "input_type": "query"}
    assert conforms(req)
    body = client.post("/v1/embeddings", json=req, headers=auth).json()
    assert conforms(body)
    assert [d["index"] for d in body["data"]] == [0, 1]
    assert body["usage"] == {"prompt_tokens": 3, "total_tokens": 3}
    backend = client.app.state.registry._loaded[QWEN]
    assert backend.calls == [(["a b", "c"], True)]


def test_embeddings_default_is_document(client, auth) -> None:
    client.post("/v1/embeddings", json={"model": POL, "input": "x"}, headers=auth)
    assert client.app.state.registry._loaded[POL].calls[0][1] is False


def test_rerank_sorts_descending_and_applies_top_n(client, auth) -> None:
    req = {"model": POL_RR, "query": "capital of china", "documents": ["gravity", "the capital of china", "china"], "top_n": 2}
    assert conforms(req)
    body = client.post("/v1/rerank", json=req, headers=auth).json()
    assert conforms(body)
    assert [r["index"] for r in body["results"]] == [1, 2]
    assert "document" not in body["results"][0]


def test_rerank_can_return_documents(client, auth) -> None:
    req = {"model": QWEN_RR, "query": "x", "documents": ["x y", "z"], "return_documents": True}
    body = client.post("/v1/rerank", json=req, headers=auth).json()
    assert conforms(body)
    assert body["results"][0]["document"] == "x y"


def test_rerank_ties_keep_input_order(client, auth) -> None:
    body = client.post("/v1/rerank", json={"model": POL_RR, "query": "q", "documents": ["a", "b", "c"]}, headers=auth).json()
    assert [r["index"] for r in body["results"]] == [0, 1, 2]


@pytest.mark.parametrize(
    "path,body",
    [
        ("/v1/embeddings", {"model": POL, "input": []}),
        ("/v1/embeddings", {"model": POL, "input": ""}),
        ("/v1/embeddings", {"model": POL, "input": ["x"] * 65}),
        ("/v1/embeddings", {"model": POL, "input": "x" * 32001}),
        ("/v1/embeddings", {"model": POL, "input": "x", "dimensions": 8}),
        ("/v1/embeddings", {"model": POL, "input": "x", "encoding_format": "base64"}),
        ("/v1/embeddings", {"model": POL, "input": "x", "input_type": "other"}),
        ("/v1/embeddings", {"input": "x"}),
        ("/v1/embeddings", {"model": POL, "input": 5}),
        ("/v1/rerank", {"model": POL_RR, "query": "q", "documents": []}),
        ("/v1/rerank", {"model": POL_RR, "query": "q", "documents": ["a"], "top_n": 0}),
        ("/v1/rerank", {"model": POL_RR, "query": "", "documents": ["a"]}),
        ("/v1/rerank", {"model": POL_RR, "documents": ["a"]}),
        ("/v1/rerank", {"model": POL_RR, "query": "q", "documents": ["a"] * 257}),
    ],
)
def test_invalid_bodies_are_400_and_never_echo_input(client, auth, path, body) -> None:
    r = client.post(path, json=body, headers=auth)
    assert r.status_code == 400
    assert r.json()["error"]["code"] == "invalid_request"
    assert "xxxx" not in r.text


def test_not_json_is_400(client, auth) -> None:
    r = client.post("/v1/embeddings", content=b"{nope", headers={**auth, "Content-Type": "application/json"})
    assert r.status_code == 400 and r.json()["error"]["code"] == "invalid_json"


def test_unknown_model_is_404_and_nothing_loads(client, auth, loads) -> None:
    r = client.post("/v1/embeddings", json={"model": "evil/model", "input": "x"}, headers=auth)
    assert r.status_code == 404 and r.json()["error"]["code"] == "model_not_found"
    assert loads == []


def test_wrong_kind_is_400(client, auth) -> None:
    r = client.post("/v1/embeddings", json={"model": POL_RR, "input": "x"}, headers=auth)
    assert r.status_code == 400 and r.json()["error"]["code"] == "wrong_model_kind"
    r = client.post("/v1/rerank", json={"model": POL, "query": "q", "documents": ["a"]}, headers=auth)
    assert r.status_code == 400


def test_oversized_body_is_413(make_client, auth) -> None:
    c = make_client(max_body_bytes=200)
    r = c.post("/v1/embeddings", json={"model": POL, "input": "x" * 500}, headers=auth)
    assert r.status_code == 413


def test_load_failure_is_503_for_that_model_only(make_client, auth) -> None:
    c = make_client(fail_qwen_reranker=True)
    r = c.post("/v1/rerank", json={"model": QWEN_RR, "query": "q", "documents": ["a"]}, headers=auth)
    assert r.status_code == 503 and r.json()["error"]["code"] == "model_unavailable"
    assert c.post("/v1/embeddings", json={"model": POL, "input": "x"}, headers=auth).status_code == 200


def test_models_load_lazily_once_and_evict_least_recently_used(make_client, auth, loads) -> None:
    c = make_client(max_loaded=2)
    for model in (POL, QWEN, POL, POL, QWEN):
        assert c.post("/v1/embeddings", json={"model": model, "input": "x"}, headers=auth).status_code == 200
    assert loads == [POL, QWEN]
    c.post("/v1/rerank", json={"model": POL_RR, "query": "q", "documents": ["a"]}, headers=auth)  # evicts POL
    c.post("/v1/embeddings", json={"model": POL, "input": "x"}, headers=auth)
    assert loads == [POL, QWEN, POL_RR, POL]


def test_error_body_has_openai_shape(client, auth) -> None:
    err = client.post("/v1/embeddings", json={}, headers=auth).json()["error"]
    assert set(err) == {"message", "type", "code"}


def test_contract_examples_are_accepted_or_rejected_by_the_same_schema() -> None:
    base = ROOT / "contracts" / "examples" / "inference"
    for path in base.glob("*.json"):
        assert conforms(json.loads(path.read_text())), path.name
    for path in (base / "invalid").glob("*.json"):
        assert not conforms(json.loads(path.read_text())), path.name
