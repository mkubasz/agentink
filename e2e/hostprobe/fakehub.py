"""The hub's mission routes on a Unix socket, for `just qa-host-probe`.

Writes one line for each request: the time, the path, the event and the Rex
block. Never the body.
"""

import json
import os
import socketserver
import sys
import time
from http.server import BaseHTTPRequestHandler

SOCK, OUT = sys.argv[1:3]
REPLY = json.dumps(
    {"mission_id": "01HZZZZZZZZZZZZZZZZZZZZZZZ", "project": "probe", "mission": {}}
).encode()


class Handler(BaseHTTPRequestHandler):
    def address_string(self):
        return "unix"

    def log_message(self, *args):
        pass

    def do_POST(self):
        size = int(self.headers.get("Content-Length") or 0)
        body = json.loads(self.rfile.read(size) or b"{}")
        line = {
            "t": round(time.time(), 2),
            "path": self.path,
            "kind": body.get("kind") or body.get("event"),
            "rex_block": body.get("rex_block"),
        }
        with open(OUT, "a", encoding="utf-8") as out:
            out.write(json.dumps(line) + "\n")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(REPLY)))
        self.end_headers()
        self.wfile.write(REPLY)


class Server(socketserver.ThreadingMixIn, socketserver.UnixStreamServer):
    daemon_threads = True


if os.path.exists(SOCK):
    os.unlink(SOCK)
Server(SOCK, Handler).serve_forever()
