# CPACoding — Native CLIProxyAPI v8 Coding Plugin

A native plugin for **CLIProxyAPI v8+** (`management.html`), tailored for coding workflows with Claude Code, Codex CLI, OpenCode, Pi Agent, DeepSeek Harness (`dsh`), and Cursor/Cline. Supports installation via the GitHub Plugin Store and dynamic model pricing sync from `https://models.dev/api.json`.

## Key Features
- **Live Router Topology & Token/Cache Analytics**: Visualizes live request flows to each upstream provider, tracking uncached Input, Output, Cache Read, Cache Write, and Reasoning tokens, Cache Hit Rate, and cost savings by **Model** or **Provider**.
- **Request / Response & Coding Inspector**: Captures payloads directly via plugin hooks and stores them in local SQLite; supports collapsible System Prompts, Tools lists, Tool Calls & Tool Results, Thinking blocks, code/JSON syntax highlighting, frame-by-frame SSE inspection, **Copy cURL**, and cache comparison against the previous request in the same session.
- **Dynamic Model Pricing (`models.dev`)**: Automatically syncs on startup, refreshes every 24 hours or on demand via **Sync models.dev**, while preserving `custom` pricing rules.
- **Combo Router (OmniRoute-style)**: Registers virtual model aliases into `/v1/models` with `priority`, `round-robin`, `weighted`, `random`, `least-cost`, and `fill-first` strategies, drag-and-drop ordering, per-target cooldown tracking, and live testing.
- **Auto Vision Routing**: Automatically detects requests containing images (OpenAI Chat, OpenAI Responses, Anthropic, Gemini) and routes them to a configured vision model chain.
- **Playground**: Compose multi-turn System/User/Assistant conversations, adjust parameters, and declare tools via JSON. Inspect responses, tool calls, payloads, fallbacks, and compare two turns side by side. Tool calls are displayed for inspection only, and costs are estimated when token counts and model pricing are available.
- **CLI Setup (Multilingual EN / 中文 / VI)**: Generates ready-to-use config files and one-line terminal commands for Claude Code, Codex CLI, OpenCode, Pi Agent, DeepSeek Harness (`dsh`), and Cursor/Cline.

## Combo Model List

The plugin persists changes immediately. CLIProxyAPI updates the `/v1/models` list when loading or reconfiguring the plugin. Enabled combo names can be called directly even before the model list refreshes.

The management API uses `POST /combos` to create a new combo and returns HTTP 409 if the name already exists. `PUT /combos` still supports upsert for existing callers. When renaming, pass the current name via `?name=<current-name>`. Renaming to an already-used name returns HTTP 409, and a deleted source name returns HTTP 404. Combos deleted or renamed via the API will not be re-imported under the old name from `model_chains`.

## Install via CLIProxyAPI Plugin Store (GitHub)

```yaml
plugins:
  enabled: true
  dir: "plugins"
  store-sources:
    - "https://raw.githubusercontent.com/Hungs20/cpa-coding/main/plugin-store/registry.json"
  configs:
    cpa-coding:
      enabled: true
      db_path: "plugins/cpa-coding/dashboard.db"
      max_body_kb: 2048
      retention_days: 90
      dashboard_path: "/dashboard"
      dashboard_title: "CPACoding"
      pricing_url: "https://models.dev/api.json"
      pricing_sync_hours: 24
      redact_headers: true
      max_attempts: 3
      retry_statuses: [403, 429, 500, 502, 503]
```

## Local Storage & Privacy

The plugin stores captured request and response payloads—including prompts, code, and tool results—in SQLite. By default, it redacts common authentication headers, caps stored payload size, and prunes logs based on the configured retention period. Keep the SQLite database out of Git and restrict Management API access to authorized users.

## Releases

[GitHub Releases](https://github.com/Hungs20/cpa-coding/releases/latest) provides prebuilt ZIP archives for macOS, Linux, and Windows (both AMD64 and ARM64). `checksums.txt` contains the SHA-256 checksums for all six archives for CLIProxyAPI Plugin Store verification.

## Manual Build

```bash
chmod +x build.sh
./build.sh
```

Place the resulting `cpa-coding.dylib` / `.so` / `.dll` file into CLIProxyAPI's `plugins/<os>/<arch>/` directory and open **CPACoding** in `management.html`.
