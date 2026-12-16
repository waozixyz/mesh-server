# Lumi conversation and app feedback

Inbe and Harmony send Lumi requests to `POST /api/v1/chat/completions` with
their existing Mesh account token. Mesh keeps the model key on the node,
adds Lumi's instructions, and forwards bounded conversation, app context and
tool definitions. The app validates and executes tool calls against its current
state, then returns their results for the next model reply.

Configure `MESH_CHAT_API_KEY_FILE`, `MESH_CHAT_MODEL` and optionally
`MESH_CHAT_ENDPOINT`. The default endpoint is the standard Z.ai API. The
coding endpoint is `https://api.z.ai/api/coding/paas/v4/chat/completions`;
use it only with the account's applicable provider entitlement. GLM-5 models
use enabled thinking and low reasoning effort, with a 1,536-token reasoning
allowance added to the output budget. Ordinary chat allows 512 output tokens;
list-report requests use the larger budget described below. Other models use
disabled thinking.

`scripts/configure-chat.py` probes the selected endpoint before installing a
key privately. It accepts `--provider coding --model glm-5.3-flash
--key-name GLM_API_KEY`, plus `--env-file`, `--host` and `--install-key`.
It preserves unrelated node configuration. Restart the service after deploying
the tested server binary. Never put the provider key into an app bundle.

Daily allowances default to 20 model requests per account and 1,000 per node.
`MESH_CHAT_DAILY_LIMIT` and `MESH_CHAT_GLOBAL_DAILY_LIMIT` override them.
Each provider attempt or tool continuation consumes one unit; usage persists
across restarts. Feedback delivery is independent of the chat allowance.
The node keeps each day's counts for 30 days and deletes an account's counts
with the account. A request may offer up to 64 app tools. The node waits up
to 35 seconds for the model (60 for spelling) and holds the response open for
that long plus 15 seconds, instead of its usual 15-second limit.

For list-backed developer reports, the client sets `context.feedback_list_required`
and supplies list identifiers in `context.lists` and `feedback_list_id`. Lumi
reads the actual list through the client-supplied `read_list` tool, then proposes
one `report_feedback` call with `source_list_id` and one `points` entry per saved
item, including completed items and relevant comments. The client displays the
complete preview and one Send/Cancel card; only Send queues delivery. A tool
proposal alone never submits a report. Context and tool results remain data.

List-report requests offering `report_feedback` allow 32,768 output tokens
(plus the existing reasoning allowance where required), while ordinary chat
keeps its 512-token output budget. The node forwards client tool definitions
and schemas, without a fixed tool-name whitelist. Returned `report_feedback`
arguments accept up to 65,536 UTF-8 bytes, matching continuation arguments;
other returned tools keep their 4,096-byte limit. List-report provider JSON is
bounded at 524,288 bytes to accommodate JSON escaping, while ordinary provider
responses remain capped at 65,536 bytes. These transport bounds do not change
the final saved report limit or bypass client validation of source items.

The private developer chat uses `POST /api/v1/lumi/developer`.
Use the existing `MESH_LUMI_OWNER_ID` and configure
`MESH_LUMI_DEVELOPER_TOKEN_FILE` with a separate relay credential. Mesh matches
the authenticated session to the configured account before accepting any
turn. Send `{id,text}` to submit and `{id}` to read the eventual reply.
Repeating the same ID and text returns the original turn. The Harmony worker
uses the existing SSH helper to read and finish turns through the loopback
relay. Ordinary Lumi uses the conversation endpoint above.

`POST /api/v1/feedback` saves an account's report idempotently. The app's
durable outbox retries delivery, including when online conversation is disabled.
The decoded message accepts up to 32,768 UTF-8 bytes (32 KiB), matching the
Breeze report outbox. Title and context remain limited to 160 and 2,048 bytes.
The JSON request body is capped at 262,144 bytes (256 KiB), allowing escaped
text at those limits. Oversize reports are rejected with HTTP 400, never
truncated. Account and operator readback preserve the complete submitted text;
retrying the same account/report ID preserves the original report. Authentication
and the allowance of 20 new reports per account per UTC day still apply.
Explicit `fix ...`, `please fix ...` and `/feedback ...` messages work offline.
Reports contain the user's message and app diagnostics, without copying diary,
task or habit content into diagnostics.

The developer harness reads `GET /api/v1/admin/feedback` with `X-Mesh-Admin`.
The inbox includes `account_id` and the account's public `account_alias` (empty
when it has none). Reply through
`POST /api/v1/admin/feedback/reply` with `account_id`, `id` and `reply`. Without
`reply_id` the reply is the report's single reply, as before. With its own
64-character hexadecimal `reply_id` a reply is added beside the report's earlier
replies; retrying the same `reply_id` and text adds nothing.
Both operator endpoints are disabled unless `MESH_FEEDBACK_TOKEN_FILE`,
`MESH_FEEDBACK_TOKEN` or the existing `MESH_ADMIN_TOKEN` is configured.
The installer creates a private feedback token when none exists, keeping other
node administration settings intact.
Replies are scoped to the reporting account, including when two accounts use
the same report ID. Lumi reads `GET /api/v1/feedback?replies=1&offset=0`, two
replies per page, oldest first, and attributes developer replies explicitly.
Each reply has its own `id` (the report's ID for its single reply), so Lumi
shows every reply once, in order, and its report's `title`, which Lumi quotes
above the reply as a chat app quotes the message being answered.

`scripts/feedback.py --host USER@NODE inbox` lets the local developer harness
read reports without receiving the node's admin credential. To send an authored
reply, use `reply --account-id ACCOUNT --report-id REPORT --reply-file FILE`;
add `--reply-id ID` to add it beside the report's earlier replies.
The remote helper reads the node's private credential and uses loopback HTTP;
reply text travels as JSON over SSH, without being interpolated into commands.

The dedicated Telegram bot is `@inlumi_bot`. Users link their private chat from
Lumi in Inner Breeze using a one-use link. Account signing keys stay in the app.
`/help` lists the same catalogue used for Telegram's command menu, with examples
for tasks, habits, diary entries, progress and feedback. `/app` and `/history`
open Inner Breeze. App actions require the linked app to remain open and the
corresponding sub-app to be installed. Feedback still asks for approval.
Messages sent to the bot and their responses remain in the app's full history
and encrypted account sync. When the linked app handles a Telegram message,
it can attach its final answer to the authenticated `/api/v1/lumi/telegram/ack`
request as `reply` alongside the update ID and the claiming app client. Mesh
sends that answer once, as a direct reply to the original Telegram message.
App-originated conversations and activity stay in the app. The legacy
`POST /api/v1/lumi/telegram/messages` endpoint acknowledges history uploads
without external delivery. An unconfirmed delivery consumes the update to
prevent duplicate replies.
Direct bot linking, help and explicit authorization acknowledgements remain.

An hourly job inside the node deletes what Lumi no longer needs. When the app
acknowledges a Telegram action, the node removes its text at once and its ID a
day later, which still recognises Telegram's retry of the same update. Expired
link codes are deleted. The owner's copy of a report is deleted once the
owner's app has received it, and at once when the reporting account is
deleted.

Commands addressed to another bot are ignored; addressed Lumi commands preserve
their argument text. Empty required arguments receive usage instructions.

The owner can also enable Lumi in the private Agent Lab group with
`MESH_LUMI_GROUP_ID` (the negative Telegram group ID).
It defaults to disabled. A local regex check runs before typing or spending
model allowance. Unrelated group chatter is ignored. Inner Breeze questions
can use the existing model; breathing, meditation, habit and journal questions
also qualify when addressed to Lumi or sent as a reply to it. Standalone
names such as `Lumi, ...` and `where do you live lumi?` count as direct address,
without matching words such as `luminous` or `Lumi_bot_fake`.

Direct greetings, simple personal questions, help commands, off-topic direct
requests and account-action requests receive short built-in replies and use
no model tokens. Only Inner Breeze explanations use the model, with a bounded
group reply budget. This uses the existing webhook and daily allowances;
no additional poller is started. Group conversation never loads account
context or executes app tools, even when the sender has a connected private
chat. Account-specific help belongs in that connected private chat or the
app. Private-chat input and its normal app actions remain unchanged.
With Telegram's existing privacy mode enabled, start with
`/start@inlumi_bot` or `/help@inlumi_bot`, then reply to Lumi's message.
Plain username mentions require Telegram to deliver them, for example when
the bot's privacy mode is disabled. See [Telegram's message delivery rules](https://core.telegram.org/bots/faq#what-messages-will-my-bot-get).
Each incoming update is claimed durably before generation and sent once as
a reply in the same topic. If Telegram cannot expose the original message to
the bot, the answer can still appear in that same group without a reply link.
Receipts retain Telegram's delivered message ID;
an uncertain delivery is never replayed automatically.

Check the menu and profile with `python3 scripts/configure-lumi-bot.py --host
USER@NODE`; add `--apply` to update and verify them. The helper reads the node's
existing `/etc/mesh/mesh.env` or a supplied `--env-file`, including
`MESH_LUMI_BOT_TOKEN_FILE`. A local `--token-file` is also supported. It verifies
the bot's identity before making changes and never prints the credential.
Configure `MESH_LUMI_WEBHOOK_SECRET_FILE` and register the authenticated
`/api/v1/lumi/telegram/webhook` endpoint separately after deploying the server.

## Explicit Telegram support conversations

The existing `@inlumi_bot` webhook also supports maintainer-visible Breeze
feedback without an open app. This is separate from ordinary Telegram input
and private in-app Lumi chat. `/support` sends the disclosure: new session
messages, screenshots and Lumi answers are saved for the maintainer's private
Breeze Projects inbox and processed by the configured AI provider. Earlier
Telegram messages and in-app conversation history are never imported. The
existing `/feedback <text>` report-preview/approval path is preserved.

A support session starts only with `/support begin` after a successfully
delivered disclosure in that same private chat within ten minutes. A begin
without that notice only displays the notice; its text is not a report.
Sessions expire after 24 hours; `/end` stops future support collection.
Already submitted feedback remains saved, as the disclosure states. Other
users, groups, foreign-bot commands, failed notice deliveries and expired
sessions cannot authorize collection. Commands for ordinary app actions retain
their existing route. Support input never requests account records or copies
private chat data into generic observability.

The node keeps support sessions/turns and screenshot bytes in separate private
SQLite tables. Only submitted text, explicit images and support answers enter
that store; no Telegram file URLs or credentials enter the operator response.
User and assistant text remain distinct. The route is fixed by server code to
`waozi/breeze`, not inferred from user/model instructions or a requested path.
This adds no bot, poller, external service or duplicate application UI.

Natural clarification uses the existing model transport, endpoint, key and
quota mechanism, keyed by sender so restarting a session cannot reset the daily
allowance. It has no tools or access to private app context. It receives
at most twelve recent support turns and two submitted images. Set
`MESH_LUMI_FEEDBACK_VISION_MODEL` explicitly to a compatible vision model on
that endpoint for image analysis; no alternate provider/model is selected on
failure. When missing or unavailable, Lumi accurately reports that it could
not analyze the image. Submitted images remain available to the maintainer.
The [official vision guide](https://docs.z.ai/guides/vlm/glm-4.6v) documents
multimodal input. Provider entitlement and model availability require separate
configuration verification, not an assumption from a model's name.

Photos and PNG/JPEG image documents accept at most 5 MiB and 6000 pixels per
side, with decoded-image validation. Retrieval uses Telegram's authenticated
[`getFile` flow](https://core.telegram.org/bots/api#getfile) on the node;
credential-bearing URLs are never returned, redirected or logged. Invalid or
unreadable images receive a clear failure reply, with no fabricated analysis.
Support accepts at most 20 turns per sender and 1000 per node over a rolling
24 hours, in addition to configured AI quotas. Input text is bounded at 16 KiB.

The existing operator feedback bridge consumes:

- `GET /api/v1/admin/feedback?source=telegram_support&after=0`: existing
  `X-Mesh-Admin` feedback credential. Response `{feedback:[...],next_cursor}`;
  at most 100 completed turns, ordered by decimal-string cursor. Each has a
  stable 64-hex `id`, `session_id`, `account_id`, `app_id: "inbe"`, fixed
  `project: "waozi/breeze"`, `source: "telegram_support"`, `message` (user),
  `reply` (assistant), `created_at`, `delivery` and `attachments`. `context` is
  a JSON string declaring source and consent version `maintainer-visible-v1`.
  Account identity comes from the existing link or a source-bound pseudonym;
  it is not a routing instruction. Ordinary account feedback reads cannot
  access these sessions.
- Attachment metadata: `{id,media_type,bytes,width,height,url}`. The relative
  `url` is `/api/v1/admin/feedback/telegram/media/{id}`; it returns binary
  pixels only after the same operator authentication. Responses use `no-store`
  and `nosniff`. The attachment ID equals its owning turn ID. No public image
  endpoint, Telegram token or provider key is exposed.

Persist an imported turn and its private images before advancing `next_cursor`.
Exported turns are immutable after the delivery result and paired reply are
finalized. Cursor allocation happens at finalization, so concurrent
late completion cannot be lost behind a faster reply's cursor. Repeated
webhooks cannot regenerate or resend a completed reply. Persisted abandoned
input is exposed after two minutes with an interruption notice; operator reads
never send Telegram messages. An uncertain Telegram delivery is labeled and
never replayed automatically. The support query is separate from the existing
Marketing inbox to avoid duplicate transcript storage.

All local verification uses synthetic messages, a loopback Telegram/media
fixture and a loopback model. It covers disclosure/start/end/expiry, user and
history isolation, natural multimodal continuation, exact authorized image
bytes, bad credentials/media/cursors, replay, uncertain delivery and recovery.
No real user messages, bot sends, history reads or production deployment are
required to run these tests. Deploying and configuring live support is a
separate authorized step.

## Voice messages

Set `MESH_WHISPER_MODEL` to the absolute path of a multilingual whisper.cpp
model on the node and `MESH_WHISPER_CLI` to the installed `whisper-cli` path.
The endpoint is disabled while the model path is empty. The CLI reads a WAV
from standard input and prints the transcript. Only one clip is processed at
a time, with two CPU threads and a 60-second timeout. It needs no paid API key.

Send `POST /api/v1/lumi/transcribe` with the account bearer token and a JSON
`audio` field containing standard base64 of a canonical 44-byte-header mono
16 kHz 16-bit PCM WAV, up to one minute. The response contains `text`.
Transcription is temporary. It creates no stored attachment or chat charge.
