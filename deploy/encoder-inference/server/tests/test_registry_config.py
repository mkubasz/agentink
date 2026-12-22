from __future__ import annotations

import json
from pathlib import Path

import pytest
from encoder_server.config import ConfigError, from_env
from encoder_server.registry import LockError, load_lock

LOCK = Path(__file__).resolve().parent.parent / "models.lock.json"


def test_real_lock_is_valid_pinned_and_has_no_remote_code() -> None:
    specs = load_lock(LOCK)
    assert len(specs) == 4
    assert {s.license for s in specs.values()} == {"gemma", "apache-2.0"}
    assert all("trust_remote_code" not in e for e in json.loads(LOCK.read_text())["models"])


def test_server_source_never_enables_remote_code() -> None:
    for path in (LOCK.parent / "encoder_server").glob("*.py"):
        assert "trust_remote_code=True" not in path.read_text(), path.name


@pytest.mark.parametrize(
    "mutate",
    [
        lambda m: m.update(revision="main"),
        lambda m: m.update(revision="ABCDEF" * 6 + "abcd"),
        lambda m: m.update(trust_remote_code=True),
        lambda m: m.update(kind="chat"),
        lambda m: m.update(id="no-owner"),
        lambda m: m.pop("license"),
        lambda m: m.update(max_seq_length=10**6),
        lambda m: m.update(score_activation="softmax"),
    ],
)
def test_lock_rejects_unsafe_entries(tmp_path, mutate) -> None:
    raw = json.loads(LOCK.read_text())
    mutate(raw["models"][0])
    path = tmp_path / "lock.json"
    path.write_text(json.dumps(raw))
    with pytest.raises(LockError):
        load_lock(path)


def test_lock_rejects_duplicates(tmp_path) -> None:
    raw = json.loads(LOCK.read_text())
    raw["models"].append(raw["models"][0])
    path = tmp_path / "lock.json"
    path.write_text(json.dumps(raw))
    with pytest.raises(LockError):
        load_lock(path)


def test_config_refuses_to_start_without_a_token() -> None:
    with pytest.raises(ConfigError):
        from_env({"ENCODER_LOCK": str(LOCK)})


def test_config_refuses_short_token_and_bad_limits(tmp_path) -> None:
    with pytest.raises(ConfigError):
        from_env({"ENCODER_LOCK": str(LOCK), "ENCODER_TOKEN": "short"})
    with pytest.raises(ConfigError):
        from_env({"ENCODER_LOCK": str(LOCK), "ENCODER_TOKEN": "x" * 32, "ENCODER_MAX_LOADED": "9"})
    with pytest.raises(ConfigError):
        from_env({"ENCODER_LOCK": str(LOCK), "ENCODER_TOKEN": "x" * 32, "ENCODER_MAX_LOADED": "two"})


def test_config_reads_token_file_and_strips_newline(tmp_path) -> None:
    token = tmp_path / "token"
    token.write_text("a" * 32 + "\n")
    s = from_env({"ENCODER_LOCK": str(LOCK), "ENCODER_TOKEN_FILE": str(token)})
    assert s.token == "a" * 32 and s.max_loaded == 2


def test_config_missing_token_file_is_a_config_error(tmp_path) -> None:
    with pytest.raises(ConfigError):
        from_env({"ENCODER_LOCK": str(LOCK), "ENCODER_TOKEN_FILE": str(tmp_path / "nope")})
