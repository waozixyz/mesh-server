"""Write each app's release history; every archived release and blob stays.

The history lists the newest release of every compatibility group, then the
newest others up to ten. A group is what a host runs: one payload format
(.zx, legacy .zib, or a release's WebAssembly variant), one ZX revision and
one host and module interface. So hosts released before a new format,
revision or interface keep their last release while newer hosts move on.

Called under the store publication lock. Unknown files and malformed metadata
are left alone. No live store is modified by importing this.
"""
import json
from pathlib import Path
import re

HASH = re.compile(r'[0-9a-f]{64}\Z')
IDENTIFIER = re.compile(r'[a-z0-9][a-z0-9_.-]*\Z')
RETAINED_RELEASES = 10
# The node reads at most this many history entries.
HISTORY_LIMIT = 64
HISTORY_BYTE_LIMIT = 262144


def read_release(path, app):
    try:
        if path.is_symlink():
            return None
        if path.stat().st_size > 65536:
            return None
        value = json.loads(path.read_bytes())
        if (value.get('app_id') != app or type(value.get('sequence')) is not int
                or value['sequence'] < 1 or not isinstance(value.get('artifacts'), list)):
            return None
        if not value['artifacts'] or any(not isinstance(a, dict) or
                not isinstance(a.get('sha256'), str) or not HASH.fullmatch(a['sha256'])
                for a in value['artifacts']):
            return None
        dependencies = value.get('dependencies', [])
        if not isinstance(dependencies, list) or any(not isinstance(d, dict) or
                not isinstance(d.get('app_id'), str) or not IDENTIFIER.fullmatch(d['app_id']) or
                not isinstance(d.get('sha256'), str) or not HASH.fullmatch(d['sha256'])
                for d in dependencies):
            return None
        return value
    except (OSError, ValueError, TypeError, AttributeError):
        return None


def artifact_format(root, value):
    """.zx or legacy .zib: the suffix the release's first artifact is stored with."""
    digest = value['artifacts'][0]['sha256']
    if (root / (digest + '.zib')).is_file() and not (root / (digest + '.zx')).is_file():
        return '.zib'
    return '.zx'


ZX02_HEADER = b"ZX02" + (2).to_bytes(4, "little")


def image_identity(data):
    """Identify the loader needed by an executable, including its ZX family."""
    if len(data) < 8:
        return None
    if data.startswith(b"ZIB\0"):
        return b"ZIB\0"
    if data.startswith(ZX02_HEADER):
        return ZX02_HEADER
    if data.startswith(b"ZX\0\0") and int.from_bytes(data[4:8], "little") > 0:
        return data[:8]
    return None


def stored_identity(path):
    try:
        with path.open('rb') as source:
            return image_identity(source.read(8))
    except OSError:
        return None


def has_wasm_variant(root, value):
    """Whether the release's WebAssembly variant and its module are stored."""
    variant = read_release(root / f"release-{value['sequence']}.wasm.json", root.name)
    return variant is not None and variant['sequence'] == value['sequence'] and \
        (root / (variant['artifacts'][0]['sha256'] + '.wasm')).is_file()


def compatibility_groups(root, value):
    """The groups of hosts that run this release."""
    found = artifact_format(root, value)
    payload = root / (value['artifacts'][0]['sha256'] + found)
    interfaces = (stored_identity(payload), value.get('host_api'), value.get('module_api'))
    groups = [(found, *interfaces)]
    if found == '.zx' and has_wasm_variant(root, value):
        groups.append(('.wasm', *interfaces))
    return groups


def retained_choices(values):
    """The newest release of every compatibility group, then the newest others."""
    kept = []
    groups = set()
    for item in values:
        found = set(compatibility_groups(item[0].parent, item[1])) - groups
        if found:
            if len(kept) == HISTORY_LIMIT:
                raise ValueError("publication would evict a supported loader from history")
            groups.update(found)
            kept.append(item)
    for item in values:
        if len(kept) >= RETAINED_RELEASES:
            break
        if item not in kept:
            kept.append(item)
    kept.sort(key=lambda item: item[1]['sequence'], reverse=True)
    return kept


def release_history(root, pending=None):
    """Prepare an index that the node can read before changing either feed."""
    values = []
    for path in root.glob('release-*.json'):
        value = read_release(path, root.name)
        if value is None or path.name != f"release-{value['sequence']}.json":
            continue
        if pending is None or value['sequence'] != pending['sequence']:
            values.append((path, value))
    if pending is not None:
        values.append((root / f"release-{pending['sequence']}.json", pending))
    values.sort(key=lambda item: item[1]['sequence'], reverse=True)
    history = [value for _, value in retained_choices(values)]
    if not history:
        latest = read_release(root / 'latest-v2.json', root.name)
        if latest is None:
            return None
        history = [latest]
    encoded = (json.dumps({'versions': history}, separators=(',', ':')) + '\n').encode()
    if len(encoded) > HISTORY_BYTE_LIMIT:
        raise ValueError("release history exceeds the node's byte limit")
    return encoded


def retain(store, write):
    for root in Path(store).iterdir():
        if not root.is_dir() or root.is_symlink() or not IDENTIFIER.fullmatch(root.name):
            continue
        history = release_history(root)
        if history:
            write(root / 'history-v2.json', history)
