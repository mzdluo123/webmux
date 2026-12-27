"""Adapter for a trusted local profile and paginated application catalog."""
import http.client
import json
import re
from http.cookies import SimpleCookie
from urllib.parse import urlencode


def authorize(cookie, config):
    api = config["api"]
    cookies = SimpleCookie(cookie)
    name = api["cookie"]
    if api.get("scoped_cookie"):
        matches = [k for k in cookies if re.fullmatch(re.escape(name) + "_[0-9a-f]{16}", k)]
        if len(matches) != 1:
            return None
        name = matches[0]
    session = cookies.get(name)
    if not session:
        return None

    def get(path):
        conn = http.client.HTTPConnection("127.0.0.1", api["port"], timeout=5)
        try:
            conn.request("GET", path, headers={
                "Host": api["host"], "X-Forwarded-Proto": "https",
                "Cookie": session.OutputString(), "Accept": "application/json"})
            response = conn.getresponse()
            if response.status == 401:
                return None
            if response.status != 200:
                raise ValueError("Identity service unavailable")
            return json.load(response)
        finally:
            conn.close()

    profile = get(api["profile"])
    if not profile:
        return None
    admin = profile.get("role") == api["admin_role"] and profile.get("department_id") is None
    allowed = set()
    targets = {config["origin"] + config["mount"] + slug + "/": slug for slug in config["nodes"]}
    for page in range(1, 1001):
        data = get(api["resources"] + "?" + urlencode(dict(page=page, page_size=100)))
        if data is None:
            return None
        for row in data["items"]:
            if row.get("kind") == "server" and row.get("active") is True:
                # The portal emits terminal_url only for a granted terminal.
                url = row.get("terminal_url")
            elif row.get("kind") == "application" and row.get("active") is not False:
                url = row.get("url")
            else:
                continue
            if isinstance(url, str) and url in targets:
                allowed.add(targets[url])
        if not data["items"] or page * 100 >= data["total"]:
            return admin, allowed
    raise ValueError("Resource catalog exceeds page limit")
