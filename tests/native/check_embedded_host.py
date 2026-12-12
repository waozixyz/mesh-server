"""Exercise the C ABI with private profiles and hostile process settings."""

import fcntl
import hashlib
import os
from pathlib import Path
import sqlite3
import subprocess
import sys
import tempfile
from contextlib import closing


def check(binary, root):
    env = os.environ | dict(MESH_ADDR="invalid", MESH_DB="/dev/null", MESH_TOKEN_SECRET_HEX="invalid",
                            MESH_LAN_DISCOVERY="1", http_proxy="http://127.0.0.1:1", no_proxy="")

    def host(*args):
        return subprocess.check_output([binary, *args], env=env, text=True, timeout=30).strip()

    first = root / "nested/first"
    second = root / "second"
    node = host("lifecycle", first, str(first) + "/./", second)
    key = bytes.fromhex((first / "node-key").read_text().strip())
    assert len(key) == 64 and node == hashlib.sha256(key[32:]).hexdigest()
    assert first.stat().st_mode & 0o777 == 0o700
    for name in ("node-key", "node.lock", "token-secret", "admin-secret", "mesh.sqlite"):
        assert (first / name).stat().st_mode & 0o777 == 0o600, name
    for profile, count in ((first, 1), (second, 0)):
        with closing(sqlite3.connect(profile / "mesh.sqlite")) as db:
            assert db.execute("SELECT count(*) FROM issued_pairing_invites").fetchone() == (count,)
            assert db.execute("PRAGMA journal_mode").fetchone() == ("wal",)
    with (first / "node.lock").open() as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        host("reject", first)
    public = root / "public"
    public.mkdir()
    public.chmod(0o755)
    host("reject", public)
    linked = root / "linked"
    linked.symlink_to(first)
    host("reject", linked / "no-write")
    assert not (first / "no-write").exists()
    unsafe = root / "unsafe"
    unsafe.mkdir(mode=0o700)
    (unsafe / "node-key").symlink_to(first / "node-key")
    host("reject", unsafe)
    assert bytes.fromhex((first / "node-key").read_text().strip()) == key
    assert not (unsafe / "mesh.sqlite").exists()


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        check(Path(sys.argv[1]).resolve(), Path(directory))
