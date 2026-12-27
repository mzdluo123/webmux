"""WebMux server catalog behind a same-origin reverse proxy."""
import collections
import http.server
import ipaddress
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import threading
import time
from urllib.parse import urlsplit
from concurrent.futures import ThreadPoolExecutor

import provider

config = json.loads(Path(os.environ["WEBMUX_CATALOG"]).read_text())
sites = {}
for entry in [config, *config.get("endpoints", [])]:
    origin = entry["origin"]
    authority = urlsplit(origin).netloc
    if not authority or origin != "https://" + authority or authority in sites:
        raise ValueError("Invalid or duplicate catalog authority")
    sites[authority] = {
        **config, "site_origin": origin,
        "public": {**config["public"], **entry.get("public", {})},
        "api": {**config["api"], **entry.get("api", {})},
    }
nodes = config["nodes"]
state = Path(os.environ["STATE_DIRECTORY"]) / "labels.json"
labels = json.loads(state.read_text()) if state.exists() else {}
lock = threading.Lock()
history = {slug: collections.deque(maxlen=60) for slug in nodes}
online = {}
for slug, node in nodes.items():
    if not re.fullmatch("[a-z0-9][a-z0-9-]{0,62}", slug):
        raise ValueError("Invalid server slug")
    ipaddress.IPv4Address(node["ip"])


def check(node):
    try:
        ctx = ssl.create_default_context(cafile=node["ca"])
        with socket.create_connection((node["ip"], node["port"]), timeout=3) as sock:
            with ctx.wrap_socket(sock, server_hostname=node["tls_name"]):
                return True
    except (OSError, ValueError):
        return False


def sample():
    with ThreadPoolExecutor(max_workers=12) as pool:
        while True:
            start = time.monotonic()
            try:
                rows = subprocess.check_output(
                    ["ss", "-4Hnt", "state", "established"], timeout=5, text=True)
                counts = collections.Counter(row.split()[-1] for row in rows.splitlines() if row.strip())
            except (OSError, subprocess.SubprocessError):
                counts = None
            up = dict(zip(nodes, pool.map(check, nodes.values())))
            with lock:
                online.update(up)
                for slug, node in nodes.items():
                    peer = f"{node['ip']}:{node['port']}"
                    history[slug].append(counts[peer] if counts is not None else None)
            time.sleep(max(1, 60 - (time.monotonic() - start)))


class Catalog(http.server.BaseHTTPRequestHandler):
    @property
    def site(self):
        if len(sites) == 1:
            return next(iter(sites.values()))
        return sites.get(self.headers.get("Host", ""))

    def reply(self, code, **data):
        payload = json.dumps(dict(self.site["public"] if self.site else {}, **data)).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Cache-Control", "private, no-store")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def identity(self):
        if not self.site:
            self.reply(404)
            return None
        try:
            result = provider.authorize(self.headers.get("Cookie", ""), self.site)
        except Exception:
            self.reply(503)
            return None
        if result is None:
            self.reply(401)
        return result

    def do_GET(self):
        if self.path != "/servers":
            return self.reply(404)
        identity = self.identity()
        if identity is None:
            return
        admin, allowed = identity
        with lock:
            items = [dict(slug=slug, online=online.get(slug), samples=list(history[slug]),
                          **labels.get(slug, dict(label=slug.upper(), tags="", description="")))
                     for slug in nodes if slug in allowed]
        self.reply(200, admin=admin, servers=items)

    def do_PUT(self):
        if not self.site or self.headers.get_all("Origin") != [self.site["site_origin"]] or self.headers.get_content_type() != "application/json":
            return self.reply(403)
        identity = self.identity()
        if identity is None:
            return
        admin, allowed = identity
        slug = self.path.removeprefix("/servers/")
        if not admin or slug not in nodes or slug not in allowed or self.path != "/servers/" + slug:
            return self.reply(403)
        try:
            length = int(self.headers.get("Content-Length", 0))
            if not 0 < length <= 4096:
                return self.reply(400)
            fields = json.loads(self.rfile.read(length))
            limits = dict(label=48, tags=96, description=240)
            if not isinstance(fields, dict) or fields.keys() != limits.keys() or any(
                not isinstance(fields[k], str) or len(fields[k]) > n for k, n in limits.items()
            ) or not fields["label"].strip():
                return self.reply(400)
        except ValueError:
            return self.reply(400)
        with lock:
            updated = {**labels, slug: {k: v.strip() for k, v in fields.items()}}
            tmp = state.with_suffix(".tmp")
            tmp.write_text(json.dumps(updated))
            tmp.replace(state)
            labels.update(updated)
        self.reply(200)


if __name__ == "__main__":
    threading.Thread(target=sample, daemon=True).start()
    http.server.ThreadingHTTPServer(("127.0.0.1", config["port"]), Catalog).serve_forever()
