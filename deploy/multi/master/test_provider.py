import unittest
from unittest.mock import patch
import json

import provider


class CatalogTest(unittest.TestCase):
    @patch("provider.http.client.HTTPConnection")
    def test_linked_servers_and_visible_applications(self, connection):
        config = {
            "origin": "https://portal.example", "mount": "/webmux/",
            "nodes": ["a", "b", "c", "d"],
            "api": {"host": "campus.example", "port": 8080, "cookie": "session",
                    "profile": "/lab/me", "resources": "/lab/resources", "admin_role": "admin"},
        }
        root = config["origin"] + config["mount"]
        rows = [
            dict(kind="server", active=True, terminal_url=root+"a/"),
            dict(kind="server", active=True, url=root+"c/"),
            dict(kind="server", active=False, terminal_url=root+"d/"),
            dict(kind="server", active=True, terminal_url="https://other.example/webmux/c/"),
            dict(kind="application", active=True, url=root+"b/"),
        ]
        response = connection.return_value.getresponse.return_value
        response.status = 200
        response.read.side_effect = [
            b'{"role":"member"}',
            json.dumps(dict(items=rows, total=len(rows))).encode(),
        ]
        self.assertEqual(provider.authorize("session=example", config), (False, {"a", "b"}))
