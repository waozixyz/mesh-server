#!/usr/bin/env python3
"""Turn on PayPal for Dew: check the app's keys, add its webhook and install both on the node.

Run it in a terminal. The keys are typed without showing and go only to PayPal
and, over SSH, into /etc/mesh/paypal.json on the node.
"""

import argparse
import base64
import getpass
import json
import shlex
import subprocess
import sys
import urllib.error
import urllib.request


PAYPAL = "https://api-m.paypal.com"
WEBHOOK = "https://api.waozi.xyz/api/v1/tokens/purchases/paypal/webhook"
EVENTS = (
    "CHECKOUT.ORDER.APPROVED",
    "PAYMENT.CAPTURE.COMPLETED",
    "PAYMENT.CAPTURE.DECLINED",
    "PAYMENT.CAPTURE.DENIED",
    "PAYMENT.CAPTURE.PENDING",
    "PAYMENT.CAPTURE.REFUNDED",
    "PAYMENT.CAPTURE.REVERSED",
)
# Reads {"credentials": object or null, "directory": path, "service": name}.
REMOTE = r'''
import grp, json, os, subprocess, sys, time
from pathlib import Path
order = json.load(sys.stdin)
directory = Path(order["directory"])
secret = directory / "paypal.json"
environment = directory / "mesh.env"
name = "MESH_PAYPAL_CREDENTIALS_FILE="

def write(path, content):
    draft = path.with_name(path.name + ".new")
    descriptor = os.open(draft, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(descriptor, "w") as output:
        output.write(content)
    if os.geteuid() == 0:
        os.chown(draft, 0, grp.getgrnam("mesh").gr_gid)
    os.chmod(draft, 0o640)
    os.replace(draft, path)

def restart():
    if not order["service"]:
        return True
    subprocess.run(["systemctl", "restart", order["service"]])
    time.sleep(8)
    return subprocess.run(["systemctl", "is-active", "--quiet", order["service"]]).returncode == 0

before = environment.read_text()
lines = [line for line in before.splitlines() if not line.startswith(name)]
if order["credentials"]:
    write(secret, json.dumps(order["credentials"]) + "\n")
    lines.append(name + str(secret))
write(environment, "\n".join(lines) + "\n")
if not restart():
    write(environment, before)
    restart()
    sys.exit("The node did not start with the new setting. The old one is back.")
if not order["credentials"]:
    secret.unlink(missing_ok=True)
'''


class PayPal:
    def __init__(self, client_id, secret):
        self.basic = base64.b64encode(f"{client_id}:{secret}".encode()).decode()
        self.token = ""

    def call(self, method, path, body=None, form=None):
        headers = {"Accept": "application/json", "Content-Type": "application/json"}
        headers["Authorization"] = "Bearer " + self.token
        data = None if body is None else json.dumps(body).encode()
        if form is not None:
            headers["Authorization"] = "Basic " + self.basic
            headers["Content-Type"] = "application/x-www-form-urlencoded"
            data = form.encode()
        request = urllib.request.Request(PAYPAL + path, data=data, headers=headers, method=method)
        try:
            with urllib.request.urlopen(request, timeout=20) as response:
                return json.load(response)
        except urllib.error.HTTPError as error:
            if error.code == 401:
                raise SystemExit("PayPal does not accept these keys. Use the Live keys, not the Sandbox ones.") from None
            raise SystemExit(f"PayPal answered {error.code} to {path}") from None
        except OSError:
            raise SystemExit("PayPal is not reachable.") from None

    def sign_in(self):
        self.token = self.call("POST", "/v1/oauth2/token", form="grant_type=client_credentials")["access_token"]

    def webhook(self):
        """The ID of this node's webhook, created when it is missing."""
        for hook in self.call("GET", "/v1/notifications/webhooks").get("webhooks", []):
            if hook["url"] == WEBHOOK:
                return hook["id"]
        offered = self.call("GET", "/v1/notifications/webhooks-event-types")["event_types"]
        names = {event["name"] for event in offered}
        events = [{"name": name} for name in EVENTS if name in names]
        return self.call("POST", "/v1/notifications/webhooks", {"url": WEBHOOK, "event_types": events})["id"]


def install(host, credentials, directory="/etc/mesh", service="mesh"):
    order = json.dumps({"credentials": credentials, "directory": directory, "service": service})
    command = "python3 -c " + shlex.quote(REMOTE)
    remote = ["ssh", "-o", "ConnectTimeout=10", host, command] if host else ["sh", "-c", command]
    return subprocess.run(remote, input=order, text=True).returncode


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--host", required=True, help="SSH name of the node, such as root@example.org")
    parser.add_argument("--off", action="store_true", help="turn PayPal off and delete the keys from the node")
    arguments = parser.parse_args()
    if arguments.off:
        failure = install(arguments.host, None)
        print("PayPal is still on." if failure else "PayPal is off.")
        return failure
    if not sys.stdin.isatty():
        raise SystemExit("Run this in a terminal, so that the keys stay hidden.")
    print("PayPal wants to approve sellers of in-game currency before the first sale.")
    if input("Did PayPal approve Dew for this account? (yes/no) ").strip().lower() != "yes":
        raise SystemExit("Nothing changed. Ask PayPal first, or it may lock the account.")
    client_id = getpass.getpass("Live Client ID: ").strip()
    secret = getpass.getpass("Live Secret: ").strip()
    api = PayPal(client_id, secret)
    api.sign_in()
    credentials = {"client_id": client_id, "secret": secret, "webhook_id": api.webhook()}
    if install(arguments.host, credentials):
        raise SystemExit("PayPal is not on.")
    print("PayPal is on. Buy 100 Dew at https://dew.waozi.xyz to check it.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
