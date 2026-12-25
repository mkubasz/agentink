#!/usr/bin/env python3
"""FluidUI vs GPUI native-window benchmark (ADR 0048). /proc only, no code injection.

usage: bench.py name=path [name=path ...]   (env RUNS=5 IDLE=8 SETTLE=4)
Each fixture shows 200 rows in a native window and prints `first_render_ms=N` once.
Per run: first render (self-reported), then after SETTLE s: PSS/RSS/threads/processes of the
process tree, then CPU seconds consumed over IDLE s (idle CPU %). One warm-up run is dropped.
"""
import json, os, signal, statistics, subprocess, sys, time

RUNS = int(os.environ.get("RUNS", "5"))
IDLE = float(os.environ.get("IDLE", "8"))
SETTLE = float(os.environ.get("SETTLE", "4"))
HZ = os.sysconf("SC_CLK_TCK")


def children(pid):
    out = [pid]
    try:
        for t in os.listdir(f"/proc/{pid}/task"):
            with open(f"/proc/{pid}/task/{t}/children") as f:
                for c in f.read().split():
                    out += children(int(c))
    except OSError:
        pass
    return out


def kb(pid, key):
    try:
        with open(f"/proc/{pid}/smaps_rollup") as f:
            for line in f:
                if line.startswith(key + ":"):
                    return int(line.split()[1])
    except OSError:
        pass
    return 0


def cpu(pid):
    try:
        with open(f"/proc/{pid}/stat") as f:
            p = f.read().rsplit(")", 1)[1].split()
        return (int(p[11]) + int(p[12])) / HZ
    except OSError:
        return 0.0


def threads(pid):
    try:
        return len(os.listdir(f"/proc/{pid}/task"))
    except OSError:
        return 0


def one(path):
    proc = subprocess.Popen([path], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True, start_new_session=True)
    first = None
    t0 = time.time()
    while time.time() - t0 < 30:
        line = proc.stdout.readline()
        if line.startswith("first_render_ms="):
            first = int(line.split("=")[1])
            break
        if proc.poll() is not None:
            break
    if first is None:
        os.killpg(proc.pid, signal.SIGKILL)
        raise SystemExit(f"{path}: no first_render_ms line")
    time.sleep(SETTLE)
    tree = children(proc.pid)
    pss = sum(kb(p, "Pss") for p in tree) / 1024
    rss = sum(kb(p, "Rss") for p in tree) / 1024
    thr = sum(threads(p) for p in tree)
    c0 = sum(cpu(p) for p in tree)
    time.sleep(IDLE)
    c1 = sum(cpu(p) for p in children(proc.pid))
    os.killpg(proc.pid, signal.SIGTERM)
    try:
        proc.wait(5)
    except subprocess.TimeoutExpired:
        os.killpg(proc.pid, signal.SIGKILL)
    return dict(first_render_ms=first, pss_mb=round(pss, 1), rss_mb=round(rss, 1), threads=thr,
                processes=len(tree), idle_cpu_pct=round(100 * (c1 - c0) / IDLE, 2),
                binary_mb=round(os.path.getsize(path) / 1e6, 1))


def main():
    results = {}
    for spec in sys.argv[1:]:
        name, path = spec.split("=", 1)
        one(path)  # warm-up
        runs = [one(path) for _ in range(RUNS)]
        results[name] = {k: statistics.median(r[k] for r in runs) for k in runs[0]}
        results[name]["runs"] = runs
        print(name, {k: v for k, v in results[name].items() if k != "runs"}, flush=True)
    json.dump(results, open(os.environ.get("OUT", "results.json"), "w"), indent=1)


if __name__ == "__main__":
    main()
