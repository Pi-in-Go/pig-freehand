# pig-freehand Parity & Core Adoption Gaps

## Upstream Interactive Reference
- **Upstream:** Microsoft Research `FreeHand` (`https://github.com/microsoft/FreeHand`, version `0.1.5`, commit `50ffa8842478ff61982d1b2b543fe8486412566c`, paper `arXiv:2612.02442`; recorded in `components/freehand/provenance.json`).
- **Interactive UI:** No runnable upstream interactive TUI binary is installed locally (upstream FreeHand is a minimal headless/Python harness around a ~200-word prompt, single `bash` tool, and editable `transcript.json`). Therefore the interactive reference is **plain PiG** (`~/.local/bin/pig-0.9.0`).
- **Variants covered:** `freehand-minimal` and `freehand-enhanced`.

## `freehand-minimal` Justification for Shared Core Settings
`freehand-minimal` is deliberately stripped (`tools: []`, `discovery: {extensions: [], skills: []}`, `strip.extensions: [codemode, tool-search, mcp]`). Only pure presentation/UX settings were added to `piglets/freehand-minimal/piglet.yaml`:
- `release.changelog: ./CHANGELOG.md` + `settings.startupChangelogMode: summary` + `settings.startupNoticeStyle: framed`: tracks per-piglet release notes (`pigletChangelogVersions`) with zero effect on model prompt, tool surface, or discovery; silent on first run.
- `settings.quietStartup: header`: suppresses the `[Extensions] builtin:piglet` resource dump while preserving the welcome banner, making startup *more* minimal.
- `settings.autocompleteStyle: modern` + `settings.autocompleteMaxVisible: 10`: presentation-only upgrade to the existing `/` slash-command menu (no new tools, commands, or prompt text).

## Surface Comparison (`freehand-minimal` & `freehand-enhanced` vs plain PiG)

| Surface | Upstream (plain PiG) | Piglet (`freehand-minimal` / `freehand-enhanced`) | Cause | Status |
| --- | --- | --- | --- | --- |
| Startup resource dump | Blank lines 9-10 (no extension listed) | Baseline showed `[Extensions] / builtin:piglet` on lines 10-11; now suppressed by `quietStartup: header`, row 4 reads `Press ctrl+o to show full startup help.` | Shared core `quietStartup: header` removes the noisy `builtin:piglet` line | Fixed (intended) |
| Startup What's New (first run) | Silent | Silent (records `freehand-minimal` / `freehand-enhanced` version `0.1.1` in `pigletChangelogVersions`) | `release.changelog: ./CHANGELOG.md` + `startupChangelogMode: summary` | Fixed (verified) |
| Startup What's New (upgrade from `0.0.9`) | Shows PiG changelog | Shows framed `What's New` block: `Updated to v0.1.1 · 5 changes across 2 releases` / `4 added · 1 changed · Use /changelog for details.` | `release.changelog` baked into binary; `startupNoticeStyle: framed` + `startupChangelogMode: summary` | Fixed (verified) |
| Slash menu (`/`) | Classic 5-row list (`→` marker, `(1/27)` counter, cursor `1,30`) | Modern 10-row list (`❯` marker, `█`/`│` scrollbar, cursor `1,26`, 28 cmds in minimal / 29 in enhanced) | Shared core `autocompleteStyle: modern` + `autocompleteMaxVisible: 10`; `/freehand` added by extension | Fixed (intended) |
| Slash scroll (`/` + 3×Down) | Classic list scrolled to `thinking` `(4/27)` | Modern 10-row list scrolled to `thinking` with scrollbar | Shared core modern autocomplete | Fixed (intended) |
| Slash filter (`/free`) | No match (cursor `5,36`) | Matches `❯ freehand [t] Inspect Freehand harness status, transcript.json path, or reset the session meter` (cursor `5,35`) | Freehand extension registers `/freehand` | Intended |
| File mention (`@not`) | `→ notes.txt` (cursor `4,35`) | `❯ notes.txt` (cursor `4,35`) | Modern autocomplete marker `❯` | Intended |
| Plain text (`hello world`) | Identical editor row (cursor `11,36`) | Identical editor row (cursor `11,36`); Freehand footer on row 40 | Freehand custom footer | Intended |
| Shell mode (`!echo hi`) | Plain PiG captured `!echo hi` on row 1 in one racey capture; editor otherwise identical | `!echo hi` in editor box (cursor `8,36`), Freehand footer on row 40 | Identical shell mode behavior; Freehand footer | Intended |
| Help (`/hotkeys`) | Standard PiG hotkeys table | Identical hotkeys table; Freehand footer on row 40 | Freehand custom footer | Intended |
| Footer (row 40) | `$0.000 (sub) 0.0%/1.1M (auto) ... gpt-6.1-sol • medium` | `ctx — / 1.1m · $0.000 (sub) ... gpt-6.1-sol • medium` (and `ctx ~626 / 1.1m (0.1%) · ↑577 · ↓5 · $0.001 (sub)` after turns) | Freehand `footer.go` renders dual context estimate + meter | Intended |
| Model turns (`turn_text`, `turn_shell`, `turn_read`, `turn_edit`) | Uses built-in `bash`, `read`, `edit` tools (`$ echo ...`, `read notes.txt`, `edit notes.txt` diff) | Hidden-tools notice (`Piglet freehand-* hid 7 tools...`) is now suppressed by `quietStartup: header` (`coding/cli/cli_runtime_build.go:564`); executes all shell/read/edit tasks via Freehand's single `bash` tool with collapsed description card (`Run echo parity-ok`, `Read the second line of notes.txt`, `Replace beta with BETA in notes.txt`) and `[exit code: 0]` | `quietStartup: header` + Freehand's `tools: []` + single `bash` tool (`bash_render.go`) | Fixed / Intended |

## Core Hooks Needed
None required for `pig-freehand`. All shared core experiences (`release.changelog`, `startupChangelogMode: summary`, `startupNoticeStyle: framed`, `quietStartup: header`, `autocompleteStyle: modern`, `autocompleteMaxVisible: 10`) are already supported by PiG core.
