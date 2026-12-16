"""Audited against official Electrum 4.9.0; no upstream source modifications.

History refresh is a processing barrier, not a header-tip heuristic. No await
occurs while copying DB state under the wallet lock and header-processing lock.
"""
import asyncio
import hashlib

from electrum import bitcoin, constants, util
from electrum.blockchain import hash_header
from electrum.interface import BHI_LOCK_PRIO_LOW
from electrum.transaction import PartialTransaction
from electrum.version import ELECTRUM_VERSION


def require(condition):
    if not condition:
        raise util.UserFacingException("Electrum deposit snapshot is not synchronized")


def identity(wallet):
    require(ELECTRUM_VERSION == '4.9.0')
    require(constants.net.NET_NAME == 'mainnet')
    require(wallet.is_watching_only() and wallet.txin_type == 'p2wpkh')
    key = wallet.get_master_public_key()
    require(bool(key))
    return hashlib.sha256(('mainnet:' + key).encode('ascii')).hexdigest()


def ready(wallet, interface, chain, height, tip):
    network = wallet.network
    adb = wallet.adb
    require(network.interface is interface and network.is_connected())
    require(network.blockchain() is chain and interface.blockchain() is chain)
    require(chain.height() == height and chain.get_hash(height) == tip)
    require(network.get_server_height() == height)
    require(wallet.is_up_to_date() and adb.is_up_to_date())
    require(adb.verifier.interface is interface and adb.verifier.blockchain is chain)
    require(adb.synchronizer.interface is interface)
    require(not adb.unverified_tx and not adb._held_txs)
    require(not network.config.NETWORK_SKIPMERKLECHECK)


async def snapshot(wallet):
    require(asyncio.get_running_loop() is util.get_asyncio_loop())
    wallet_id = identity(wallet)
    network = wallet.network
    require(network is not None and network.is_connected())
    interface = network.interface
    chain = network.blockchain()
    async with network.bhi_lock(priority=BHI_LOCK_PRIO_LOW):
        with wallet.lock:
            height = chain.height()
            tip = chain.get_hash(height)
            ready(wallet, interface, chain, height, tip)
            addresses = tuple(wallet.get_addresses())
    # Explicitly refresh ALL address histories on the same interface. Pending
    # notifications, raw transactions or proofs make the final barrier fail.
    histories = {}
    for start in range(0, len(addresses), 8):
        batch = addresses[start:start + 8]
        results = await asyncio.gather(*(interface.get_history_for_scripthash(
            bitcoin.address_to_scripthash(address)) for address in batch))
        histories.update(zip(batch, results))
    async with network.bhi_lock(priority=BHI_LOCK_PRIO_LOW):
        with wallet.lock:
            ready(wallet, interface, chain, height, tip)
            require(tuple(wallet.get_addresses()) == addresses)
            require(wallet.synchronize() == 0)
            coins = []
            adb = wallet.adb
            for address in addresses:
                history = histories[address]
                refreshed = [(item['tx_hash'], item['height']) for item in history]
                history_txids = {txid for txid, _ in refreshed}
                require(len(refreshed) == len(history_txids))
                require(sorted(refreshed) == sorted(wallet.db.get_addr_history(address)))
                for txid, claimed_height in refreshed:
                    tx = wallet.db.get_transaction(txid)
                    require(tx is not None and not isinstance(tx, PartialTransaction))
                    verified = wallet.db.get_verified_tx(txid)
                    if claimed_height > 0:
                        # WalletDB stores proof height without dynamic conf;
                        # TxMinedInfo.height() deliberately returns zero then.
                        require(verified is not None and verified._height == claimed_height)
                        header = chain.read_header(claimed_height)
                        require(header is not None and hash_header(header) == verified.header_hash)
                    else:
                        require(verified is None)
                # get_addr_outputs retains spent incoming outputs. UTXO APIs
                # would lose settled payments after an ordinary wallet spend.
                for outpoint, output in adb.get_addr_outputs(address).items():
                    txid = outpoint.txid.hex()
                    require(txid in history_txids)
                    verified = wallet.db.get_verified_tx(txid)
                    confirmations = height - verified._height + 1 if verified else 0
                    require(0 <= confirmations <= height)
                    coins.append(dict(txid=txid, index=outpoint.out_idx,
                                      amount=output.value_sats(), address=address,
                                      confirmed=confirmations > 0,
                                      confirmations=confirmations,
                                      spentBy=output.spent_txid or ''))
            ready(wallet, interface, chain, height, tip)
            return dict(version=1, network='mainnet', wallet_id=wallet_id,
                        synchronized=True, complete=True, processed_height=height,
                        processed_hash=tip, coins=coins)


def allocate(wallet, label):
    wallet_id = identity(wallet)
    require(wallet.db.storage is not None)
    require(isinstance(label, str) and label.startswith('mesh-account-') and len(label) <= 120)
    with wallet.lock:
        address = wallet.create_new_address(False)
        require(address.startswith('bc1q') and len(address) == 42)
        wallet.set_label(address, label)
        wallet.save_db()
        return dict(address=address, wallet_id=wallet_id)
