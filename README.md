# pig-freehand

Pure-Go [PiG](https://github.com/MichaelKinsy/PiG) extension and fused Piglet implementing the **Freehand** agent harness from [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442) ([microsoft/FreeHand](https://github.com/microsoft/FreeHand)), following the repository layout and SDK conventions of [Pi-in-Go](https://github.com/Pi-in-Go).

## Design Mapping (Paper → PiG SDK)

| Axis | Freehand Paper Specification (Appendix B) | `pig-freehand` Implementation (`PiG/extensions/sdk v0.9.0`) |
|---|---|---|
| **A1: Strategy** | Verbatim ~200-word descriptive prompt (`{transcript_path}`, `{image_part}`), zero workflow rules or runtime reminders | `EventBeforeAgentStart` sets `systemPromptOptions.customPrompt` + `systemPrompt` and clears preset prompt sections |
| **A2: Execution** | Single `bash(command, timeout_s?)` primitive (`bash -lc`, default `120s`, model-controlled `1..86400s`, process-group kill) | `RegisterTool("bash")` + `ctx.SetActiveTools([]string{"bash"})` on `EventSessionStart`; middle-truncation saves full output to `<session>/log/outputs/` |
| **A3: Memory** | Disable threshold auto-compaction; editable `transcript.json` with native image blocks and automatic rollback on malformed edits | `EventSessionBeforeCompact` returns `{"cancel": true}`; `EventContext` detects SHA-256 edits, preserves current-turn tail, rolls back to `.state/transcript.last_good.json` with `[harness]` feedback |
| **Meter** | Per-turn status footer: `[harness] turn <t> \| context <c> tokens \| total in <i> (cached <k>) out <o> \| $<d> \| <m> min elapsed` | Tracked via `EventTurnStart`, `EventMessageEnd`, `ctx.GetContextUsage()`, and appended to every `bash` tool output + live `ctx.SetStatus("freehand", ...)` |

## Repository Layout

```text
pig-freehand/
├── LICENSE
├── README.md
├── components/
│   └── freehand/                      # Standalone installable PiG Package (@pi-in-go/pig-freehand)
│       ├── LICENSE
│       ├── README.md
│       ├── package.json
│       ├── provenance.json
│       └── extensions/
│           └── freehand/
│               ├── go.mod             # Requires github.com/MichaelKinsy/PiG/extensions/sdk v0.9.0
│               ├── extension.go       # Extension() factory, lifecycle hooks, /freehand command
│               ├── prompt.go          # Verbatim Freehand prompt & provider image_part mapping
│               ├── bash.go            # Single bash(command, timeout_s?) primitive
│               ├── proc_unix.go       # Process-group isolation & kill (Unix)
│               ├── proc_windows.go    # Process termination fallback (Windows)
│               ├── transcript.go      # Editable transcript.json sync, validation & rollback
│               ├── meter.go           # Token/cache/cost accounting, pricing & status footer
│               ├── config.go          # $FREEHAND_SESSION & config.json loader
│               ├── export_test.go     # Test injection helpers
│               └── extension_test.go  # Wire-level fake PiG host test suite
└── piglets/
    └── pig-freehand/                  # Fused PiG Piglet manifest
        ├── README.md
        ├── catalog.json
        ├── piglet.yaml
        └── provenance.json
```

## Quick Start

### Install as a PiG Package
```bash
pig install ./components/freehand
```

### Build as a Fused Piglet Binary
```bash
pig piglet build ./piglets/pig-freehand
```

### Run Unit & Wire-Level Tests
```bash
# With PiG's staged SDK (e.g., via `pig reload --sdk-path` or a local PiG checkout):
cd components/freehand/extensions/freehand
go test -v -race ./...
```

## Configuration & Commands

- `FREEHAND_SESSION`: overrides the session directory holding `transcript.json`, `config.json`, `.state/`, and `log/outputs/` (default: `<cwd>/.freehand`).
- `/freehand [status | transcript | reset-meter]`: inspect harness metrics, print the active `transcript.json` path, or reset the meter.

## Credits

- **Freehand**: Zezi Zeng, Yuke Zhao, Muzhao Tian, Yifan Yang, Qi Dai, Bei Liu, Kai Qiu, Bohan Zhuang, Jihua Zhu, Chong Luo — Microsoft Research ([arXiv:2612.02442](https://arxiv.org/abs/2612.02442), [github.com/microsoft/FreeHand](https://github.com/microsoft/FreeHand), MIT License).
- **PiG (Pi in Go)**: [github.com/MichaelKinsy/PiG](https://github.com/MichaelKinsy/PiG) & [github.com/Pi-in-Go](https://github.com/Pi-in-Go) (MIT License).
