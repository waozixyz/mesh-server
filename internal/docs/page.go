package docs

const PageHeader = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Mesh · Node usage</title>
<style>
* { box-sizing: border-box }
body {
  margin: 0;
  background: #f8f5ee;
  color: #163b37;
  font: 16px/1.5 system-ui, sans-serif;
  font-variant-numeric: tabular-nums;
}
main { max-width: 940px; margin: auto; padding: clamp(16px, 5vw, 56px) 16px }
header, nav, .title, footer, .row { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap }
header { margin-bottom: 24px }
h1, h2, p, dl, dd { margin: 0 }
h1 { font: bold 40px/1.2 Georgia, serif; letter-spacing: -1.5px }
h2, summary { font-size: 18px; font-weight: 650 }
nav, footer, small, dt, .note { font-size: 14px; color: #546863 }
nav { gap: 20px }
a { color: #12655d; text-underline-offset: 4px }
a:hover, summary:hover { color: #a14410 }
section, details { background: #fffefa; border: 1px solid #deded2; border-radius: 16px; padding: clamp(16px, 3.5vw, 30px) }
.activity { background: #133f3c; border: 0; color: #fffdf5 }
.activity small, .activity dt { color: #c0dbd3 }
.periods { display: grid; grid-template-columns: repeat(3, 1fr); margin-top: 24px }
.periods div + div { padding-left: clamp(10px, 4vw, 44px); border-left: 1px solid #426660 }
.periods dd { font-size: clamp(26px, 6vw, 56px); font-weight: 550; line-height: 1.25; letter-spacing: -.04em; overflow-wrap: anywhere }
.panels { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; margin: 16px 0 }
.row { margin-top: 14px; gap: 4px 12px }
.row dd { font-weight: 650; overflow-wrap: anywhere }
meter { display: block; width: 100%; height: 14px; margin-top: 16px; accent-color: #187268 }
meter::-webkit-meter-bar { background: #e2ece7; border: 0 }
meter::-webkit-meter-optimum-value { background: #187268 }
.warning, .warning dt { color: #a14410 }
details { padding-block: 18px }
summary { cursor: pointer }
details p, .endpoint { margin-top: 12px; font-size: 14px }
.endpoint { border-top: 1px solid #deded2; padding-top: 12px; overflow-wrap: anywhere }
.endpoint p { margin: 4px 0; color: #546863 }
code, pre { font: 14px/1.6 ui-monospace, monospace }
pre { overflow: auto; padding: 14px; background: #f8f5ee }
footer { margin-top: 20px }
@media (max-width: 660px) {
  .panels { grid-template-columns: 1fr }
  .periods dt { font-size: 12px }
  .periods { margin-top: 16px }
  nav { gap: 14px }
}
</style>
</head>
<body>
<main>
<header>
<h1 class="title"><svg width="36" height="36" viewBox="0 0 36 36" aria-hidden="true" fill="#187268">
<path d="M6 23 15 6 30 14 21 30Z M6 23 30 14 M15 6 21 30" fill="none" stroke="currentColor" stroke-width="2"/>
<circle cx="6" cy="23" r="4"/><circle cx="15" cy="6" r="4"/><circle cx="30" cy="14" r="4"/><circle cx="21" cy="30" r="4"/>
</svg>Mesh</h1>
<nav aria-label="Node links"><a href="/openapi.json">OpenAPI</a><a href="/healthz">Health</a><a href="/readyz">Readiness</a></nav>
</header>
`

const StatsUnavailable = `<p role="status">Stats are temporarily unavailable.</p>`

const StatsFormat = `<section class="activity" aria-labelledby="active">
<div class="title"><h2 id="active">Active users</h2><small>%d registered</small></div>
<dl class="periods">
<div><dt>Last 24 hours</dt><dd>%d</dd></div>
<div><dt>Last 7 days</dt><dd>%d</dd></div>
<div><dt>Last 30 days</dt><dd>%d</dd></div>
</dl>
</section>
<div class="panels">
<section>
<h2>Storage</h2>
<dl>
<div class="row"><dt>Database</dt><dd>%s</dd></div>
<div class="row"><dt>Available</dt><dd>%s</dd></div>
</dl>
<meter aria-label="Database storage used" value="%.8f"></meter>
</section>
<section>
<div class="title"><h2>Traffic</h2><small>Since restart</small></div>
<dl>
<div class="row"><dt>Sync requests</dt><dd>%d</dd></div>
<div class="row%s"><dt>Rate-limited requests</dt><dd>%d</dd></div>
</dl>
%s</section>
</div>`

const SpamWarning = `<p class="note warning">Possible spam or repeated retries.</p>`

const PageFooter = `
<details>
<summary>API reference</summary>
<p><a href="https://git.waozi.xyz/ziran/mesh-server/src/branch/master/docs/developer-quickstart.md">Developer quickstart</a> · <a href="/openapi.json">Full OpenAPI specification</a></p>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/apps</code><p>Lists registered apps, collection prefixes, visibility classes, and capabilities.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/apps</code><p>Registers or updates an app when the admin token is set and <code>X-Mesh-Admin</code> matches it. <code>X-Ksync-Admin</code> remains accepted for compatibility.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/sync/challenge?user_id=&lt;sha256-public-key-hex&gt;</code><p>Issues a single-use 32-byte challenge nonce encoded as lowercase hex.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/sync/login</code><p>Verifies the challenge signature and returns a cacheable bearer token plus server clock time.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/sync/ws</code><p>Upgrades to a WebSocket event stream authenticated with <code>Authorization: Bearer &lt;token&gt;</code>, or browser subprotocols <code>mesh-sync-v1, bearer.&lt;token&gt;</code>.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/sync</code><p>Applies typed local changes or stores an encrypted envelope, then returns remote changes newer than the requested server version.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/sync/diagnostics</code><p>Returns bearer-authenticated sync state, table counts, compaction position, legacy client hints, and recent sync audit metadata.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/node/pairing/invites</code><p>Creates a short-lived signed pairing payload with explicit replication scope.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/node/pairing/accept</code><p>Verifies and consumes a pairing invite, then pins the peer identity and approved scope.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/node/pairing/complete</code><p>Authenticates the accepting node back to the inviter and completes reciprocal trust.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/node/peers</code><p>Lists paired nodes and their approved addresses and replication policies.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/namespaces</code><p>Creates a local trust-space authority for signed mesh-native names.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/namespaces/claims</code><p>Signs or updates a name claim in a locally controlled trust space.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/namespaces/resolve</code><p>Resolves a trust-space name to signed service endpoints.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/node/mesh/export</code><p>Exports policy-filtered signed app manifests, encrypted records, deletion tombstones, and names to an authenticated peer node.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/node/mesh/import</code><p>Verifies and imports policy-filtered app manifests, encrypted records, deletion tombstones, and names from an authenticated peer node.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/issuer</code><p>Returns the configured token issuer key.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/products</code><p>Lists configured token products and direct payment prices when direct purchases are enabled.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/balance</code><p>Returns the bearer-authenticated account's token balance computed from signed ledger events.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/activity</code><p>Returns the account's Dew balance and full newest-first activity history across every app for the profile's Dew screen.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/tokens/spend</code><p>Debits tokens with app policy and idempotency enforcement.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/tokens/gifts</code><p>Sends Dew to a friend; the debit and the friend's credit commit together.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/rewards</code><p>Lists the game rewards the node gives and their Dew.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/rewards</code><p>Claims a game reward for the account; each reward credits an account once.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/tokens/purchases/monero/invoices</code><p>Creates a bearer-authenticated invoice for a configured token product.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/purchases/monero/invoices/{id}</code><p>Returns invoice status and settles a confirmed payment against the authenticated account.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/purchases/monero/address</code><p>Returns the authenticated account's permanent Monero purchase address.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/purchases/monero/address/{recipient}</code><p>Resolves an alias or public ID and returns the recipient's permanent Monero gift address.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/tokens/purchases/monero/deposits</code><p>Returns the authenticated account's detected and credited Monero deposits.</p></div>
<div class="endpoint"><strong>GET/POST</strong> <code>/api/v1/account/app-grants</code><p>Lists or creates bearer-authenticated grants for sharing registered app collection prefixes across apps.</p></div>
<div class="endpoint"><strong>GET</strong> <code>/api/v1/account/app-records</code><p>Returns encrypted records from a granted collection prefix for cross-app use.</p></div>
<div class="endpoint"><strong>GET/POST</strong> <code>/api/v1/friends</code><p>Bearer-authenticated friend requests, accepted friends, and app-neutral shared profile stats.</p></div>
<div class="endpoint"><strong>GET/POST</strong> <code>/api/v1/publications</code><p>Publishes level collections and finds the newest public ones or the ones an author lets the caller see.</p></div>
<div class="endpoint"><strong>GET/DELETE</strong> <code>/api/v1/publications/{id}</code><p>Fetches a visible publication with its document, or lets its author unpublish it.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/account/delete</code><p>Deletes all remote data for the signed sync account without uploading the private key. It is kept on hold for 30 days, restorable with the same key, then deleted permanently.</p></div>
<div class="endpoint"><strong>DELETE</strong> <code>/api/v1/account</code><p>Legacy signed deletion endpoint kept for older clients.</p></div>
<div class="endpoint"><strong>POST</strong> <code>/api/v1/account/delete-with-key</code><p>Puts the account on a 30-day hold after verifying a fresh deletion signature for an encrypted export or checking a legacy plaintext export.</p></div>
<h3>Signed requests</h3>
<pre>mesh-sync-v1
&lt;HTTP_METHOD&gt;
&lt;HTTP_PATH&gt;
&lt;sha256 hex of exact raw request body bytes&gt;
&lt;challenge nonce hex&gt;</pre>
<p>Send <code>X-Mesh-User</code>, <code>X-Mesh-Signature</code> and <code>Content-Type: application/json</code>.</p>
</details>
<footer><span>&copy; 2026 <a href="https://ziran-lang.org">Ziran</a></span><a href="https://git.waozi.xyz/ziran/mesh-server">Source code</a></footer>
</main>
</body>
</html>`
