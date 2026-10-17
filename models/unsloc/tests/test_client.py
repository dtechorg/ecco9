from __future__ import annotations

import threading
import unittest
from http.server import ThreadingHTTPServer

from tools.mock_unsloc_server import Handler
from unsloc_demo import UnslocClient


class ClientIntegrationTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        cls.port = int(cls.server.server_address[1])
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()
        cls.client = UnslocClient(f"http://127.0.0.1:{cls.port}", timeout=5)

    @classmethod
    def tearDownClass(cls) -> None:
        cls.server.shutdown()
        cls.server.server_close()
        cls.thread.join(timeout=2)

    def setUp(self) -> None:
        self.client.set_bearer_token(None)
        self.client.refresh_token = None

    def test_public_health_and_auth_status(self) -> None:
        health = self.client.health()
        self.assertTrue(health.ok)
        self.assertEqual(health.data["status"], "healthy")
        auth = self.client.auth_status()
        self.assertTrue(auth.ok)
        self.assertTrue(auth.data["initialized"])
        self.assertFalse(auth.data["requires_password_change"])

    def test_protected_endpoint_rejects_missing_token(self) -> None:
        response = self.client.models()
        self.assertFalse(response.ok)
        self.assertEqual(response.status, 401)
        self.assertEqual(response.error, "Not authenticated")

    def test_login_and_model_discovery(self) -> None:
        login = self.client.login("demo", "demo")
        self.assertTrue(login.ok)
        self.assertEqual(self.client.bearer_token, "demo-token")
        models = self.client.models()
        self.assertTrue(models.ok)
        self.assertEqual(self.client.extract_model_ids(models.data), ["demo-model"])

    def test_openapi_operation_discovery(self) -> None:
        response, operations = self.client.openapi_operations()
        self.assertTrue(response.ok)
        self.assertGreaterEqual(len(operations), 10)
        chat = next(item for item in operations if item.path == "/v1/chat/completions")
        self.assertEqual(chat.method, "POST")
        self.assertTrue(chat.requires_authentication)

    def test_chat_completion(self) -> None:
        self.assertTrue(self.client.login("demo", "demo").ok)
        response = self.client.chat("demo-model", "Hello test")
        self.assertTrue(response.ok)
        content = self.client.extract_chat_content(response.data)
        self.assertIn("mock Unsloth response", content)
        self.assertIn("Hello test", content)

    def test_feature_probes(self) -> None:
        self.assertTrue(self.client.login("demo", "demo").ok)
        self.assertTrue(self.client.inference_status().ok)
        self.assertTrue(self.client.studio_models().ok)
        self.assertTrue(self.client.hardware().ok)
        self.assertTrue(self.client.datasets().ok)

    def test_not_found_and_pretty_json(self) -> None:
        response = self.client.request("GET", "/not-found")
        self.assertEqual(response.status, 401)
        self.assertFalse(response.ok)
        pretty = self.client.pretty({"answer": 42})
        self.assertIn("\n", pretty)
        self.assertIn('"answer": 42', pretty)


if __name__ == "__main__":
    unittest.main(verbosity=2)
