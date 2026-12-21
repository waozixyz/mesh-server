"""Drive the account-password-v1 routes on a disposable node with real ML-DSA-44 keys.

Proofs are derived exactly as clients do: Argon2id v1.3 (64 MiB, 3 passes, 1 lane,
32 bytes) over the typed UTF-8 bytes, then SHA-256 with the mesh-account-password-v1
context. Argon2id comes from libsodium through PyNaCl.
"""

import base64
import hashlib
import json
import secrets
import sys
import tempfile
import time
from pathlib import Path

try:
    from nacl import pwhash
except ImportError as missing:
    raise SystemExit("check_account_password.py needs PyNaCl for Argon2id") from missing

from check_account_2fa import totp_code
from check_http_listener import sign_with_oracle
from check_token_http import request, server, sign

PASSWORD = "/api/v1/account/password"


def derive_proof(password: str, salt_hex: str) -> str:
    derived = pwhash.argon2id.kdf(32, password.encode("utf-8"), bytes.fromhex(salt_hex),
                                  opslimit=3, memlimit=64 * 1024 * 1024)
    return hashlib.sha256(b"mesh-account-password-v1\n" + derived).hexdigest()


def new_identity(oracle):
    keys = sign_with_oracle(oracle, "keypair")
    account = hashlib.sha256(base64.b64decode(keys["PublicKey"])).hexdigest()
    return account, keys


def signed(connection, oracle, keys, account, path, payload, *, status=200, two_factor=None):
    _, challenge = request(connection, "GET", f"/api/v1/sync/challenge?user_id={account}")
    raw = json.dumps(payload, separators=(",", ":")).encode()
    message = f"mesh-sync-v1\nPOST\n{path}\n{hashlib.sha256(raw).hexdigest()}\n{challenge['nonce']}\n"
    headers = {"X-Mesh-User": account, "X-Mesh-Signature": sign(oracle, keys, message.encode()),
               "Content-Type": "application/json"}
    if two_factor:
        headers["X-Mesh-2FA"] = two_factor
    return request(connection, "POST", path, status=status, body=raw, headers=headers)


def login(connection, oracle, keys, account, client_id, *, grant=None, status=200, two_factor=None):
    payload = {"user_id_hash": account, "client_id": client_id, "public_key": keys["PublicKey"]}
    if grant is not None:
        payload["password_grant"] = grant
    return signed(connection, oracle, keys, account, "/api/v1/sync/login", payload,
                  status=status, two_factor=two_factor)[1]


def enroll(connection, oracle, keys, account, client_id, operation, username, salt, proof, **options):
    payload = {"user_id_hash": account, "public_key": keys["PublicKey"], "client_id": client_id,
               "operation_id": operation, "username": username, "salt": salt, "proof": proof}
    return signed(connection, oracle, keys, account, PASSWORD, payload, **options)[1]


def change(connection, oracle, keys, account, client_id, operation, proof, salt, new_proof, **options):
    payload = {"user_id_hash": account, "client_id": client_id, "operation_id": operation,
               "proof": proof, "salt": salt, "new_proof": new_proof}
    return signed(connection, oracle, keys, account, PASSWORD + "/change", payload, **options)[1]


def salt_for(connection, name):
    response, reply = request(connection, "POST", PASSWORD + "/salt", body={"name": name})
    assert response.getheader("Cache-Control") == "private, no-store"
    return reply["salt"]


def verify(connection, name, proof, client_id, origin, status=200):
    body = {"name": name, "proof": proof, "client_id": client_id, "origin": origin}
    return request(connection, "POST", PASSWORD + "/verify", status=status, body=body)[1]


def bearer_status(connection, token, status=200):
    return request(connection, "GET", PASSWORD, status=status, token=token)[1]


def check_enabled(binary, oracle, root):
    with server(binary, root / "passwords.sqlite") as (connection, store):
        origin = f"http://127.0.0.1:{connection.port}"
        _, node = request(connection, "GET", "/api/v1/node")
        assert node["capabilities"][-1] == "account-password-v1", node["capabilities"]

        account, keys = new_identity(oracle)
        password = "correct horse ✓ battery staple"
        salt = secrets.token_hex(16)
        proof = derive_proof(password, salt)
        operation = secrets.token_hex(16)
        enrolled = enroll(connection, oracle, keys, account, "native-device-a", operation, "Native_User", salt, proof)
        assert enrolled["status"] == "ok" and enrolled["account_id"] == account, enrolled
        assert enrolled["account_alias"] == "native_user", enrolled
        token_a = enrolled["auth_token"]
        again = enroll(connection, oracle, keys, account, "native-device-a", operation, "native_user", salt, proof)
        assert again["account_id"] == account and again["auth_token"] != token_a
        refused = enroll(connection, oracle, keys, account, "native-device-a", secrets.token_hex(16), "", salt,
                         proof, status=409)
        assert refused == {"error": "password exists"}, refused

        row = store.execute("SELECT salt, verifier FROM server_account_passwords WHERE user_id_hash=?",
                            (account,)).fetchone()
        assert row == (salt, hashlib.sha256(bytes.fromhex(proof)).hexdigest()), row
        assert bearer_status(connection, token_a)["enrolled"] is True

        for name in ("native_user", "@Native_User", account, account.upper()):
            assert salt_for(connection, name) == salt, name
        unknown = salt_for(connection, "native_nobody")
        assert unknown == salt_for(connection, "native_nobody") and unknown != salt

        # Sign in on a second installation: password, then the key, then the grant.
        typed_salt = salt_for(connection, "native_user")
        granted = verify(connection, "native_user", derive_proof(password, typed_salt), "native-device-b", origin)
        assert granted["account_id"] == account and granted["alias"] == "native_user", granted
        request(connection, "GET", PASSWORD, status=401, token=granted["grant"])
        token_b = login(connection, oracle, keys, account, "native-device-b", grant=granted["grant"])["auth_token"]
        replay = login(connection, oracle, keys, account, "native-device-b", grant=granted["grant"], status=401)
        assert replay == {"error": "invalid password grant"}, replay
        wrong = verify(connection, "native_user", derive_proof("Correct horse ✓ battery staple", salt),
                       "native-device-b", origin, status=401)
        assert wrong == {"error": "invalid password"}, wrong
        foreign = verify(connection, account, proof, "native-device-b", "https://evil.example", status=400)
        assert foreign == {"error": "invalid origin"}, foreign
        stranger = login(connection, oracle, keys, account, "native-device-c",
                         grant=verify(connection, account, proof, "native-device-b", origin)["grant"], status=401)
        assert stranger == {"error": "invalid password grant"}, stranger

        # 2FA guards the change; a refusal keeps the outstanding grant until the change spends it.
        _, setup = request(connection, "POST", "/api/v1/account/2fa/totp/setup", body={}, token=token_a)
        code = totp_code(setup["secret"], int(time.time()))
        request(connection, "POST", "/api/v1/account/2fa/totp/confirm", body={"code": code}, token=token_a)
        outstanding = verify(connection, account, proof, "native-device-b", origin)["grant"]
        new_password = "a whole new sentence, with commas"
        new_salt = secrets.token_hex(16)
        new_proof = derive_proof(new_password, new_salt)
        change_operation = secrets.token_hex(16)
        required = change(connection, oracle, keys, account, "native-device-a", change_operation, proof, new_salt,
                          new_proof, status=401)
        assert required == {"error": "2fa_required", "methods": ["totp", "recovery_code"]}, required
        while totp_code(setup["secret"], int(time.time())) == code:
            time.sleep(1)
        code = totp_code(setup["secret"], int(time.time()))
        done = change(connection, oracle, keys, account, "native-device-a", change_operation, proof, new_salt,
                      new_proof, two_factor=code)
        assert done == {"status": "ok"}, done

        bearer_status(connection, token_b, status=401)
        assert bearer_status(connection, token_a)["enrolled"] is True
        grants = store.execute("SELECT COUNT(*) FROM server_account_password_grants WHERE user_id_hash=?",
                               (account,)).fetchone()[0]
        assert outstanding and grants == 0, grants
        verify(connection, account, proof, "native-device-b", origin, status=401)
        assert salt_for(connection, account) == new_salt
        fresh = verify(connection, account, derive_proof(new_password, new_salt), "native-device-b", origin)

        # Rename: the old alias stops resolving, the account ID keeps working.
        request(connection, "POST", "/api/v1/account/alias", body={"alias": "native_renamed"}, token=token_a,
                headers={"X-Mesh-User": account})
        assert salt_for(connection, "native_user") != new_salt
        verify(connection, "native_user", new_proof, "native-device-b", origin, status=401)
        assert verify(connection, "native_renamed", new_proof, "native-device-b", origin)["alias"] == "native_renamed"

        # A second account cannot take the name.
        other, other_keys = new_identity(oracle)
        taken = enroll(connection, oracle, other_keys, other, "native-device-o", secrets.token_hex(16),
                       "native_renamed", salt, proof, status=409)
        assert taken == {"error": "username taken"}, taken
        assert fresh["grant"]


def check_disabled(binary, oracle, root):
    with server(binary, root / "disabled.sqlite", MESH_ACCOUNT_PASSWORDS="0") as (connection, _):
        _, node = request(connection, "GET", "/api/v1/node")
        assert "account-password-v1" not in node["capabilities"], node["capabilities"]
        request(connection, "GET", PASSWORD, status=404)
        connection.request("POST", PASSWORD + "/verify", body=b"{}")
        response = connection.getresponse()
        response.read()
        assert response.status == 405, response.status
        account, keys = new_identity(oracle)
        refused = login(connection, oracle, keys, account, "native-device-a", grant="A" * 43, status=400)
        assert refused == {"error": "invalid password grant"}, refused
        assert login(connection, oracle, keys, account, "native-device-a")["status"] == "ok"


def main(binary, oracle):
    with tempfile.TemporaryDirectory() as folder:
        root = Path(folder)
        check_enabled(binary, oracle, root)
        check_disabled(binary, oracle, root)
    print("Mesh native account passwords passed")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit(f"usage: {sys.argv[0]} <server_native> <signing_oracle>")
    main(sys.argv[1], sys.argv[2])
