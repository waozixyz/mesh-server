"""Read-only settlement snapshots and durable receiving-key allocation."""

from electrum.commands import plugin_command
from .snapshot import allocate


@plugin_command('w', 'mesh_deposit')
async def snapshot(self, plugin=None, wallet=None):
    """Return a complete processed wallet snapshot or fail closed."""
    from .snapshot import snapshot as acquire
    return await acquire(wallet)


@plugin_command('w', 'mesh_deposit')
async def address(self, label, plugin=None, wallet=None):
    """Allocate and persist a fresh receiving key, never a transaction."""
    return allocate(wallet, label)


@plugin_command('w', 'mesh_deposit')
async def identity(self, plugin=None, wallet=None):
    """Name the receiving wallet without looking at its payments."""
    from .snapshot import identity as name
    return {'network': 'mainnet', 'wallet_id': name(wallet)}
