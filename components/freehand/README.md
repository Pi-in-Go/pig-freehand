# @pi-in-go/pig-freehand

Pure-Go [PiG](https://github.com/MichaelKinsy/PiG) extension implementing the **Freehand** agent harness from [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442) ([microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

## What it does

- **A1 (Strategy):** Replaces PiG's default system prompt on `before_agent_start` with Freehand's verbatim ~200-word runtime description (`{transcript_path}` and provider-specific `{image_part}` resolved dynamically), with no workflow rules or runtime reminders.
- **A2 (Execution):** Registers a single `bash(command, timeout_s?)` primitive (`bash -lc`, model-controlled timeout in `[1, 86400]` seconds, default `120`, process-group termination on timeout, middle-truncation with full output saved to `<session>/log/outputs/`) and restricts active tools to `["bash"]` on `session_start`.
- **A3 (Memory & Meter):** Cancels automatic threshold compaction (`session_before_compact`), exposes the active conversation history as an editable `<session>/transcript.json` file (with SHA-256 change detection, tail preservation, native image block support, and automatic rollback to `.state/transcript.last_good.json` on malformed JSON), and appends Freehand's one-line `[harness]` resource meter to every tool result alongside a compact live status bar.

## Slash commands

- `/freehand` or `/freehand status` — show current turn, context size, cumulative tokens/cost, elapsed time, session path, and edit count.
- `/freehand transcript` — show the active `transcript.json` path.
- `/freehand reset-meter` — reset session token/cost/time counters.

## Configuration

Set `FREEHAND_SESSION` to choose the session directory (defaults to `<cwd>/.freehand`). Optional `<session>/config.json` keys:

- `workdir` (string) — working directory for `bash`
- `bash_timeout_s` (int, default `120`, range `1..86400`) — default timeout when `timeout_s` is omitted
- `tool_output_max_chars` (int, default `40000`) — middle-truncation threshold
- `status_line` (bool, default `true`) — append the `[harness]` footer after every tool call
- `context_window` (int) — explicit context window size for status-line display
- `pricing_per_token` (object: `input`, `cached_input`, `cache_write`, `output`) — override built-in model list prices
