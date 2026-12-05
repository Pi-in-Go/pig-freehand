# pig-freehand

Pure-Go [PiG](https://github.com/MichaelKinsy/PiG) extension and fused Piglet implementing the **Freehand** agent harness from [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442) ([microsoft/FreeHand](https://github.com/microsoft/FreeHand)), following the repository layout and SDK conventions of [Pi-in-Go](https://github.com/Pi-in-Go).

## Choose a variant

| Variant | Run from this checkout | Capabilities |
|---|---|---|
| **Minimal Freehand** | `pig --piglet ./piglet.yaml` | Bash only; no ambient extensions, MCP, or skills; exact Freehand prompt. |
| **Freehand Enhanced** | `pig --piglet ./piglet-enhanced.yaml` | Bash and CodeMode, configured MCP servers, and workspace/user extensions and skills. No native built-in tools. |

Both variants share editable memory, rollback, the resource meter, and the two-row footer. Tools are declared through the native model API, not repeated as a prose inventory. Enhanced uses Freehand as its preamble while retaining PiG's project instructions, skill metadata, appended user instructions, and extension sections such as MCP server summaries. It does not add stock PiG's tool inventory or generic rules. User `SYSTEM.md`/`--system-prompt` content is preserved as additional instructions rather than replacing Freehand's memory instructions.

Enhanced enables CodeMode even without an MCP server. Its `tools: []` ceiling excludes native tools such as `read`, `edit`, `write`, `grep`, `find`, and `ls`, both directly and through CodeMode. Skills load through Bash. MCP connections, exposure modes, authentication, and skill loading remain PiG's native behavior: configure them in PiG, not in `freehand.json`. Enabling Enhanced grants the configured tools their normal capabilities; it is not a sandbox or a permission gate.

## Minimal Design Mapping (Paper → PiG SDK)

| Axis | Freehand Paper Specification (Appendix B) | `pig-freehand` Implementation (`PiG/extensions/sdk v0.9.0`) |
|---|---|---|
| **A1: Strategy** | A short descriptive prompt with no workflow rules | Uses the FreeHand prompt with the active transcript path and PiG's image block format. |
| **A2: Execution** | One Bash tool with a model-controlled timeout | Runs calls in order and uses PiG's cancellation signal. Full output is available in the session's scratch directory while it runs. |
| **A3: Memory** | Editable transcript and model-managed context | Uses a temporary editable file and saves accepted edits as custom entries in PiG's session. PiG auto-compaction is disabled while Freehand is active. |
| **Meter** | One context, usage, cost, and elapsed-time line per turn | Uses PiG's native custom messages and shows estimated unedited and active context in a two-row terminal footer. |

## Repository Layout

```text
pig-freehand/
├── LICENSE
├── README.md
├── piglet.yaml                       # Minimal Freehand Piglet
├── piglet-enhanced.yaml              # Freehand Enhanced Piglet
├── components/
│   └── freehand/                      # Standalone installable PiG Package (@pi-in-go/pig-freehand)
│       ├── LICENSE
│       ├── README.md
│       ├── package.json
│       ├── provenance.json
│       └── extensions/
│           ├── freehand/
│               ├── go.mod             # Requires github.com/MichaelKinsy/PiG/extensions/sdk v0.9.0
│               ├── extension.go       # Extension() factory, lifecycle hooks, /freehand command
│               ├── prompt.go          # FreeHand prompt with PiG image syntax
│               ├── bash.go            # Single bash(command, timeout_s?) primitive
│               ├── proc_unix.go       # Process-group isolation & kill (Unix)
│               ├── proc_windows.go    # Process termination fallback (Windows)
│               ├── transcript.go      # Editable transcript.json sync, validation & rollback
│               ├── meter.go           # Token/cache/cost accounting, pricing & status footer
│               ├── config.go          # Reads freehand.json from PiG's configuration root
│               ├── *_test.go          # Unit tests and SDK wire tests
│               └── e2e/               # End-to-end tests with the system PiG
│           └── freehand-enhanced/     # Thin Enhanced factory; shares the same runtime
└── piglets/
    └── pig-freehand/                  # Piglet documentation and metadata
        ├── README.md
        ├── catalog.json
        └── provenance.json
```

## Verify and run with devenv

From the repository root, run the checks with `devenv test`. The environment provides the development tools and uses your installed `pig` from `PATH`. The checks were verified with PiG 0.9.0.

The checks validate the package and both manifests, then run the colocated unit and SDK wire tests with the SDK staged by PiG. The end-to-end suite runs separately in the extension's `e2e` package. Both suites use Go's race detector. The end-to-end suite uses local mock model and MCP servers and needs no provider credentials. It covers both variants, native skills and MCP exposure, context edits, and resume.

To start the Piglet with your configured model, run this command from the repository root.

```bash
devenv shell -- pig --piglet ./piglet.yaml
# Or use the Enhanced variant:
devenv shell -- pig --piglet ./piglet-enhanced.yaml
```

For package installation and fused binary builds, see the [Piglet README](piglets/pig-freehand/README.md).

## Configuration & Commands

- Freehand creates a new editable transcript in your user cache when PiG starts or resumes a session and removes it when you close or switch sessions. Bash receives the scratch directory as `FREEHAND_SESSION`.
- PiG's session file holds the conversation, accepted Freehand edits, and meter messages. With `--no-session`, PiG keeps those entries in memory for the run.
- Set Freehand options in `freehand.json` under PiG's configuration root. Stock PiG keeps using its normal settings and can open the same session file.
- Run `/freehand status` for metrics, `/freehand transcript` for the active path, or `/freehand reset-meter` to reset the meter.

## Credits

- **Freehand**: Zezi Zeng, Yuke Zhao, Muzhao Tian, Yifan Yang, Qi Dai, Bei Liu, Kai Qiu, Bohan Zhuang, Jihua Zhu, Chong Luo — Microsoft Research ([arXiv:2612.02442](https://arxiv.org/abs/2612.02442), [github.com/microsoft/FreeHand](https://github.com/microsoft/FreeHand), MIT License).
- **PiG (Pi in Go)**: [github.com/MichaelKinsy/PiG](https://github.com/MichaelKinsy/PiG) & [github.com/Pi-in-Go](https://github.com/Pi-in-Go) (MIT License).
