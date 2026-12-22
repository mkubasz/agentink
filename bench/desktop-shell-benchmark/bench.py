#!/usr/bin/env python3
"""Desktop-shell benchmark: startup, settle, idle memory/CPU, shutdown.

Usage: bench.py NAME=/path/to/binary [...]   (each binary has agentink-service next to it)
Env:   RUNS (default 7), IDLE (seconds, default 10), DISPLAY must be set.
Everything is measured from /proc; no code is injected into the apps.
"""
import json, os, signal, statistics, subprocess, sys, time

RUNS = int(os.environ.get("RUNS", "7"))
IDLE = float(os.environ.get("IDLE", "10"))
TICK = os.sysconf("SC_CLK_TCK")
POLL = 0.02


def children_map():
    kids = {}
    for p in os.listdir("/proc"):
        if not p.isdigit():
            continue
        try:
            with open(f"/proc/{p}/stat") as f:
                s = f.read()
            ppid = int(s[s.rindex(")") + 2:].split()[1])
        except (OSError, ValueError):
            continue
        kids.setdefault(ppid, []).append(int(p))
    return kids


def tree(root):
    kids, out, todo = children_map(), [], [root]
    while todo:
        p = todo.pop()
        out.append(p)
        todo.extend(kids.get(p, []))
    return out


def comm(pid):
    try:
        with open(f"/proc/{pid}/cmdline", "rb") as f:
            return os.path.basename(f.read().split(b"\0")[0].decode(errors="replace"))
    except OSError:
        return ""


def cpu_ticks(pids):
    t = 0
    for p in pids:
        try:
            with open(f"/proc/{p}/stat") as f:
                s = f.read()
            x = s[s.rindex(")") + 2:].split()
            t += int(x[11]) + int(x[12])
        except (OSError, ValueError):
            pass
    return t


def smaps(pid, key):
    try:
        with open(f"/proc/{pid}/smaps_rollup") as f:
            for line in f:
                if line.startswith(key + ":"):
                    return int(line.split()[1])
    except OSError:
        pass
    return 0


def threads(pid):
    try:
        return len(os.listdir(f"/proc/{pid}/task"))
    except OSError:
        return 0


def inode_ports():
    res = {}
    for fn in ("/proc/net/tcp", "/proc/net/tcp6"):
        try:
            with open(fn) as f:
                next(f)
                for line in f:
                    c = line.split()
                    res[c[9]] = (c[3], int(c[1].rsplit(":", 1)[1], 16))
        except OSError:
            pass
    return res


def sock_inodes(pid):
    out = set()
    try:
        for fd in os.listdir(f"/proc/{pid}/fd"):
            try:
                t = os.readlink(f"/proc/{pid}/fd/{fd}")
            except OSError:
                continue
            if t.startswith("socket:["):
                out.add(t[8:-1])
    except OSError:
        pass
    return out


def is_zombie(p):
    try:
        with open(f"/proc/{p}/stat") as f:
            s = f.read()
        return s[s.rindex(")") + 2] == "Z"
    except OSError:
        return True


def run_once(binary):
    d = os.path.dirname(binary)
    t0 = time.monotonic()
    proc = subprocess.Popen(
        [binary, "--preview"], cwd=d, start_new_session=True,
        stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
        env={**os.environ, "GDK_BACKEND": "x11", "NO_AT_BRIDGE": "1"})
    r = {}
    port = None
    deadline = t0 + 40
    while time.monotonic() < deadline and "t_conn" not in r:
        if proc.poll() is not None:
            r["error"] = "exited"
            return r, proc
        now = time.monotonic() - t0
        pids = tree(proc.pid)
        ports = inode_ports()
        if port is None:
            for p in pids:
                if comm(p) == "agentink-service":
                    for ino in sock_inodes(p):
                        st = ports.get(ino)
                        if st and st[0] == "0A":  # LISTEN
                            port = st[1]
                            r["t_hub"] = now
                            break
        elif any(st == "01" and lp == port for st, lp in ports.values()):
            r["t_conn"] = now
        time.sleep(POLL)
    if "t_conn" not in r:
        r["error"] = "no webview connection"
        return r, proc
    last, lt = cpu_ticks(tree(proc.pid)), time.monotonic()
    while time.monotonic() - t0 < 60:
        time.sleep(0.25)
        cur, now = cpu_ticks(tree(proc.pid)), time.monotonic()
        if now - lt >= 1.0:
            if (cur - last) / TICK < 0.05:
                r["t_settled"] = now - t0
                break
            last, lt = cur, now
    pids = tree(proc.pid)
    shell = [p for p in pids if comm(p) != "agentink-service"]
    c0, w0 = cpu_ticks(shell), time.monotonic()
    time.sleep(IDLE)
    pids = tree(proc.pid)
    shell = [p for p in pids if comm(p) != "agentink-service"]
    hub = [p for p in pids if comm(p) == "agentink-service"]
    r["idle_cpu_pct"] = 100 * (cpu_ticks(shell) - c0) / TICK / (time.monotonic() - w0)
    r["pss_mb"] = sum(smaps(p, "Pss") for p in shell) / 1024
    r["rss_mb"] = sum(smaps(p, "Rss") for p in shell) / 1024
    r["hub_pss_mb"] = sum(smaps(p, "Pss") for p in hub) / 1024
    r["procs"] = len(shell)
    r["threads"] = sum(threads(p) for p in shell)
    return r, proc


def shutdown(proc, r):
    """SIGTERM the shell; time until it exits, then count survivors after 3 s."""
    pids = tree(proc.pid)
    t = time.monotonic()
    try:
        os.kill(proc.pid, signal.SIGTERM)
    except ProcessLookupError:
        pass
    try:
        proc.wait(timeout=20)
        r["t_exit"] = time.monotonic() - t
    except subprocess.TimeoutExpired:
        r["t_exit"] = None
    time.sleep(3)
    r["orphans"] = sum(1 for p in pids if p != proc.pid and os.path.exists(f"/proc/{p}") and not is_zombie(p))
    try:
        os.killpg(proc.pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    proc.wait()


def med(xs):
    xs = [x for x in xs if x is not None]
    return [round(statistics.median(xs), 3), round(min(xs), 3), round(max(xs), 3)] if xs else None


def main():
    out = {}
    for spec in sys.argv[1:]:
        name, binary = spec.split("=", 1)
        runs = []
        for i in range(RUNS + 1):
            r, proc = run_once(binary)
            shutdown(proc, r)
            tag = "warm-up" if i == 0 else f"run {i}"
            print(f"{name} {tag}: " + json.dumps({k: (round(v, 3) if isinstance(v, float) else v) for k, v in r.items()}), flush=True)
            if i > 0:
                runs.append(r)
            time.sleep(1.0)
        ok = [r for r in runs if "error" not in r]
        out[name] = {"ok": len(ok), "runs": len(runs), "size_mb": round(os.path.getsize(binary) / 1048576, 2)}
        for k in ("t_hub", "t_conn", "t_settled", "idle_cpu_pct", "pss_mb", "rss_mb",
                  "hub_pss_mb", "procs", "threads", "t_exit", "orphans"):
            out[name][k] = med([r.get(k) for r in ok])
    print("\nSUMMARY [median, min, max]")
    print(json.dumps(out, indent=1))
    with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "results.json"), "w") as f:
        json.dump(out, f, indent=1)


main()
