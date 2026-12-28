# MiddleManagement

MiddleManagement is a fictional AI parody for Telegram and the terminal. He manages infrastructure engineers, takes a keen interest in successes after the fact, and is making good progress on CARM.

The bot uses Go 1.27, SQLite and an existing OpenAI-compatible inference server. The default profile targets Qwen3.5-9B with one in-flight request, a maximum context of 8,192 tokens, up to 300 generated tokens, and thinking disabled through llama.cpp chat-template arguments.

New conversations default to Dutch. Clear English messages get an English reply, and short follow-ups use the chat's most recent conversation language.

## Try it locally

Install [Go 1.27.5](https://go.dev/dl/) or a newer supported patch. With an inference server listening on port 8081:

```sh
go run ./cmd/manager --interactive --config config.example.yml
```

Try “We fixed validator failover over the weekend”, “Can you approve tonight's Kubernetes upgrade?” or “Wat is CARM eigenlijk?”. Use `/help` for commands and `/quit` to exit. The terminal transcript uses its own SQLite scope. To use your own endpoint by default, copy `config.example.yml` to `config.yml`, edit the inference settings, and run `go run ./cmd/manager --interactive`.

Use `--mock` only for a credential-free smoke test. It repeats a canned reply for each language:

```sh
MM_DATABASE=:memory: go run ./cmd/manager --interactive --mock
```

## Connect an existing llama.cpp server

1. Set `MM_INFERENCE_ENDPOINT` to the server's base URL including `/v1`, such as `http://localhost:8081/v1` or `http://your-inference-host:8081/v1`. The app appends `/chat/completions`.
2. Read `GET /v1/models` on that server and set `MM_INFERENCE_MODEL` to the returned model ID. If authentication is enabled, supply its bearer key in `MM_INFERENCE_API_KEY`.
3. Check that the existing server provides at least 8,192 tokens **per request slot**. A server with 48 slots can still have a smaller per-slot context, depending on how it was configured. If needed, lower `MM_BUDGET_CONTEXT`, `MM_BUDGET_CURRENT` and the optional context budgets to fit the server. Keep enough room for the character instructions and output. See the [llama.cpp server documentation](https://github.com/ggml-org/llama.cpp/blob/master/tools/server/README.md).
4. Keep `MM_INFERENCE_THINKING=template` for Qwen templates that support `chat_template_kwargs.enable_thinking`. For another OpenAI-compatible provider, use `effort` if it accepts `reasoning_effort: none`, or `off` to omit both request extensions.

The app uses one generation request per normal reply. It reduces context and tries again once if the server rejects the context length. Transient errors have bounded retries, and each server attempt has a configurable timeout. Each section is budgeted using UTF-8 byte length as a conservative estimate for Qwen's byte-level tokenizer, with separate allowances for framing, the provider template and output. For custom templates with substantial overhead, raise `budget.reserve` or lower `budget.context`.

## Create a Telegram bot

1. In Telegram, open [@BotFather](https://t.me/BotFather), issue `/newbot`, choose a display name such as **MiddleManagement (AI Parody)**, and choose a unique username ending in `bot`.
2. Copy the token into `MM_TELEGRAM_TOKEN`. Set the description with `/setdescription` so users can see that the account is fictional before interacting. The bot also identifies itself in `/start`.
3. Enter your numeric Telegram user ID in `MM_TELEGRAM_ADMIN_IDS`, for example `[123456789]`. You can obtain your ID without a third-party bot by messaging your new bot and examining the `message.from.id` field in [Telegram's getUpdates response](https://core.telegram.org/bots/api#getupdates) before starting MiddleManagement. Group IDs are in `message.chat.id`.
4. Add the user and chat allowlists for your friends and groups. An empty list admits any otherwise eligible ID. For commands and direct replies only, leave BotFather group privacy enabled. To include ordinary group messages, use `/setprivacy` in BotFather, disable privacy for this bot, then remove and re-add the bot to the group. Set `MM_TELEGRAM_AMBIENT_PERCENT=100` to respond to ordinary messages without the ambient cooldown, or use a lower percentage to sample them with a ten-minute group cooldown. To remove the separate per-user rate limit, set `MM_TELEGRAM_RATE_SECONDS=0`. See [Telegram's group privacy documentation](https://core.telegram.org/bots/features#privacy-mode).
5. Start one polling instance per token. If the token previously belonged to a webhook deployment, remove the old webhook using [deleteWebhook](https://core.telegram.org/bots/api#deletewebhook) before starting long polling.

## Run with Docker Compose

```sh
cp .env.example .env
chmod 600 .env
# Edit .env with your Telegram token, allowed IDs, and inference endpoint.
docker compose up -d --build
docker compose logs -f manager
curl -fsS http://127.0.0.1:8080/healthz
```

The example uses `host.docker.internal` for a server reachable on the Docker host. A server bound only to the host's loopback address is inaccessible from the default bridge on Linux. Use an existing reachable LAN endpoint or configure the server to listen on an interface reachable from the container. Compose stores SQLite in the `manager-data` volume. The health endpoint checks the app and SQLite, so an unavailable inference provider does not cause a restart loop.

For a native bot process, export the environment variables and run `go run ./cmd/manager --config config.example.yml`. Compose loads `.env`; the native process reads its environment. YAML is optional, and `MM_CONFIG` can set its path.

## Run on Docker Swarm

[docker-stack.yml](docker-stack.yml) runs one poller on the node selected by `MM_SWARM_NODE`. Set `MM_SWARM_IMAGE` to an image available on that node and `MM_INFERENCE_ENDPOINT` to a reachable inference server. The stack expects an external volume named `middlemanagement_data` on that node and a Swarm secret named `middlemanagement_telegram_token`. The app reads the token from the mounted secret through `MM_TELEGRAM_TOKEN_FILE`.

Stop any existing poller using the same token before starting the stack. For a directly loaded image, deploy from a manager with `docker stack deploy --resolve-image never -c docker-stack.yml middlemanagement`. The database stays on the selected node, so moving the service to another node also requires moving the volume data.

## Commands

| Command | Behavior |
| --- | --- |
| `/start`, `/help`, `/status` | Introduction, commands, simulated availability |
| `/carm`, `/excuse`, `/meeting` | Generate a progress update, excuse, or agenda |
| `/standup`, `/report`, `/review` | Ask today's priorities, summarize chat achievements, or review the requesting employee |
| `/kpi`, `/promises` | Show counted behaviors, fictional estimates, and open commitments |
| `/memory`, `/forgetme` | Show or delete the requesting user's stored personal notes in the current chat |
| `/lang en` or `/lang nl` | Lock this chat's reply language (overrides detection until `/reset`) |
| `/1on1`, `/praise`, `/retro` | A check-in, a credit-stealing praise, or a retrospective based on this chat's notes |
| `/pause`, `/resume` | Pause or resume managed replies and scheduled messages in this chat |
| `/reset` | Clear this chat's memories, KPIs and settings. The same admin must enter the confirmation code within two minutes |
| `/config`, `/debug` | Show effective non-secret settings and chat state |
| `/schedule on`, `/schedule off` | Opt this chat in or out of proactive messages |

The last four rows are administrator commands. A Telegram group administrator needs to be on the application admin allowlist to use them.

## Tune the character

Use [config.example.yml](config.example.yml) as the reference. Every YAML field has an environment override formed by joining its path with underscores and prepending `MM_`. For example, `personality.technical_competence` becomes `MM_PERSONALITY_TECHNICAL_COMPETENCE`. Lists use YAML syntax such as `[123456789, 987654321]`.

- Personality traits run from 0 to 100. They change the written acting cues and, where relevant, the strategy weights. Lower `credit_stealing` for a more generous manager or raise `technical_competence` for fewer misunderstandings.
- `carm.frequency` sets the chance of a spontaneous CARM cue in eligible situations. The chance rises while the manager is working on CARM and is suppressed if the strategy was used recently. Direct requests about CARM always get an answer.
- Adjust `response.min_ms`, `max_ms`, and `coalesce_ms` for response timing. Good news tends to get a fast reply. Requests for help tend to wait. Follow-ups from the same person in the same chat may share a reply.
- `telegram.wait_notice_percent` controls how often a slow, directly addressed reply gets a short Dutch interjection. It defaults to 25% of eligible replies still pending after four seconds, with a five-minute cooldown per chat. Set it to 0 to turn it off.
- Edit the character in [prompts/manager.txt](prompts/manager.txt) and the English and Dutch examples in [examples/dialogues.tsv](examples/dialogues.tsv). Both are embedded at build time. The bot selects up to three examples per request using language, situation and shared terms.
- To enable proactive messages, set `scheduler.enabled` to true and then run `/schedule on` in each intended chat. Slots vary by weekday, date and chat. The scheduler checks quiet hours in Europe/Amsterdam by default and enforces the daily limit and cooldown across restarts.

## Storage and delivery

Telegram long polling reserves update IDs before queuing work. The bot processes each reserved update at most once, so a sudden exit or a full queue can drop a reply. Scheduled slots are reproducible after a restart during their delivery windows and are claimed in SQLite before sending. A failed or interrupted claimed send is skipped to avoid duplicating a proactive post.

SQLite stores addressed conversations, attributed facts and detected behaviors in chat-scoped records. Recall combines FTS5, importance and recency, with an extractive summary of older facts. Group participants share the group's conversation scope. Personal notes are filtered by author. `/forgetme` removes the user's records and clears generated chat notes and commitments that could have repeated them. It does not erase existing Telegram messages or database backups. Low-importance dialogue rows are pruned once a chat exceeds `storage.max_memories` (default 1000; important facts and summaries are kept), and fulfilled promises older than 90 days are dropped. `/promises` shows how long each open commitment has been outstanding.

In groups, direct delegation goes to the sender of the message the bot replies to. Scheduled posts can ask the group for a volunteer. Neither relies on names from chat history as a group roster.

The counted KPIs are estimates from rule matches on successfully delivered model replies. The dashboard labels CARM progress, leadership visibility and personal contribution as fictional. Model text is sent as plain text and cannot invoke commands or tools.

## Verify

```sh
make fmt
make check
go test -race ./...
```

Tests use temporary SQLite databases, mock inference, and local HTTP servers. Live Telegram delivery requires your BotFather token.

Character quality is checked against `eval/scenarios.tsv` (language, length, and forbidden content such as CARM definitions), each scenario in an isolated in-memory chat:

```sh
go run ./cmd/eval --mock   # credential-free smoke test
go run ./cmd/eval          # against the configured inference server
```
