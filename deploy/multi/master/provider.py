"""Adapter for a trusted local profile and paginated application catalog."""
import http.client
import json
from http.cookies import SimpleCookie
from urllib.parse import urlencode


def authorize(cookie, config):
    api = config["api"]
    session = SimpleCookie(cookie).get(api["cookie"])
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
            url = row.get("url")
            if row.get("kind") == "application" and row.get("active") is not False and url in targets:
                allowed.add(targets[url])
        if not data["items"] or page * 100 >= data["total"]:
            return admin, allowed
    raise ValueError("Resource catalog exceeds page limit")
