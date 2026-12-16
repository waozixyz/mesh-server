"""Native Electrum 4.9.0 wallet/DB/synchronizer/SPV regression tests.

Only the remote interface and chain transport are controlled doubles. No real
network, deposits, payments, wallets or owner keys are used.
"""
import asyncio
import importlib.util
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest

from electrum import bitcoin, keystore, util
from electrum.blockchain import hash_header
from electrum.commands import Commands
from electrum.interface import BHI_LOCK_PRIO_HIGH
from electrum.simple_config import SimpleConfig
from electrum.storage import WalletStorage
from electrum.synchronizer import Synchronizer
from electrum.verifier import SPV, _verify_tx_is_in_block
from electrum.wallet import Standard_Wallet
from electrum.wallet_db import WalletDB
from electrum.transaction import Transaction
import mesh_deposit  # Registers the actual native plugin command wrappers.

spec = importlib.util.spec_from_file_location('deposit_snapshot', Path(__file__).parent / 'mesh_deposit/snapshot.py')
module = importlib.util.module_from_spec(spec)
spec.loader.exec_module(module)


class SnapshotTests(unittest.IsolatedAsyncioTestCase):
    async def asyncSetUp(self):
        util._asyncio_event_loop = asyncio.get_running_loop()
        self.temp = tempfile.TemporaryDirectory()
        config = SimpleConfig({'electrum_path': self.temp.name})
        self.storage_path = str(Path(self.temp.name) / 'wallet')
        db = WalletDB('', storage=WalletStorage(self.storage_path), upgrade=True)
        # Published Electrum test vector; no production material.
        key = keystore.from_master_key('zpub6nsHdRuY92FsMKdbn9BfjBCG6X8pyhCibNP6uDvpnw2cyrVhecvHRMa3Ne8kdJZxjxgwnpbHLkcR4bfnhHy6auHPJyDTQ3kianeuVLdkCYQ')
        db.put('keystore', key.dump())
        db.put('wallet_type', 'standard')
        self.wallet = Standard_Wallet(db, config=config)
        self.wallet.synchronize()
        self.wallet._up_to_date = True
        self.addr = self.wallet.get_receiving_addresses()[0]
        self.header = dict(version=1, prev_block_hash='00'*32, merkle_root='00'*32,
                           timestamp=1, bits=1, nonce=1, block_height=100)
        self.tip = 'ab'*32
        self.chain = SimpleNamespace(height=lambda: 105, get_hash=lambda h: self.tip,
                                     read_header=lambda h: self.header)
        self.histories = {}
        self.mutate = None

        async def history(sh):
            await asyncio.sleep(0)
            if self.mutate:
                mutate, self.mutate = self.mutate, None
                mutate()
            return self.histories.get(sh, [])

        self.interface = SimpleNamespace(blockchain=lambda: self.chain,
                                         get_history_for_scripthash=history)
        self.connected = True
        self.network = SimpleNamespace(interface=self.interface, blockchain=lambda: self.chain,
            is_connected=lambda: self.connected, get_server_height=lambda: 105,
            get_local_height=lambda: 105, bhi_lock=util.AsyncPriorityLock(),
            config=SimpleNamespace(NETWORK_SKIPMERKLECHECK=False))
        self.wallet.network = self.network
        adb = self.wallet.adb
        adb.network = self.network
        sync = Synchronizer.__new__(Synchronizer)
        sync._init_done = True
        for name in ('_adding_addrs', 'requested_addrs', '_handling_addr_statuses',
                     'requested_histories', 'missing_txs', 'requested_tx', '_stale_histories'):
            setattr(sync, name, set())
        sync.status_queue = asyncio.Queue()
        sync.interface = self.interface
        spv = SPV.__new__(SPV)
        spv.wallet = adb
        spv.requested_merkle = set()
        spv.merkle_roots = {}
        spv.interface = self.interface
        spv.blockchain = self.chain
        adb.synchronizer = sync
        adb.verifier = spv

    async def asyncTearDown(self):
        util.callback_mgr.clear_all_callbacks()
        util._asyncio_event_loop = None
        self.temp.cleanup()

    def deposit(self, spent=False):
        script = bitcoin.address_to_script(self.addr).hex()
        # A synthetic coinbase transaction, parsed by native Transaction.
        raw = ('0100000001' + '00'*32 + 'ffffffff020101ffffffff01' +
               (100).to_bytes(8, 'little').hex() + bytes([len(bytes.fromhex(script))]).hex() + script + '00000000')
        tx = Transaction(raw)
        txid = tx.txid()
        self.header['merkle_root'] = txid
        _verify_tx_is_in_block(txid, [], 0, self.header, 100)
        db = self.wallet.db
        db.add_transaction(txid, tx)
        db.add_txo_addr(txid, self.addr, 0, 100, True)
        db.set_addr_history(self.addr, [(txid, 100)])
        self.wallet.adb._history_local[self.addr] = {txid}
        db.add_verified_tx(txid, util.TxMinedInfo(_height=100, timestamp=1, txpos=0,
                                                header_hash=hash_header(self.header)))
        self.histories[bitcoin.address_to_scripthash(self.addr)] = [dict(tx_hash=txid, height=100)]
        if spent:
            spending_tx = Transaction('0100000001' + bytes.fromhex(txid)[::-1].hex() +
                '0000000000ffffffff01' + (90).to_bytes(8, 'little').hex() +
                '016a00000000')
            spending = spending_tx.txid()
            self.spending = spending
            db.add_txi_addr(spending, self.addr, txid+':0', 100)
            db.add_transaction(spending, spending_tx)
            db.set_addr_history(self.addr, [(txid, 100), (spending, 0)])
            self.histories[bitcoin.address_to_scripthash(self.addr)].append(dict(tx_hash=spending, height=0))
            self.wallet.adb.unconfirmed_tx[spending] = 0
            self.wallet.adb._history_local[self.addr].add(spending)
        self.wallet.synchronize()
        self.wallet.adb.synchronizer._adding_addrs.clear()
        return txid

    async def test_complete_native_outputs_including_spent(self):
        self.deposit(spent=True)
        value = await module.snapshot(self.wallet)
        self.assertEqual(value['processed_height'], 105)
        self.assertEqual(value['processed_hash'], self.tip)
        self.assertEqual(len(value['coins']), 1)
        self.assertEqual(value['coins'][0]['confirmations'], 6)
        self.assertEqual(value['coins'][0]['spentBy'], self.spending)

    async def test_native_priority_lock_contention_and_release(self):
        lock = self.network.bhi_lock
        self.assertIsInstance(lock, util.AsyncPriorityLock)
        async with lock(priority=BHI_LOCK_PRIO_HIGH):
            task = asyncio.create_task(module.snapshot(self.wallet))
            await asyncio.sleep(0)
            self.assertFalse(task.done())
        result = await asyncio.wait_for(task, 2)
        self.assertTrue(result['complete'])
        self.assertFalse(lock.locked())
        # The held header lock plus both snapshot acquisition barriers.
        self.assertEqual(lock._num_ever_acquired, 3)

    async def test_native_priority_lock_released_after_failure(self):
        self.wallet.adb.synchronizer._init_done = False
        with self.assertRaises(util.UserFacingException):
            await module.snapshot(self.wallet)
        self.assertFalse(self.network.bhi_lock.locked())
        self.wallet.adb.synchronizer._init_done = True
        self.assertTrue((await module.snapshot(self.wallet))['complete'])

    async def test_native_plugin_command_wallet_path_dispatch(self):
        selected = []

        def get_wallet(path):
            selected.append(path)
            return self.wallet if path == self.storage_path else None

        daemon = SimpleNamespace(config=self.wallet.config, get_wallet=get_wallet,
            _plugins=SimpleNamespace(get_plugin=lambda name: object()))
        commands = Commands(config=self.wallet.config, network=self.network, daemon=daemon)
        result = await commands.mesh_deposit_snapshot(wallet_path=self.storage_path)
        self.assertEqual(selected, [self.storage_path])
        self.assertTrue(result['complete'])
        self.assertEqual(result['version'], 1)
        with self.assertRaises(util.UserFacingException):
            await commands.mesh_deposit_snapshot(wallet_path=self.storage_path + '-unloaded')

    async def test_native_address_allocation_survives_reload(self):
        first = module.allocate(self.wallet, 'mesh-account-fixture-1')
        second = module.allocate(self.wallet, 'mesh-account-fixture-2')
        self.assertNotEqual(first['address'], second['address'])
        storage = WalletStorage(self.storage_path)
        db = WalletDB(storage.read(), storage=storage, upgrade=True)
        restored = Standard_Wallet(db, config=self.wallet.config)
        self.assertIn(first['address'], restored.get_receiving_addresses())
        self.assertEqual(restored.get_label_for_address(first['address']), 'mesh-account-fixture-1')
        self.assertEqual(module.identity(restored), first['wallet_id'])

    async def test_delayed_proof_with_current_headers_rejected(self):
        txid = self.deposit()
        self.wallet.db.remove_verified_tx(txid)
        self.wallet.adb.unverified_tx[txid] = 100
        with self.assertRaises(util.UserFacingException):
            await module.snapshot(self.wallet)

    async def test_unprocessed_history_with_current_headers_rejected(self):
        self.histories[bitcoin.address_to_scripthash(self.addr)] = [dict(tx_hash='ab'*32, height=100)]
        with self.assertRaises(util.UserFacingException):
            await module.snapshot(self.wallet)

    async def test_reorg_during_history_refresh_rejected(self):
        self.deposit()
        self.mutate = lambda: setattr(self, 'tip', 'ef'*32)
        with self.assertRaises(util.UserFacingException):
            await module.snapshot(self.wallet)

    async def test_stale_canonical_proof_rejected(self):
        self.deposit()
        self.header['nonce'] = 2
        with self.assertRaises(util.UserFacingException):
            await module.snapshot(self.wallet)

    async def test_startup_disconnect_and_pending_notification(self):
        for defect in ('startup', 'disconnected', 'notification', 'held'):
            with self.subTest(defect=defect):
                self.wallet.adb.synchronizer._init_done = defect != 'startup'
                self.connected = defect != 'disconnected'
                if defect == 'notification':
                    self.wallet.adb.synchronizer.status_queue.put_nowait('pending')
                if defect == 'held':
                    self.wallet.adb._held_txs['ab'*32] = object()
                with self.assertRaises(util.UserFacingException):
                    await module.snapshot(self.wallet)
                while not self.wallet.adb.synchronizer.status_queue.empty():
                    self.wallet.adb.synchronizer.status_queue.get_nowait()
                self.wallet.adb._held_txs.clear()
        self.connected = True
        self.assertTrue((await module.snapshot(self.wallet))['complete'])


if __name__ == '__main__':
    unittest.main()
