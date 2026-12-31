# Changelog

## [Unreleased]

- Google Play purchases made on the shared Dew page of Inner Breeze and other apps are credited.
- Account profile icons are public. Lumi receives current portraits for existing conversations.
- A new Mesh logo appears in the header, browser tabs and home screen icons.
- The Mesh website now shows sync between animated islands, with a pause control and reduced-motion support.
- Practice Ember costs 40 Dew once. Packs of 40, 110 and 240 stars cost 20, 50 and 100 Dew respectively.
- Shovey replay accepts valid colored portal crossings and paths cleared by pushing barrels.
- Large encrypted sync batches reuse a prepared database statement to reduce upload time.
- The public node report no longer reads every stored record, so it stops delaying other requests. Repeated database queries reuse their prepared statements.
- Sign in with a password (`account-password-v1`, on by default). The node stores only a hash of the client's proof. See docs/account-passwords.md.
- Google sign-in where the node enables it, passkey-sealed account copies, and sealed account backups the node cannot open.
- Signing out or revoking a device ends its sessions at once, including open sync connections.
- Encrypted account key export and client-signed account deletion.
- For 30 days a deleted account comes back only when its owner asks to restore it; other devices no longer start it again.
- ML-DSA-44 device keys. Ed25519 clients work through December 12, 2027 UTC.
- Bitcoin top-ups through Electrum with confirmation, reorg and spending-hold checks. Off until a wallet is configured.
- A Bitcoin address is handed out without waiting for the wallet's payments, and a replaced payment no longer stops the others.
- Deployments keep the wallet credentials in `/etc/mesh/electrum-wallet` readable by root only.
- Walt Pay top-ups, off by default. See docs/walt-pay.md.
- PayPal top-ups, off until the node has a PayPal app's keys. See docs/paypal.md.
- Telegram Stars and Google Play purchases and refunds settle in the account wallet.
- BTC/USD quotes on the public rates endpoint. A restarted node answers with its saved rates from the first request.
- Shovey Island unlock, a coin log per account at `/api/v1/game-coins`, and one daily Wurm reward per UTC day.
- Lumi transcribes voice messages on the node, reads whole lists, and sends developer reports up to 32 KiB.
- Opt-in Telegram support conversations, with a private feedback inbox in Breeze.
- Hosts are offered only app releases they can run.
- The dashboard shows active users, storage, sync traffic and spam warnings.
- Web sign-in and sync for Shovey and Jungle.
- Upgrades keep the operator's username policy, app IDs and sign-in settings.
- An invalid configured node identity stops startup instead of being replaced.
- The service runs as its own non-root account with a restricted filesystem.
- Daochi is now Mesh at mesh.waozi.xyz. Existing keys, records and clients keep working.
- Development moved to [Gitea](https://git.waozi.xyz/waozi/mesh-server), under BSD-3-Clause.
