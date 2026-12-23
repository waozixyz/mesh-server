import importlib.util
import json
from pathlib import Path
import tempfile
import unittest


spec = importlib.util.spec_from_file_location("configure_paypal", Path(__file__).with_name("configure-paypal.py"))
setup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(setup)


class Fake(setup.PayPal):
    def __init__(self, hooks):
        super().__init__("id", "secret")
        self.hooks = hooks
        self.created = None

    def call(self, method, path, body=None, form=None):
        if path.endswith("/webhooks-event-types"):
            return {"event_types": [{"name": "PAYMENT.CAPTURE.REVERSED"}, {"name": "OTHER"}]}
        if method == "GET":
            return {"webhooks": self.hooks}
        self.created = body
        return {"id": "new"}


class ConfigurePayPal(unittest.TestCase):
    def test_webhook_is_reused_or_created(self):
        api = Fake([{"url": setup.WEBHOOK, "id": "old"}])
        self.assertEqual(api.webhook(), "old")
        self.assertIsNone(api.created)
        api = Fake([{"url": "https://example.org", "id": "other"}])
        self.assertEqual(api.webhook(), "new")
        self.assertEqual(api.created, {"url": setup.WEBHOOK, "event_types": [{"name": "PAYMENT.CAPTURE.REVERSED"}]})

    def test_install_and_removal_keep_other_settings(self):
        with tempfile.TemporaryDirectory() as folder:
            environment = Path(folder, "mesh.env")
            secret = Path(folder, "paypal.json")
            environment.write_text("A=1\nMESH_PAYPAL_CREDENTIALS_FILE=/old\nB=2\n")
            credentials = {"client_id": "a'b", "secret": "c$d", "webhook_id": "e"}
            self.assertEqual(setup.install("", credentials, folder, ""), 0)
            self.assertEqual(environment.read_text(), f"A=1\nB=2\nMESH_PAYPAL_CREDENTIALS_FILE={secret}\n")
            self.assertEqual(json.loads(secret.read_text()), credentials)
            self.assertEqual(secret.stat().st_mode & 0o777, 0o640)
            self.assertEqual(setup.install("", None, folder, ""), 0)
            self.assertEqual(environment.read_text(), "A=1\nB=2\n")
            self.assertFalse(secret.exists())


if __name__ == "__main__":
    unittest.main()
