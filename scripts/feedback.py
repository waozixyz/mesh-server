#!/usr/bin/env python3
"""Read or reply to app feedback from the owner's developer harness over SSH."""
import argparse
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys


REMOTE = r'''
import json, sys, urllib.request, urllib.error
from pathlib import Path
operation = json.load(sys.stdin)
values = {}
for line in Path("/etc/mesh/mesh.env").read_text().splitlines():
    name, separator, value = line.partition("=")
    if separator:
        values[name.strip()] = value.strip().strip("\"'")
developer = operation["action"] in ("developer-inbox", "developer-finish")
name = "MESH_LUMI_DEVELOPER_TOKEN" if developer else "MESH_FEEDBACK_TOKEN"
token = values.get(name, "")
if not token and values.get(name + "_FILE"):
    token = Path(values[name + "_FILE"]).read_text().strip()
if not token and not developer:
    token = values.get("MESH_ADMIN_TOKEN", "")
if not token:
    print("Developer inbox credential is unavailable.", file=sys.stderr)
    sys.exit(1)
base = "http://127.0.0.1:8080/api/v1/admin/"
base += "lumi/developer" if developer else "feedback"
payload = None
if operation["action"] == "telegram-inbox":
    base += "?source=telegram_support&after=" + operation["after"]
elif operation["action"] == "telegram-media":
    base += "/telegram/media/" + operation["id"]
elif operation["action"] == "reply":
    base += "/reply"
    payload = json.dumps(operation["reply"]).encode()
elif operation["action"] == "developer-finish":
    payload = json.dumps(operation["reply"]).encode()
request = urllib.request.Request(base, data=payload, headers={"X-Mesh-Admin": token, "Content-Type": "application/json"})
try:
    with urllib.request.urlopen(request, timeout=10) as response:
        if operation["action"] == "telegram-media":
            data = response.read(10 * 1024 * 1024 + 1)
            mime = response.headers.get_content_type()
            signature = (
                mime == "image/png" and data.startswith(b"\x89PNG\r\n\x1a\n")
            ) or (
                mime == "image/jpeg" and data.startswith(b"\xff\xd8\xff")
            )
            if not signature or len(data) > 10 * 1024 * 1024:
                raise ValueError("Invalid support image")
            sys.stdout.buffer.write(data)
            sys.exit(0)
        if operation["action"] == "telegram-inbox":
            data = response.read(2 * 1024 * 1024 + 1)
            if len(data) > 2 * 1024 * 1024:
                raise ValueError("Support inbox exceeds limit")
            result = json.loads(data)
        else:
            result = json.load(response)
except urllib.error.HTTPError as error:
    print("Developer inbox: HTTP", error.code, file=sys.stderr)
    sys.exit(1)
except Exception as error:
    print("Developer inbox:", type(error).__name__, file=sys.stderr)
    sys.exit(1)
print(json.dumps(result, ensure_ascii=False, indent=2))
'''


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", required=True)
    commands = parser.add_subparsers(dest="action", required=True)
    commands.add_parser("inbox")
    telegram = commands.add_parser("telegram-inbox")
    telegram.add_argument("--after", required=True)
    media = commands.add_parser("telegram-media")
    media.add_argument("--id", required=True)
    media.add_argument("--output", required=True, type=Path)
    commands.add_parser("developer-inbox")
    developer = commands.add_parser("developer-finish")
    developer.add_argument("--file", required=True, type=Path)
    reply = commands.add_parser("reply")
    reply.add_argument("--account-id", required=True)
    reply.add_argument("--report-id", required=True)
    reply.add_argument("--reply-file", required=True, type=Path)
    # A reply with its own ID is added beside the report's earlier replies.
    reply.add_argument("--reply-id")
    args = parser.parse_args()
    if not args.host or args.host.startswith("-") or any(c.isspace() for c in args.host):
        parser.error("host must be one SSH destination")
    operation = {"action": args.action}
    if args.action == "telegram-inbox":
        if not re.fullmatch(r"0|[1-9][0-9]{0,18}", args.after) or int(args.after) > 2**63 - 1:
            parser.error("cursor must be a nonnegative decimal integer")
        operation["after"] = args.after
    if args.action == "telegram-media":
        if not re.fullmatch(r"[a-f0-9]{64}", args.id):
            parser.error("media ID must be 64 lowercase hexadecimal characters")
        operation["id"] = args.id
    if args.action == "developer-finish":
        with args.file.open("rb") as stream:
            document = stream.read(65537)
        if len(document) > 65536:
            parser.error("developer reply document too large")
        operation["reply"] = json.loads(document)
    if args.action == "reply":
        message = args.reply_file.read_text()
        if not message.strip() or len(message.encode()) > 4096:
            parser.error("reply must contain 1 to 4096 bytes")
        operation["reply"] = {"account_id": args.account_id, "id": args.report_id,
                              "reply": message}
        if args.reply_id is not None:
            if len(args.reply_id) != 64 or any(c not in "0123456789abcdef" for c in args.reply_id):
                parser.error("reply ID must be 64 lowercase hexadecimal characters")
            operation["reply"]["reply_id"] = args.reply_id
    result = subprocess.run(
        ["ssh", "-F", "/dev/null", "-o", "BatchMode=yes",
         "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=8",
         args.host, "python3 -c " + shlex.quote(REMOTE)],
        input=json.dumps(operation).encode(), capture_output=True, timeout=40,
    )
    if args.action == "telegram-media" and result.returncode == 0:
        data = result.stdout
        if not data or len(data) > 10 * 1024 * 1024:
            parser.error("invalid support image size")
        descriptor = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        try:
            with os.fdopen(descriptor, "wb") as output:
                output.write(data)
                output.flush()
                os.fsync(output.fileno())
        except BaseException:
            args.output.unlink(missing_ok=True)
            raise
    else:
        sys.stdout.buffer.write(result.stdout)
    sys.stderr.buffer.write(result.stderr)
    raise SystemExit(result.returncode)


if __name__ == "__main__":
    main()
