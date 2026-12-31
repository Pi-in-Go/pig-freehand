# @pi-in-go/pig-freehand

Pure-Go [PiG](https://github.com/Pi-in-Go/PiG) 1.0.0 extension implementing the **Freehand** v0.2.2 agent harness from [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442) ([microsoft/FreeHand](https://github.com/microsoft/FreeHand)).

## Variants

The package's default extension is **Minimal Freehand**. [`freehand-minimal`](../../piglets/freehand-minimal/piglet.yaml) selects it, exposes Bash only, and disables CodeMode, MCP, and ambient extension/skill discovery. Tool restrictions are enforced by that Piglet, not by resetting the active tool selection in Go.

**Freehand Enhanced** is [`freehand-enhanced`](../../piglets/freehand-enhanced/piglet.yaml). It selects the thin `extensions/freehand-enhanced` entrypoint, which is not a package member. That entrypoint shares this runtime, keeps PiG's project, skill, and extension instructions, and lets the Piglet add CodeMode without replacing the other selections. The Piglet permits PiG's native MCP integration and workspace/user resource discovery. Its `tools: []` ceiling excludes native built-in tools, including through CodeMode. Freehand supplies Bash, which also loads skill files.

Enhanced composes a Freehand preamble with native project context, skill metadata, appended instructions, and extension sections. Existing user system-prompt content is preserved as additional instructions. Neither variant repeats the API tool declarations in prose. Skills are advertised by metadata and loaded on demand, not all inserted in full.

For standalone loading, select **one** entrypoint with `pig -e <path-to-entrypoint>`. Do not load both variants together: they provide the same Bash tool and session hooks. `pig install ./components/freehand` installs the default Minimal entrypoint only. The strict resource ceiling applies when running [`freehand-minimal`](../../piglets/freehand-minimal/piglet.yaml).

## What it does

- **A1 (Strategy):** Uses Freehand's short runtime description on `before_agent_start` and fills in the active transcript path and PiG image syntax.
- **A2 (Execution):** Exposes one `bash(command, timeout_s?, description?)` tool. `description` is optional in the schema and execution accepts its omission. Commands in the same response run in order. Bash defaults to 120 seconds, accepts 1 to 86,400 seconds per call, and stops when PiG cancels the tool. When supplied, the collapsed tool card shows the call's description; press Ctrl+O to reveal the raw command. Tool output keeps PiG's normal preview. Full shell output is available under `$FREEHAND_SESSION/log/outputs/` until the session closes.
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
- `progress_updates` (bool, default `true`) — brief progress-report preference parsed for FreeHand config parity
- `next_question` (bool, default `false`) — suggest a follow-up question preference parsed for FreeHand config parity
- `instruction_fallbacks` (array of file names, default `["CLAUDE.md"]`; `[]` disables) — alternative instruction files when `AGENTS.md` is absent; entries must be plain visible file names
- `image_max_bytes` (int, default `4000000`, range `1024..4000000`) — image size limit clamped to the upstream range
