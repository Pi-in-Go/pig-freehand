# @pi-in-go/pig-freehand

Pure-Go [PiG](https://github.com/MichaelKinsy/PiG) extension implementing the **Freehand** agent harness from [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442) ([microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

## What it does

- **A1 (Strategy):** Uses FreeHand's short runtime description on `before_agent_start` and fills in the active transcript path and PiG image syntax.
- **A2 (Execution):** Exposes one `bash(command, description, timeout_s?)` tool. Commands in the same response run in order. Bash defaults to 120 seconds, accepts 1 to 86,400 seconds per call, and stops when PiG cancels the tool. The collapsed tool card shows the call's description; press Ctrl+O to reveal the raw command. Tool output keeps PiG's normal preview. Full shell output is available under `$FREEHAND_SESSION/log/outputs/` until the session closes.
- **A3 (Memory and meter):** Cancels PiG's automatic compaction and checks the temporary `transcript.json` for edits. Malformed edits restore the previous working context. When the provider rejects an edit with a recognized validation error, Freehand restores the last accepted context and retries through PiG. Accepted edits and meter messages are saved through the PiG SDK in the native session file.

The transcript uses PiG message objects under `items`. To add a PNG, place a block like `{"type":"image","mimeType":"image/png","data":"BASE64"}` in a user message's `content` array. PiG encodes it for the selected provider.

The terminal footer shows the estimated token counts for the same PiG branch before and after Freehand's edits. Both estimates include the shared system prompt and tool declarations. The first row shows the workspace, branch, and session details. The second row shows context estimates, PiG's session usage and cache activity on the left, with the model and thinking level aligned on the right as space permits. The token comparison takes priority in narrow terminals.

## Slash commands

- `/freehand` or `/freehand status` — show current turn, context size, cumulative tokens/cost, elapsed time, session path, and edit count.
- `/freehand transcript` — show the active `transcript.json` path.
- `/freehand reset-meter` — reset session token/cost/time counters.

## Configuration

Freehand creates a private scratch directory in the user's cache when a session starts and recreates it from the active PiG branch on resume. It removes the directory on normal shutdown or session switch. The `/freehand transcript` command reports the active path. PiG's `--no-session` option keeps the conversation and extension entries in memory.

Set options in `freehand.json` under PiG's configuration root, ordinarily `~/.pig`.

The configuration accepts these keys.

- `workdir` (string) — working directory for `bash`
- `bash_timeout_s` (int, default `120`, range `1..86400`) — default timeout when `timeout_s` is omitted
- `tool_output_max_chars` (int, default `40000`) — middle-truncation threshold
- `status_line` (bool, default `true`) — add one `[harness]` message after each completed model turn
- `context_window` (int) — explicit context window size for status-line display
- `pricing_per_token` (object: `input`, `cached_input`, `cache_write`, `output`) — override built-in model list prices
