# pig-freehand

Freehand agents for [PiG](https://github.com/MichaelKinsy/PiG), implemented in Go.

Based on Microsoft Research's [FreeHand](https://github.com/microsoft/FreeHand) and the paper [*Freehand: The Bitter Lesson Comes to Agent Harnesses*](https://arxiv.org/abs/2612.02442), the agents combine a short system prompt, shell execution, editable conversation memory, and resource metering.

## Agents

| Agent | Capabilities |
|---|---|
| `freehand-minimal` | Bash execution with the minimal Freehand prompt. No CodeMode, MCP, or ambient extension and skill discovery. |
| `freehand-enhanced` | Bash, CodeMode, configured MCP servers, and workspace and user extensions and skills. PiG's native built-in tools remain disabled. |

Both agents provide:

- An editable conversation transcript with validation and rollback.
- Persistent transcript edits in PiG's session history.
- Context, token usage, cost, and elapsed-time metering.
- A terminal footer with session details and context estimates.

Enhanced preserves PiG's project instructions and skill and extension metadata. Configure MCP servers and skills through PiG's settings. Neither agent is a security sandbox: Bash and enabled integrations retain their normal host access.

## Availability

Prebuilt releases have not been published. The [release workflow](.github/workflows/release.yml) is configured to build signed agent binaries; downloads will appear on the [releases page](https://github.com/Pi-in-Go/pig-freehand/releases) after a successful release.

To run an agent from source, follow the [development guide](docs/development.md).

## Configuration

Set extension options in `freehand.json` under PiG's configuration root. See the [extension reference](components/freehand/README.md#configuration) for supported settings.

| Command | Purpose |
|---|---|
| `/freehand status` | Display session and usage metrics. |
| `/freehand transcript` | Display the editable transcript path. |
| `/freehand reset-meter` | Reset resource counters. |

## Development

The reusable extension is in `components/freehand/`. Agent declarations are in `piglets/freehand-minimal/` and `piglets/freehand-enhanced/`.

See the [development guide](docs/development.md) for source execution and testing, and the [release guide](docs/releases.md) for publication.

## Attribution and license

Adapted from [Microsoft FreeHand](https://github.com/microsoft/FreeHand/tree/a60d2bf0c0f1d26d81b2767942be0ee86b394fa9), by Zezi Zeng, Yuke Zhao, Muzhao Tian, Yifan Yang, Qi Dai, Bei Liu, Kai Qiu, Bohan Zhuang, Jihua Zhu, and Chong Luo, Microsoft Research.

Distributed under the [MIT License](LICENSE), including the Microsoft copyright notice. Upstream references are recorded in the [component provenance](components/freehand/provenance.json).
