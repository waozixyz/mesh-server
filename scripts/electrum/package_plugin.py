"""Write a reproducible external plugin ZIP outside the repository."""
from pathlib import Path
import sys
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED

source = Path(__file__).parent / 'mesh_deposit'
with ZipFile(sys.argv[1], 'w', compression=ZIP_DEFLATED) as archive:
    for path in sorted(source.iterdir()):
        if path.suffix not in ('.py', '.json'):
            continue
        info = ZipInfo('mesh_deposit/' + path.name, (2026, 1, 1, 0, 0, 0))
        info.external_attr = 0o100644 << 16
        info.compress_type = ZIP_DEFLATED
        archive.writestr(info, path.read_bytes())
