# Implementation plan

1. Define validated YAML and environment configuration, embedded assets, and the shared manager runtime. Ship an interactive terminal client and an OpenAI-compatible inference client.
2. Connect Telegram long polling with persistent update deduplication, authorization, per-chat asynchronous reply queues, and command handling.
3. Build the SQLite conversation store, scoped search and selective recall, rolling summaries, deletion, and event-backed dashboards.
4. Implement personality-weighted behavior, availability, contextual examples, and a persisted opt-in scheduler.
5. Exercise the normal entry points and edge cases with mock inference, test servers, and temporary databases. Package the application and document live setup.
