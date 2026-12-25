#!/usr/bin/env python3
"""Improves one spec, then the judge's own prompt, through a running hub.

Without --send it only says what would be sent, to whom and in how many calls: no
model is asked. It never accepts a change; the owner does that in the panel.
"""

import argparse
import json
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

JUDGE = "ord-improve-judge"


class Refused(Exception):
    def __init__(self, status, text):
        super().__init__(text)
        self.status = status


class Hub:
    def __init__(self, url):
        self.url = url.rstrip("/")
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def ask(self, path, body=None):
        data = None if body is None else json.dumps(body).encode()
        request = urllib.request.Request(self.url + path, data=data, headers={"Content-Type": "application/json"})
        try:
            with self.opener.open(request, timeout=30) as answer:
                return json.load(answer)
        except urllib.error.HTTPError as err:
            text = err.read().decode(errors="replace").strip()
            try:
                text = json.loads(text)["error"]
            except (ValueError, KeyError, TypeError):
                pass
            raise Refused(err.code, str(text)) from None
        except urllib.error.URLError as err:
            raise Refused(0, f"no hub at {self.url}: {err.reason}") from None


def runs_for(args):
    spec = {"kind": "spec", "project": args.project, "spec_id": args.spec}
    return spec, {"kind": "prompt", "project": args.project, "order_id": JUDGE}


def tell_what_is_sent(hub, args):
    """Prints the plan. Returns what stands in its way, or nothing."""
    try:
        settings = hub.ask("/v1/improve/settings")
    except Refused as err:
        if err.status == 404:
            return "this hub is older than the improvement runs: start it again with this code"
        raise

    pair = next(s for s in settings["strategies"] if s["id"] == settings["strategy"])
    offered = {(m["provider"], m["model"]): m for m in settings["models"]}
    print(f"hub {hub.url}, strategy {settings['strategy']}")
    for role in ("writer", "judge"):
        model = offered.get((pair[role]["provider"], pair[role]["model"]), pair[role])
        print(f"  {role}: {model['model']}, the text goes to {model.get('company', '?')}")
        if not model.get("available"):
            return f"{model['model']} is not there: {model.get('hint', 'the hub does not offer it')}"

    spec, judge = runs_for(args)
    about = hub.ask("/v1/improve/preview?" + urllib.parse.urlencode(spec))
    print(f"1. {args.spec}: {about.get('file', '')} in {about.get('folder', '')}")
    if about.get("problem"):
        return about["problem"]
    beside = f" and {about['extra_file']}" if about.get("extra_file") else ""
    print(f"   sent: the spec{beside}, {about['cases']} of your decisions ({about['left_out']} left out for size,"
          f" {about['held_back']} kept from the judge)")
    print(f"   calls: {about['calls']}, {about['max_calls']} at most")
    if not about["held_back"]:
        return "no decision is kept from the judge, so it cannot be checked"

    try:
        about = hub.ask("/v1/improve/preview?" + urllib.parse.urlencode(judge))
    except Refused as err:
        if err.status != 404:
            raise
        about = {"cases": about["cases"], "golden": 0, "calls": 5, "max_calls": 10}  # the first run makes this Order
    if about.get("problem"):
        return about["problem"]
    print("2. the judge's own prompt")
    print(f"   sent: the prompt, {about['cases']} of your decisions, {about['golden']} golden tests, and the questions kept from"
          " the judge without your answers")
    print(f"   calls: {about['calls']}, {about['max_calls']} at most")
    return ""


def finish(hub, request):
    run = hub.ask("/v1/improve/runs", request)["run"]
    path, step = "/v1/improve/runs/" + run["id"], ""
    try:
        while run["state"] == "running":
            if run.get("step") != step:
                step = run.get("step", "")
                print(f"   … {step}", flush=True)
            time.sleep(0.5)
            run = hub.ask(path)["run"]
    except KeyboardInterrupt:
        hub.ask(path + "/stop", {})
        raise
    return run


def line(text):
    return " ".join(text.split())


def show(run):
    print(f"   {run['state']} after {run['calls']} calls {run.get('error', '')}".rstrip())
    for when in ("before", "after"):
        score = run.get(when)
        if score:
            print(f"   {when}: {score['respected']} of {score['of']} respected, {score['not_applying']} do not apply,"
                  f" {score['no_answer']} without an answer")
    for p in run["proposals"]:
        print(f"   {p['n']}. {line(p['new_text'])[:160]}\n      why: {line(p['why'])}")
    for p in run["dropped"]:
        print(f"   dropped: {line(p['new_text'])[:100]}\n      because {line(p['dropped'])}")


def spec_problem(run):
    if run["state"] != "waiting" or not run["proposals"]:
        return "the run on the spec did not end with proposals"
    if not all(p["why"].strip() for p in run["proposals"]):
        return "a proposal has no reason"
    return "" if run.get("before") and run.get("after") else "a count is missing"


def judge_problem(run):
    check = run.get("held_back_check")
    if run["state"] not in ("waiting", "closed") or not check or check.get("before") is None:
        return "the judge was not checked on the decisions kept from it"
    after = "" if check.get("after") is None else f", with the proposed changes {check['after']}"
    print(f"   the judge named {check['before']} of {check['of']} of your choices{after};"
          f" \"always the recommended\" names {check['rule']}")
    return ""


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--hub", required=True)
    parser.add_argument("--project", required=True)
    parser.add_argument("--spec", required=True)
    parser.add_argument("--send", action="store_true", help="ask the models")
    parser.add_argument("--yes", action="store_true", help="do not ask before sending")
    args = parser.parse_args()
    hub = Hub(args.hub)

    problem = tell_what_is_sent(hub, args)
    if problem:
        return f"nothing was sent: {problem}"
    if not args.send:
        print("nothing was sent")
        return ""
    if not args.yes and input("Send this now? It is paid. Type yes: ").strip() != "yes":
        return "nothing was sent"

    problems = []
    for name, request, check in zip((args.spec, "the judge"), runs_for(args), (spec_problem, judge_problem)):
        print(f"\n{name}", flush=True)
        run = finish(hub, request)
        show(run)
        problems.append(check(run))
    print("\nnothing was accepted; the proposals wait for you in Orders")
    return "; ".join(p for p in problems if p)


if __name__ == "__main__":
    try:
        sys.exit(main() or 0)
    except Refused as err:
        sys.exit(str(err))
    except (KeyboardInterrupt, EOFError):
        sys.exit("stopped")
